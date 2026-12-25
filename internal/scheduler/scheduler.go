package scheduler

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/quality"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scripts"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

// AutomationKind enumerates all supported recurring automation task types.
type AutomationKind string

const (
	KindGraphRefresh  AutomationKind = "graph_refresh"
	KindQualityGate   AutomationKind = "quality_gate"
	KindRepoAudit     AutomationKind = "repo_audit"
	KindSafetyHandoff AutomationKind = "safety_handoff"
	KindCustomPrompt  AutomationKind = "custom_prompt"
	KindPipeline      AutomationKind = "pipeline"
	KindScript        AutomationKind = "script"
	KindWebhook       AutomationKind = "webhook"
	KindSSHCheck      AutomationKind = "ssh_check"
	KindDeploy        AutomationKind = "deploy"

	// Event-driven trigger names (empty string = schedule/cron only).
	TriggerSchedule          = ""
	TriggerPipelineCompleted = "pipeline.completed"
	TriggerDeploySucceeded   = "deploy.succeeded"
	TriggerDeployFailed      = "deploy.failed"

	// NotifyOn modes for per-task NotifyWebhookURL.
	NotifyOnError   = "error"
	NotifyOnSuccess = "success"
	NotifyOnAlways  = "always"

	maxChainDepth = 4
)

const (
	// Task execution status values matching frontend/src/app/core/models.ts.
	StatusOK      = "ok"
	StatusError   = "error"
	StatusRunning = "running"

	// Scheduling bounds and retention limits.
	MinIntervalMinutes     = 5
	MaxIntervalMinutes     = 10080 // 7 days
	DefaultIntervalMinutes = 60
	MinTimeoutMinutes      = 1
	MaxTimeoutMinutes      = 180 // 3 hours
	DefaultTimeoutMinutes  = 15
	MinMaxRetries          = 0
	MaxMaxRetries          = 2
	MaxHistoryEntries      = 15
	DefaultTickInterval    = 30 * time.Second

	maxConcurrentTickTasks = 8
	defaultRetryBackoff    = 2 * time.Second
	safetyHandoffLookback  = 12 * time.Hour
	gitStatusTimeout       = 5 * time.Second
)

var (
	// ErrNotFound is returned when a requested scheduled task does not exist.
	ErrNotFound = errors.New("scheduled task not found")
	// ErrInvalidTask is returned when a task creation or patch payload fails validation.
	ErrInvalidTask = errors.New("invalid scheduled task")
	// ErrAlreadyRunning is returned when attempting to run a task that is already executing.
	ErrAlreadyRunning = errors.New("scheduled task is already running")
	// ErrNoExecutor is returned when executing a task without an attached ExecutorFunc.
	ErrNoExecutor = errors.New("scheduler executor not configured")
)

// RunLog records the outcome of a single scheduled or manual automation execution.
type RunLog struct {
	Timestamp   time.Time `json:"timestamp"`
	OK          bool      `json:"ok"`
	Summary     string    `json:"summary"`
	DurationSec float64   `json:"durationSec"`
}

// Task models a persistent scheduled automation belonging to a workspace.
type Task struct {
	ID               string         `json:"id"`
	WorkspaceID      string         `json:"workspaceId"`
	Name             string         `json:"name"`
	Kind             AutomationKind `json:"kind"`
	IntervalMinutes  int            `json:"intervalMinutes"`
	CronExpr         string         `json:"cronExpr,omitempty"`
	TimeoutMinutes   int            `json:"timeoutMinutes,omitempty"`
	MaxRetries       int            `json:"maxRetries,omitempty"`
	Enabled          bool           `json:"enabled"`
	LayerID          string         `json:"layerId,omitempty"`
	Prompt           string         `json:"prompt,omitempty"`
	ScriptID         string         `json:"scriptId,omitempty"`
	Subagent         string         `json:"subagent,omitempty"`
	Provider         string         `json:"provider,omitempty"`
	Model            string         `json:"model,omitempty"`
	Effort           string         `json:"effort,omitempty"`
	TriggerEvent     string         `json:"triggerEvent,omitempty"`     // "", "pipeline.completed", "deploy.succeeded", "deploy.failed"
	OnSuccessTaskID  string         `json:"onSuccessTaskId,omitempty"`  // Chained task ID triggered when this task succeeds
	OnFailureTaskID  string         `json:"onFailureTaskId,omitempty"`  // Chained task ID triggered when this task fails
	NotifyWebhookURL string         `json:"notifyWebhookUrl,omitempty"` // Optional Discord/Slack/n8n alert webhook URL
	NotifyOn         string         `json:"notifyOn,omitempty"`         // "error" (default), "success", "always"
	LastRunAt        *time.Time     `json:"lastRunAt,omitempty"`
	NextRunAt        *time.Time     `json:"nextRunAt,omitempty"`
	LastStatus       string         `json:"lastStatus,omitempty"` // "ok", "error", "running"
	LastSummary      string         `json:"lastSummary,omitempty"`
	RunCount         int            `json:"runCount"`
	History          []RunLog       `json:"history,omitempty"`
	CreatedAt        time.Time      `json:"createdAt"`
}

// TaskPatch defines partial updates applied to an existing scheduled Task.
// Nil pointer fields are left untouched.
type TaskPatch struct {
	Name             *string `json:"name,omitempty"`
	IntervalMinutes  *int    `json:"intervalMinutes,omitempty"`
	CronExpr         *string `json:"cronExpr,omitempty"`
	TimeoutMinutes   *int    `json:"timeoutMinutes,omitempty"`
	MaxRetries       *int    `json:"maxRetries,omitempty"`
	Enabled          *bool   `json:"enabled,omitempty"`
	LayerID          *string `json:"layerId,omitempty"`
	Prompt           *string `json:"prompt,omitempty"`
	ScriptID         *string `json:"scriptId,omitempty"`
	Subagent         *string `json:"subagent,omitempty"`
	Provider         *string `json:"provider,omitempty"`
	Model            *string `json:"model,omitempty"`
	Effort           *string `json:"effort,omitempty"`
	TriggerEvent     *string `json:"triggerEvent,omitempty"`
	OnSuccessTaskID  *string `json:"onSuccessTaskId,omitempty"`
	OnFailureTaskID  *string `json:"onFailureTaskId,omitempty"`
	NotifyWebhookURL *string `json:"notifyWebhookUrl,omitempty"`
	NotifyOn         *string `json:"notifyOn,omitempty"`
}

// ExecutorFunc executes a scheduled task and returns a concise summary or error.
type ExecutorFunc func(ctx context.Context, task Task) (summary string, err error)

// PipelineStarter optionally wires KindPipeline execution to the multi-layer pipeline engine.
type PipelineStarter func(ctx context.Context, ws config.Workspace, task Task) (summary string, err error)

// DeployRunner optionally wires KindDeploy execution to the pipeline deploy engine.
type DeployRunner func(ctx context.Context, ws config.Workspace, task Task) (summary string, err error)

// ScriptRunner executes a discovered project script by ID (defaults to scripts.RunByID).
type ScriptRunner func(ctx context.Context, ws config.Workspace, scriptID string) (scripts.RunResult, error)

// ExecutorOptions configures built-in and optional dependencies for NewExecutorWithOptions.
type ExecutorOptions struct {
	Store           *config.Store
	Runner          *runner.Runner
	Handoff         *handoff.Store
	Tracker         *telemetry.Tracker
	PipelineStarter PipelineStarter
	DeployRunner    DeployRunner
	ScriptRunner    ScriptRunner
	SSHStore        *sshclient.Store
}

type runningCancel struct {
	wsID   string
	cancel context.CancelFunc
}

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
	baseCtx      context.Context // lifetime of the scheduler; ends every task on shutdown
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

// newTaskContextLocked derives a cancelable task context that also ends when the scheduler stops.
func (e *Engine) newTaskContextLocked(ctx context.Context) (context.Context, context.CancelFunc) {
	taskCtx, cancel := context.WithCancel(ctx)
	if e.baseCtx == nil {
		return taskCtx, cancel
	}
	stop := context.AfterFunc(e.baseCtx, cancel)
	return taskCtx, func() {
		stop()
		cancel()
	}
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
	e.baseCtx = ctx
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
			e.baseCtx = nil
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

	if err := validateNotifyWebhookURL(input.NotifyWebhookURL); err != nil {
		return Task{}, err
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
		if err := validateNotifyWebhookURL(*patch.NotifyWebhookURL); err != nil {
			return Task{}, err
		}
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
	// Drop workflow links to the deleted task so no chain points into nowhere.
	for i := range nextTasks {
		if nextTasks[i].OnSuccessTaskID == id {
			nextTasks[i].OnSuccessTaskID = ""
		}
		if nextTasks[i].OnFailureTaskID == id {
			nextTasks[i].OnFailureTaskID = ""
		}
	}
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
	taskCtx, taskCancel := e.newTaskContextLocked(ctx)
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
		taskCtx, taskCancel := e.newTaskContextLocked(ctx)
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

	// Everything this task causes (chained tasks, deploy and pipeline events) remembers its ancestry,
	// so workflows can never trigger one of their own ancestors again.
	cs := chainStateFromContext(taskCtx)
	ancestry := make([]string, 0, len(cs.visited)+1)
	for id := range cs.visited {
		if id != taskID {
			ancestry = append(ancestry, id)
		}
	}
	sort.Strings(ancestry)
	runCtx = bus.WithAutomationOrigin(runCtx, append(ancestry, taskID))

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

	// A task stopped by the user or by shutdown did not fail: neither alert nor start follow-up tasks.
	if execErr != nil && taskCtx.Err() != nil {
		return updated, execErr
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

type chainStateKeyType struct{}

type chainState struct {
	depth   int
	visited map[string]bool
}

func chainStateFromContext(ctx context.Context) chainState {
	if ctx != nil {
		if cs, ok := ctx.Value(chainStateKeyType{}).(chainState); ok {
			return cs
		}
	}
	return chainState{depth: 0, visited: map[string]bool{}}
}

func normalizeTriggerEvent(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case TriggerPipelineCompleted:
		return TriggerPipelineCompleted
	case TriggerDeploySucceeded:
		return TriggerDeploySucceeded
	case TriggerDeployFailed:
		return TriggerDeployFailed
	default:
		return TriggerSchedule
	}
}

func normalizeNotifyOn(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case NotifyOnAlways:
		return NotifyOnAlways
	case NotifyOnSuccess:
		return NotifyOnSuccess
	case NotifyOnError:
		return NotifyOnError
	default:
		return ""
	}
}

func shouldNotify(notifyOn string, ok bool) bool {
	switch normalizeNotifyOn(notifyOn) {
	case NotifyOnAlways:
		return true
	case NotifyOnSuccess:
		return ok
	default: // "error" or empty defaults to alert on failure
		return !ok
	}
}

func (e *Engine) handleBusEvent(ctx context.Context, ev bus.Event) {
	wsID := strings.TrimSpace(ev.WorkspaceID)
	if wsID == "" || ev.Data == nil {
		return
	}
	rawEv, _ := ev.Data["event"].(string)
	evName := normalizeTriggerEvent(rawEv)
	if evName == "" {
		return
	}
	origin, _ := ev.Data[bus.DataKeyAutomationOrigin].([]string)
	e.triggerEvent(ctx, wsID, evName, origin)
}

// TriggerEvent dispatches all enabled automations in workspaceID subscribed to eventName.
// Returns the number of dispatched tasks.
func (e *Engine) TriggerEvent(ctx context.Context, workspaceID, eventName string) int {
	return e.triggerEvent(ctx, workspaceID, eventName, nil)
}

// triggerEvent additionally skips the automations in origin, because they caused the event themselves.
func (e *Engine) triggerEvent(ctx context.Context, workspaceID, eventName string, origin []string) int {
	wsID := strings.TrimSpace(workspaceID)
	evName := normalizeTriggerEvent(eventName)
	if wsID == "" || evName == "" {
		return 0
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return 0
	}
	visited := make(map[string]bool, len(origin))
	for _, id := range origin {
		visited[id] = true
	}

	type queued struct {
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
	var items []queued
	for i := range e.tasks {
		t := &e.tasks[i]
		if t.WorkspaceID != wsID || !t.Enabled || t.TriggerEvent != evName || e.running[t.ID] || visited[t.ID] {
			continue
		}
		taskCtx, taskCancel := e.newTaskContextLocked(context.WithValue(ctx, chainStateKeyType{}, chainState{visited: visited}))
		prevStatus := t.LastStatus
		e.running[t.ID] = true
		e.cancelFuncs[t.ID] = runningCancel{wsID: t.WorkspaceID, cancel: taskCancel}
		t.LastStatus = StatusRunning
		items = append(items, queued{
			task:       cloneTask(*t),
			prevStatus: prevStatus,
			ctx:        taskCtx,
			cancel:     taskCancel,
		})
	}
	e.mu.Unlock()

	now := e.now()
	for _, item := range items {
		e.activeWG.Add(1)
		go func(q queued) {
			defer e.activeWG.Done()
			select {
			case e.sem <- struct{}{}:
				defer func() { <-e.sem }()
			case <-q.ctx.Done():
				q.cancel()
				e.mu.Lock()
				delete(e.running, q.task.ID)
				delete(e.cancelFuncs, q.task.ID)
				if curIdx := e.findIndexLocked(q.task.WorkspaceID, q.task.ID); curIdx >= 0 && e.tasks[curIdx].LastStatus == StatusRunning {
					e.tasks[curIdx].LastStatus = q.prevStatus
				}
				e.mu.Unlock()
				return
			}
			_, _ = e.executeReservedTask(q.ctx, q.cancel, q.task, execFn, now)
		}(item)
	}
	return len(items)
}

func (e *Engine) dispatchChainedTask(workspaceID, taskID string, nextState chainState) {
	e.mu.Lock()
	execFn := e.exec
	if execFn == nil || e.running[taskID] {
		e.mu.Unlock()
		return
	}
	idx := e.findIndexLocked(workspaceID, taskID)
	if idx < 0 || !e.tasks[idx].Enabled {
		e.mu.Unlock()
		return
	}
	taskCtx, taskCancel := e.newTaskContextLocked(context.WithValue(context.Background(), chainStateKeyType{}, nextState))
	prevStatus := e.tasks[idx].LastStatus
	e.running[taskID] = true
	e.cancelFuncs[taskID] = runningCancel{wsID: workspaceID, cancel: taskCancel}
	e.tasks[idx].LastStatus = StatusRunning
	snap := cloneTask(e.tasks[idx])
	e.mu.Unlock()

	now := e.now()
	e.activeWG.Add(1)
	go func() {
		defer e.activeWG.Done()
		select {
		case e.sem <- struct{}{}:
			defer func() { <-e.sem }()
		case <-taskCtx.Done():
			taskCancel()
			e.mu.Lock()
			delete(e.running, snap.ID)
			delete(e.cancelFuncs, snap.ID)
			if curIdx := e.findIndexLocked(snap.WorkspaceID, snap.ID); curIdx >= 0 && e.tasks[curIdx].LastStatus == StatusRunning {
				e.tasks[curIdx].LastStatus = prevStatus
			}
			e.mu.Unlock()
			return
		}
		_, _ = e.executeReservedTask(taskCtx, taskCancel, snap, execFn, now)
	}()
}

func (e *Engine) fireCompletionNotify(task Task, ok bool, summary string, durSec float64) {
	targetURL := strings.TrimSpace(task.NotifyWebhookURL)
	if validateNotifyWebhookURL(targetURL) != nil {
		return
	}
	status := "ok"
	emoji := "✅"
	if !ok {
		status = "error"
		emoji = "❌"
	}
	msg := fmt.Sprintf("%s [Zenit Ops] %s (%s): %s (%.1fs)", emoji, task.Name, task.Kind, summary, durSec)
	payload, err := json.Marshal(map[string]any{
		"event":       "automation." + status,
		"workspaceId": task.WorkspaceID,
		"taskId":      task.ID,
		"taskName":    task.Name,
		"kind":        task.Kind,
		"status":      status,
		"ok":          ok,
		"summary":     summary,
		"durationSec": durSec,
		"timestamp":   e.now().Format(time.RFC3339),
		"content":     msg, // Discord compatible
		"text":        msg, // Slack compatible
	})
	if err != nil {
		return
	}
	e.activeWG.Add(1)
	go func() {
		defer e.activeWG.Done()
		reqCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		req, reqErr := http.NewRequestWithContext(reqCtx, http.MethodPost, targetURL, bytes.NewReader(payload))
		if reqErr != nil {
			return
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "Zenit-Ops-Automation/1.0")
		client := &http.Client{Timeout: 10 * time.Second}
		resp, doErr := client.Do(req)
		if doErr != nil {
			// *url.Error repeats the URL, which contains the secret for Discord/Slack webhooks.
			var urlErr *url.Error
			if errors.As(doErr, &urlErr) {
				doErr = urlErr.Err
			}
			e.reportNotifyFailure(task, doErr.Error())
			return
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			e.reportNotifyFailure(task, fmt.Sprintf("HTTP %d", resp.StatusCode))
		}
	}()
}

// reportNotifyFailure makes undelivered alerts visible instead of dropping them silently.
func (e *Engine) reportNotifyFailure(task Task, reason string) {
	if e.bus == nil {
		return
	}
	e.bus.Publish(bus.Event{
		WorkspaceID: task.WorkspaceID,
		Provider:    "zenit-ops",
		AgentName:   "scheduler",
		Type:        bus.EventError,
		Message:     fmt.Sprintf("Benachrichtigung für Automation %q konnte nicht zugestellt werden: %s", task.Name, reason),
		Data:        map[string]any{"taskId": task.ID, "taskName": task.Name},
	})
}

func validateNotifyWebhookURL(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("%w: notifyWebhookUrl muss eine gültige http(s)://-URL sein", ErrInvalidTask)
	}
	return nil
}

// DefaultExecutor builds the production ExecutorFunc wired to Zenit Ops' config store,
// runner, handoff store, telemetry tracker, codegraph, quality gate, and project scripts packages.
func DefaultExecutor(store *config.Store, r *runner.Runner, h *handoff.Store, tracker *telemetry.Tracker) ExecutorFunc {
	return NewExecutorWithOptions(ExecutorOptions{
		Store:   store,
		Runner:  r,
		Handoff: h,
		Tracker: tracker,
	})
}

// NewExecutorWithOptions builds an ExecutorFunc with optional PipelineStarter and ScriptRunner hooks.
func NewExecutorWithOptions(opts ExecutorOptions) ExecutorFunc {
	scriptRunner := opts.ScriptRunner
	if scriptRunner == nil {
		scriptRunner = scripts.RunByID
	}

	return func(ctx context.Context, task Task) (string, error) {
		if ctx == nil {
			ctx = context.Background()
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if opts.Store == nil {
			return "", errors.New("config store not configured")
		}
		ws, ok := opts.Store.GetWorkspace(task.WorkspaceID)
		if !ok {
			return "", fmt.Errorf("workspace %q not found", task.WorkspaceID)
		}

		switch task.Kind {
		case KindGraphRefresh:
			return executeGraphRefresh(ws, task)
		case KindQualityGate:
			return executeQualityGate(ctx, opts.Store.DataDir(), ws, task)
		case KindRepoAudit:
			return executeRepoAudit(ws, task)
		case KindSafetyHandoff:
			return executeSafetyHandoff(ctx, ws, task, opts.Handoff, opts.Tracker)
		case KindCustomPrompt:
			return executeCustomPrompt(ctx, ws, task, opts.Runner)
		case KindPipeline:
			return executePipeline(ctx, ws, task, opts.PipelineStarter)
		case KindScript:
			return executeScript(ctx, ws, task, scriptRunner)
		case KindWebhook:
			return executeWebhook(ctx, ws, task)
		case KindSSHCheck:
			return executeSSHCheck(ctx, opts.SSHStore, task)
		case KindDeploy:
			if opts.DeployRunner == nil {
				return "", errors.New("Deploy-Runner nicht konfiguriert")
			}
			return opts.DeployRunner(ctx, ws, task)
		default:
			return "", fmt.Errorf("unsupported automation kind: %s", task.Kind)
		}
	}
}

func executeGraphRefresh(ws config.Workspace, task Task) (string, error) {
	if layerFilter := strings.TrimSpace(task.LayerID); layerFilter != "" {
		repoPath, layerID, layerName, err := resolveWorkspaceLayer(ws, layerFilter)
		if err != nil {
			return "", err
		}
		g, err := codegraph.BuildGraph(repoPath)
		if err != nil {
			return "", err
		}
		g.LayerID = layerID
		g.LayerName = layerName
		if _, _, err := codegraph.WriteArtifacts(repoPath, g); err != nil {
			return "", err
		}
		return fmt.Sprintf("Code-Graph für %s aktualisiert: %d Dateien, %d Knoten, %d Kanten.", layerName, g.FileCount, g.NodeCount, g.EdgeCount), nil
	}

	rep, err := codegraph.OptimizeWorkspace(ws, codegraph.OptimizeOptions{RebuildGraph: true})
	if err != nil {
		return rep.Message, err
	}
	if strings.TrimSpace(rep.Message) != "" {
		return rep.Message, nil
	}
	return fmt.Sprintf("Code-Graph aktualisiert: %d Knoten, %d Kanten (Score %d/100).", rep.TotalNodes, rep.TotalEdges, rep.AverageScoreAfter), nil
}

func executeQualityGate(ctx context.Context, dataDir string, ws config.Workspace, task Task) (string, error) {
	rep, err := quality.RunWorkspace(ctx, dataDir, ws, task.LayerID)
	if err != nil {
		return "", err
	}
	if rep.TotalChecks == 0 {
		return fmt.Sprintf("Quality-Gate abgeschlossen: keine Checks erkannt (%.1fs).", rep.DurationSec), nil
	}
	if rep.Passed {
		return fmt.Sprintf("Quality-Gate bestanden: %d/%d Checks erfolgreich (%.1fs).", rep.PassedChecks, rep.TotalChecks, rep.DurationSec), nil
	}

	failedNames := make([]string, 0, 3)
	for _, chk := range rep.Checks {
		if !chk.Passed {
			label := chk.Name
			if chk.LayerName != "" {
				label = chk.LayerName + "/" + chk.Name
			}
			failedNames = append(failedNames, label)
			if len(failedNames) >= 3 {
				break
			}
		}
	}
	summary := fmt.Sprintf("Quality-Gate fehlgeschlagen: %d/%d Checks fehlgeschlagen (%s).", rep.FailedChecks, rep.TotalChecks, strings.Join(failedNames, ", "))
	return summary, errors.New(summary)
}

func executeRepoAudit(ws config.Workspace, task Task) (string, error) {
	if layerFilter := strings.TrimSpace(task.LayerID); layerFilter != "" {
		repoPath, layerID, layerName, err := resolveWorkspaceLayer(ws, layerFilter)
		if err != nil {
			return "", err
		}
		audit := codegraph.AuditRepo(ws.ID, layerID, repoPath)
		return fmt.Sprintf("AI-Readiness Audit (%s): Score %d/100 (Note %s) · %d Empfehlung(en).", layerName, audit.Score, audit.Grade, len(audit.Recommendations)), nil
	}

	rep := codegraph.AuditWorkspace(ws)
	return fmt.Sprintf("AI-Readiness Audit (%d Repos): Durchschnitt %d/100 (Note %s) · %d/%d bereit.", rep.TotalRepos, rep.AverageScore, rep.Grade, rep.ReadyRepos, rep.TotalRepos), nil
}

func executeSafetyHandoff(ctx context.Context, ws config.Workspace, task Task, h *handoff.Store, tracker *telemetry.Tracker) (string, error) {
	if h == nil {
		return "", errors.New("handoff store not configured")
	}

	now := time.Now().UTC()
	var since time.Time
	var lastAt *time.Time
	if latest, ok := h.Latest(ws.ID); ok {
		t := latest.CreatedAt
		since = t
		lastAt = &t
	} else {
		since = now.Add(-safetyHandoffLookback)
	}

	var tokens int64
	var jobCount int
	if tracker != nil {
		tokens, jobCount = tracker.TokensSince(ws.ID, since)
	}

	model := resolveModelForPressure(ws, task)
	pressure := handoff.EvaluatePressure(ws.ID, model, tokens, jobCount, lastAt)
	if !pressure.RecommendHandoff {
		return fmt.Sprintf("Kontext-Auslastung stabil (%.1f%% / %s · %d Tokens seit letztem Handoff) — kein Safety-Handoff nötig.", pressure.PercentUsed, pressure.Level, pressure.EstimatedTokens), nil
	}

	repoPath := ws.Path
	layerID := strings.TrimSpace(task.LayerID)
	wsName := ws.Name
	if layerID != "" {
		resolvedPath, resolvedLayerID, resolvedName, err := resolveWorkspaceLayer(ws, layerID)
		if err != nil {
			return "", err
		}
		repoPath = resolvedPath
		layerID = resolvedLayerID
		wsName = resolvedName
	}

	var branch string
	var changedFiles []string
	if strings.TrimSpace(repoPath) != "" {
		gitCtx, cancel := context.WithTimeout(ctx, gitStatusTimeout)
		gitSt := gitops.Status(gitCtx, repoPath)
		cancel()
		branch = gitSt.Branch
		for _, ch := range gitSt.ChangedFiles {
			changedFiles = append(changedFiles, fmt.Sprintf("%s (%s)", ch.Path, ch.Status))
			if len(changedFiles) >= 25 {
				break
			}
		}
	}

	rec, err := h.Create(handoff.CreateInput{
		WorkspaceID:   ws.ID,
		WorkspaceName: wsName,
		RepoPath:      repoPath,
		LayerID:       layerID,
		Title:         fmt.Sprintf("Geplanter Safety-Handoff (%.0f%% Kontext)", pressure.PercentUsed),
		Trigger:       handoff.TriggerContextThreshold,
		Branch:        branch,
		Summary: fmt.Sprintf(
			"Automatischer Safety-Handoff durch Scheduler (%s) bei %.1f%% Kontext-Auslastung (%d Tokens über %d Jobs).",
			task.Name,
			pressure.PercentUsed,
			tokens,
			jobCount,
		),
		ChangedFiles: changedFiles,
		NextSteps: []string{
			"Frische Agent-Session mit dem generierten Resume-Prompt starten (`.agent/HANDOFF.md`).",
			"Offene Änderungen im Working Tree prüfen und den nächsten Arbeitsschritt gezielt fortsetzen.",
		},
		PreviousTokens:    tokens,
		SyncToRepoHandoff: true,
	})
	if err != nil {
		return "", err
	}

	return fmt.Sprintf(
		"Safety-Handoff %s erstellt (%.1f%% Kontext · ~%d Tokens komprimiert, ~%d Tokens gespart).",
		rec.ID,
		pressure.PercentUsed,
		rec.TokenEstimate,
		rec.SavedTokensEstimate,
	), nil
}

func executeCustomPrompt(ctx context.Context, ws config.Workspace, task Task, r *runner.Runner) (string, error) {
	if r == nil {
		return "", errors.New("runner not configured")
	}
	prompt := strings.TrimSpace(task.Prompt)
	if prompt == "" {
		return "", errors.New("custom_prompt automation requires a non-empty prompt")
	}

	scopedWS := ws
	resolvedLayerID := strings.TrimSpace(task.LayerID)
	if resolvedLayerID != "" {
		repoPath, lid, _, err := resolveWorkspaceLayer(ws, resolvedLayerID)
		if err != nil {
			return "", err
		}
		scopedWS.Path = repoPath
		resolvedLayerID = lid
	}

	timeoutSec := clampTimeoutMinutes(task.TimeoutMinutes) * 60
	job, err := r.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    task.Provider,
		Model:       task.Model,
		Effort:      task.Effort,
		Mode:        "scheduled",
		Prompt:      prompt,
		AgentName:   "automation:" + task.ID,
		Subagent:    task.Subagent,
		LayerID:     resolvedLayerID,
		TaskSummary: task.Name,
		TimeoutSec:  timeoutSec,
	})
	if err != nil {
		return "", err
	}

	finalJob, found, waitErr := r.WaitJob(ctx, job.ID)
	if waitErr != nil {
		_ = r.CancelJob(ws.ID, job.ID)
		summary := fmt.Sprintf("Agent-Job %s abgebrochen/Timeout (%s): %v", job.ID, job.Provider, waitErr)
		return summary, waitErr
	}
	if !found {
		summary := fmt.Sprintf("Agent-Job %s nicht mehr auffindbar (%s).", job.ID, job.Provider)
		return summary, errors.New(summary)
	}

	var dur time.Duration
	if !finalJob.FinishedAt.IsZero() {
		if !finalJob.StartedAt.IsZero() {
			dur = finalJob.FinishedAt.Sub(finalJob.StartedAt)
		} else if !finalJob.CreatedAt.IsZero() {
			dur = finalJob.FinishedAt.Sub(finalJob.CreatedAt)
		}
	}
	durSec := roundSec(dur)
	if durSec < 0 {
		durSec = 0
	}
	snippet := compactSnippet(finalJob.Output, 240)

	switch finalJob.Status {
	case runner.JobCompleted:
		if snippet != "" {
			return fmt.Sprintf("Agent-Job %s abgeschlossen (%s, %.1fs): %s", finalJob.ID, finalJob.Provider, durSec, snippet), nil
		}
		return fmt.Sprintf("Agent-Job %s abgeschlossen (%s, %.1fs).", finalJob.ID, finalJob.Provider, durSec), nil
	case runner.JobCanceled:
		summary := fmt.Sprintf("Agent-Job %s abgebrochen (%s, %.1fs).", finalJob.ID, finalJob.Provider, durSec)
		return summary, errors.New(summary)
	default:
		errMsg := strings.TrimSpace(finalJob.Error)
		if errMsg == "" {
			errMsg = snippet
		}
		if errMsg == "" {
			errMsg = fmt.Sprintf("status=%s", finalJob.Status)
		}
		summary := fmt.Sprintf("Agent-Job %s fehlgeschlagen (%s, %.1fs): %s", finalJob.ID, finalJob.Provider, durSec, errMsg)
		return summary, errors.New(errMsg)
	}
}

func executePipeline(ctx context.Context, ws config.Workspace, task Task, starter PipelineStarter) (string, error) {
	if starter == nil {
		return "", errors.New("pipeline executor not configured")
	}
	if strings.TrimSpace(task.Prompt) == "" {
		return "", errors.New("pipeline automation requires a non-empty prompt")
	}
	return starter(ctx, ws, task)
}

func executeScript(ctx context.Context, ws config.Workspace, task Task, runScript ScriptRunner) (string, error) {
	if runScript == nil {
		return "", errors.New("script runner not configured")
	}
	scriptID := strings.TrimSpace(task.ScriptID)
	if scriptID == "" {
		scriptID = strings.TrimSpace(task.Prompt)
	}
	if scriptID == "" {
		return "", errors.New("script automation requires a non-empty scriptId")
	}

	res, err := runScript(ctx, ws, scriptID)
	if err != nil {
		return "", err
	}
	label := strings.TrimSpace(res.Name)
	if label == "" {
		label = scriptID
	}
	snippet := compactSnippet(res.Output, 220)
	if res.OK {
		if snippet != "" {
			return fmt.Sprintf("Script %q erfolgreich (%.1fs): %s", label, res.DurationSec, snippet), nil
		}
		return fmt.Sprintf("Script %q erfolgreich abgeschlossen (%.1fs).", label, res.DurationSec), nil
	}
	summary := fmt.Sprintf("Script %q fehlgeschlagen (Exit %d, %.1fs)", label, res.ExitCode, res.DurationSec)
	if snippet != "" {
		summary += ": " + snippet
	}
	return summary, errors.New(summary)
}

// IsValidKind reports whether kind is one of the supported AutomationKind constants.
func IsValidKind(kind AutomationKind) bool {
	switch kind {
	case KindGraphRefresh, KindQualityGate, KindRepoAudit, KindSafetyHandoff, KindCustomPrompt, KindPipeline, KindScript, KindWebhook, KindSSHCheck, KindDeploy:
		return true
	default:
		return false
	}
}

func executeSSHCheck(ctx context.Context, sshStore *sshclient.Store, task Task) (string, error) {
	if sshStore == nil {
		return "", errors.New("SSH-Store nicht konfiguriert")
	}
	raw := strings.TrimSpace(task.Prompt)
	if raw == "" {
		return "", errors.New("ssh_check benötigt '<host> | <befehl>' (z. B. 'zenitd-dev | systemctl is-active zenitd')")
	}
	target := raw
	cmd := "systemctl is-active zenitd"
	if idx := strings.Index(raw, "|"); idx >= 0 {
		target = strings.TrimSpace(raw[:idx])
		if c := strings.TrimSpace(raw[idx+1:]); c != "" {
			cmd = c
		}
	}
	if target == "" {
		return "", errors.New("ssh_check Ziel-Host darf nicht leer sein")
	}
	for _, h := range sshStore.List() {
		if h.ID == target || strings.EqualFold(strings.TrimSpace(h.Name), target) || strings.EqualFold(strings.TrimSpace(h.Host), target) {
			res := sshStore.ExecOnHost(ctx, h.ID, cmd)
			out := strings.TrimSpace(res.Output)
			if !res.OK || res.Error != "" {
				errMsg := res.Error
				if errMsg == "" {
					errMsg = out
				}
				return "", fmt.Errorf("SSH-Check auf %s fehlgeschlagen: %s", h.Name, errMsg)
			}
			return fmt.Sprintf("SSH-Check auf %s OK: %s", h.Name, out), nil
		}
	}
	for _, g := range sshStore.ListGroups() {
		if g.ID == target || strings.EqualFold(strings.TrimSpace(g.Name), target) {
			results, err := sshStore.ExecOnGroup(ctx, g.ID, "", cmd)
			if err != nil {
				return "", fmt.Errorf("SSH-Gruppen-Check auf %s fehlgeschlagen: %w", g.Name, err)
			}
			var failed []string
			for _, r := range results {
				if !r.OK || r.Error != "" {
					failed = append(failed, r.HostName)
				}
			}
			if len(failed) > 0 {
				return "", fmt.Errorf("SSH-Check auf Gruppe %s fehlgeschlagen (%s)", g.Name, strings.Join(failed, ", "))
			}
			return fmt.Sprintf("SSH-Check auf Gruppe %s OK (%d Hosts)", g.Name, len(results)), nil
		}
	}
	return "", fmt.Errorf("SSH-Ziel %q nicht in /ssh gefunden", target)
}

func executeWebhook(ctx context.Context, ws config.Workspace, task Task) (string, error) {
	hookURL := strings.TrimSpace(task.Prompt)
	if !strings.HasPrefix(strings.ToLower(hookURL), "http://") && !strings.HasPrefix(strings.ToLower(hookURL), "https://") {
		return "", fmt.Errorf("webhook automation requires a valid http(s):// URL, got %q", hookURL)
	}
	payload := map[string]any{
		"event":         "scheduled_webhook",
		"taskId":        task.ID,
		"taskName":      task.Name,
		"workspaceId":   ws.ID,
		"workspaceName": ws.Name,
		"layerId":       strings.TrimSpace(task.LayerID),
		"timestamp":     time.Now().UTC().Format(time.RFC3339),
	}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hookURL, bytes.NewReader(raw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("webhook request failed: %w", err)
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	_ = resp.Body.Close()
	bodyText := strings.TrimSpace(string(body))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("webhook returned HTTP %d: %s", resp.StatusCode, bodyText)
	}
	if bodyText != "" {
		return fmt.Sprintf("Webhook ausgelöst (HTTP %d): %s", resp.StatusCode, bodyText), nil
	}
	return fmt.Sprintf("Webhook ausgelöst (HTTP %d).", resp.StatusCode), nil
}

func clampInterval(minutes int) int {
	if minutes <= 0 {
		return DefaultIntervalMinutes
	}
	if minutes < MinIntervalMinutes {
		return MinIntervalMinutes
	}
	if minutes > MaxIntervalMinutes {
		return MaxIntervalMinutes
	}
	return minutes
}

func clampTimeoutMinutes(minutes int) int {
	if minutes <= 0 {
		return DefaultTimeoutMinutes
	}
	if minutes < MinTimeoutMinutes {
		return MinTimeoutMinutes
	}
	if minutes > MaxTimeoutMinutes {
		return MaxTimeoutMinutes
	}
	return minutes
}

func clampMaxRetries(n int) int {
	if n <= MinMaxRetries {
		return MinMaxRetries
	}
	if n > MaxMaxRetries {
		return MaxMaxRetries
	}
	return n
}

func computeNextRun(task Task, after time.Time) (time.Time, error) {
	ref := after.UTC()
	if expr := strings.TrimSpace(task.CronExpr); expr != "" {
		sched, err := ParseCron(expr)
		if err != nil {
			return time.Time{}, err
		}
		return sched.Next(ref)
	}
	return ref.Add(time.Duration(clampInterval(task.IntervalMinutes)) * time.Minute), nil
}

func (e *Engine) now() time.Time {
	if e.nowFn != nil {
		return e.nowFn().UTC()
	}
	return time.Now().UTC()
}

func (e *Engine) findIndexLocked(workspaceID, id string) int {
	for i := range e.tasks {
		if e.tasks[i].ID == id && (workspaceID == "" || e.tasks[i].WorkspaceID == workspaceID) {
			return i
		}
	}
	return -1
}

func (e *Engine) load() error {
	raw, err := os.ReadFile(e.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return e.saveTasksLocked([]Task{})
		}
		return fmt.Errorf("read schedules.json: %w", err)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		e.tasks = []Task{}
		return nil
	}

	var loaded []Task
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return fmt.Errorf("parse schedules.json: %w", err)
	}
	if loaded == nil {
		loaded = []Task{}
	}

	now := e.now()
	coalesced := false
	for i := range loaded {
		loaded[i].IntervalMinutes = clampInterval(loaded[i].IntervalMinutes)
		loaded[i].TimeoutMinutes = clampTimeoutMinutes(loaded[i].TimeoutMinutes)
		loaded[i].MaxRetries = clampMaxRetries(loaded[i].MaxRetries)
		if loaded[i].LastStatus == StatusRunning {
			loaded[i].LastStatus = ""
			coalesced = true
		}
		if len(loaded[i].History) > MaxHistoryEntries {
			loaded[i].History = append([]RunLog(nil), loaded[i].History[len(loaded[i].History)-MaxHistoryEntries:]...)
		}
		// Event-driven tasks have no schedule; older versions persisted one for them on restart.
		if loaded[i].TriggerEvent != "" {
			if loaded[i].NextRunAt != nil {
				loaded[i].NextRunAt = nil
				coalesced = true
			}
			continue
		}
		// Missed-run coalesce on startup: advance stale NextRunAt cleanly into the future
		// instead of firing a stampede of missed schedules immediately on daemon restart.
		if loaded[i].Enabled && (loaded[i].NextRunAt == nil || loaded[i].NextRunAt.Before(now)) {
			if nextRun, err := computeNextRun(loaded[i], now); err == nil {
				loaded[i].NextRunAt = &nextRun
				coalesced = true
			}
		}
	}
	e.tasks = loaded
	if coalesced {
		_ = e.saveTasksLocked(e.tasks)
	}
	return nil
}

func (e *Engine) saveTasksLocked(list []Task) error {
	if list == nil {
		list = []Task{}
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal schedules: %w", err)
	}

	dir := filepath.Dir(e.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create scheduler dir: %w", err)
	}

	tmp, err := os.CreateTemp(dir, ".schedules-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp schedules file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp schedules file: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp schedules file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp schedules file: %w", err)
	}
	if err := os.Rename(tmpPath, e.path); err != nil {
		return fmt.Errorf("rename schedules file: %w", err)
	}
	cleanup = false
	return nil
}

func cloneTask(t Task) Task {
	cp := t
	if t.LastRunAt != nil {
		v := t.LastRunAt.UTC()
		cp.LastRunAt = &v
	}
	if t.NextRunAt != nil {
		v := t.NextRunAt.UTC()
		cp.NextRunAt = &v
	}
	if len(t.History) > 0 {
		cp.History = make([]RunLog, len(t.History))
		copy(cp.History, t.History)
	} else {
		cp.History = nil
	}
	return cp
}

func resolveWorkspaceLayer(ws config.Workspace, layerFilter string) (repoPath, layerID, layerName string, err error) {
	filter := strings.TrimSpace(layerFilter)
	if len(ws.Layers) == 0 {
		if filter == "" || filter == "root" {
			name := strings.TrimSpace(ws.Name)
			if name == "" {
				name = "Workspace"
			}
			return ws.Path, "root", name, nil
		}
		return "", "", "", fmt.Errorf("layer %q not found", filter)
	}

	for _, l := range ws.Layers {
		if l.ID == filter {
			p := config.ResolveLayerPath(ws.Path, l.Path, l.Role)
			name := strings.TrimSpace(l.Name)
			if name == "" {
				name = l.ID
			}
			return p, l.ID, name, nil
		}
	}
	return "", "", "", fmt.Errorf("layer %q not found", filter)
}

func resolveModelForPressure(ws config.Workspace, task Task) string {
	if m := strings.TrimSpace(task.Model); m != "" {
		return m
	}
	provider := strings.TrimSpace(task.Provider)
	if provider == "" {
		provider = strings.TrimSpace(ws.DefaultProvider)
	}
	switch provider {
	case "antigravity":
		return "gemini-4-neon"
	case "claude-code":
		return "claude-sonnet-4-6"
	case "codex":
		return "gpt-5.4"
	default:
		return provider
	}
}

func compactSnippet(s string, maxRunes int) string {
	collapsed := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if collapsed == "" || maxRunes <= 0 {
		return ""
	}
	if utf8.RuneCountInString(collapsed) <= maxRunes {
		return collapsed
	}
	count := 0
	for idx := range collapsed {
		if count == maxRunes-3 {
			return strings.TrimRight(collapsed[:idx], " ,;:") + "..."
		}
		count++
	}
	return collapsed
}

func roundSec(d time.Duration) float64 {
	return math.Round(d.Seconds()*100) / 100
}

func newTaskID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "sched-" + hex.EncodeToString(b[:])
}
