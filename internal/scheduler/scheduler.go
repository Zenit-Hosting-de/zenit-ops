package scheduler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/quality"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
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
	MaxHistoryEntries      = 15
	DefaultTickInterval    = 30 * time.Second

	maxConcurrentTickTasks = 4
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
	ID              string         `json:"id"`
	WorkspaceID     string         `json:"workspaceId"`
	Name            string         `json:"name"`
	Kind            AutomationKind `json:"kind"`
	IntervalMinutes int            `json:"intervalMinutes"`
	Enabled         bool           `json:"enabled"`
	LayerID         string         `json:"layerId,omitempty"`
	Prompt          string         `json:"prompt,omitempty"`
	Provider        string         `json:"provider,omitempty"`
	Model           string         `json:"model,omitempty"`
	Effort          string         `json:"effort,omitempty"`
	LastRunAt       *time.Time     `json:"lastRunAt,omitempty"`
	NextRunAt       *time.Time     `json:"nextRunAt,omitempty"`
	LastStatus      string         `json:"lastStatus,omitempty"` // "ok", "error", "running"
	LastSummary     string         `json:"lastSummary,omitempty"`
	RunCount        int            `json:"runCount"`
	History         []RunLog       `json:"history,omitempty"`
	CreatedAt       time.Time      `json:"createdAt"`
}

// TaskPatch defines partial updates applied to an existing scheduled Task.
// Nil pointer fields are left untouched.
type TaskPatch struct {
	Name            *string `json:"name,omitempty"`
	IntervalMinutes *int    `json:"intervalMinutes,omitempty"`
	Enabled         *bool   `json:"enabled,omitempty"`
	LayerID         *string `json:"layerId,omitempty"`
	Prompt          *string `json:"prompt,omitempty"`
	Provider        *string `json:"provider,omitempty"`
	Model           *string `json:"model,omitempty"`
	Effort          *string `json:"effort,omitempty"`
}

// ExecutorFunc executes a scheduled task and returns a concise summary or error.
type ExecutorFunc func(ctx context.Context, task Task) (summary string, err error)

// Engine manages persistent scheduled automations, background execution, and event emission.
type Engine struct {
	mu           sync.RWMutex
	path         string
	bus          *bus.Bus
	exec         ExecutorFunc
	tasks        []Task
	running      map[string]bool
	started      bool
	stopDone     chan struct{}
	tickInterval time.Duration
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
		tickInterval: DefaultTickInterval,
		nowFn:        func() time.Time { return time.Now().UTC() },
	}
	if err := e.load(); err != nil {
		return nil, err
	}
	return e, nil
}

// SetExecutor attaches or replaces the task execution function in a thread-safe manner.
func (e *Engine) SetExecutor(exec ExecutorFunc) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.exec = exec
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
			e.mu.Lock()
			e.started = false
			e.mu.Unlock()
			close(done)
		}()

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				e.Tick(ctx, now.UTC())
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

	interval := clampInterval(input.IntervalMinutes)
	now := e.now()

	task := Task{
		ID:              newTaskID(),
		WorkspaceID:     wsID,
		Name:            name,
		Kind:            kind,
		IntervalMinutes: interval,
		Enabled:         input.Enabled,
		LayerID:         strings.TrimSpace(input.LayerID),
		Prompt:          strings.TrimSpace(input.Prompt),
		Provider:        strings.TrimSpace(input.Provider),
		Model:           strings.TrimSpace(input.Model),
		Effort:          strings.TrimSpace(input.Effort),
		RunCount:        0,
		CreatedAt:       now,
	}
	if task.Enabled {
		next := now.Add(time.Duration(interval) * time.Minute)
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
	intervalChanged := false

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
			intervalChanged = true
		}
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
	if patch.Provider != nil {
		updated.Provider = strings.TrimSpace(*patch.Provider)
	}
	if patch.Model != nil {
		updated.Model = strings.TrimSpace(*patch.Model)
	}
	if patch.Effort != nil {
		updated.Effort = strings.TrimSpace(*patch.Effort)
	}

	if !updated.Enabled {
		updated.NextRunAt = nil
	} else if !wasEnabled || intervalChanged || updated.NextRunAt == nil {
		next := now.Add(time.Duration(updated.IntervalMinutes) * time.Minute)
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
	return e.runTask(ctx, workspaceID, id, time.Time{})
}

// Tick checks all enabled tasks whose NextRunAt is due at or before now, executes them without
// overlapping concurrent runs of the same task, and returns the number of tasks executed.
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

	type dueTarget struct {
		workspaceID string
		id          string
	}

	e.mu.RLock()
	due := make([]dueTarget, 0)
	for _, t := range e.tasks {
		if !t.Enabled || t.NextRunAt == nil || t.NextRunAt.After(now) {
			continue
		}
		if e.running[t.ID] {
			continue
		}
		due = append(due, dueTarget{workspaceID: t.WorkspaceID, id: t.ID})
	}
	e.mu.RUnlock()

	if len(due) == 0 {
		return 0
	}

	sem := make(chan struct{}, min(maxConcurrentTickTasks, len(due)))
	var wg sync.WaitGroup
	var countMu sync.Mutex
	executed := 0

	for _, target := range due {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(tgt dueTarget) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			_, err := e.runTask(ctx, tgt.workspaceID, tgt.id, now)
			if errors.Is(err, ErrNotFound) || errors.Is(err, ErrAlreadyRunning) || errors.Is(err, ErrNoExecutor) {
				return
			}
			countMu.Lock()
			executed++
			countMu.Unlock()
		}(target)
	}

	wg.Wait()
	return executed
}

func (e *Engine) runTask(ctx context.Context, workspaceID, id string, refNow time.Time) (Task, error) {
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
	e.running[taskID] = true
	e.tasks[idx].LastStatus = StatusRunning
	taskSnap := cloneTask(e.tasks[idx])
	e.mu.Unlock()

	defer func() {
		e.mu.Lock()
		delete(e.running, taskID)
		e.mu.Unlock()
	}()

	start := e.now()
	summary, execErr := execFn(ctx, taskSnap)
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
		if t.Enabled {
			nextRun := effectiveTime.Add(time.Duration(t.IntervalMinutes) * time.Minute)
			t.NextRunAt = &nextRun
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

	if execErr != nil {
		return updated, execErr
	}
	if saveErr != nil {
		return updated, saveErr
	}
	return updated, nil
}

// DefaultExecutor builds the production ExecutorFunc wired to Zenit Ops' config store,
// runner, handoff store, telemetry tracker, codegraph, and quality gate packages.
func DefaultExecutor(store *config.Store, r *runner.Runner, h *handoff.Store, tracker *telemetry.Tracker) ExecutorFunc {
	return func(ctx context.Context, task Task) (string, error) {
		if ctx == nil {
			ctx = context.Background()
		}
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if store == nil {
			return "", errors.New("config store not configured")
		}
		ws, ok := store.GetWorkspace(task.WorkspaceID)
		if !ok {
			return "", fmt.Errorf("workspace %q not found", task.WorkspaceID)
		}

		switch task.Kind {
		case KindGraphRefresh:
			return executeGraphRefresh(ws, task)
		case KindQualityGate:
			return executeQualityGate(ctx, store.DataDir(), ws, task)
		case KindRepoAudit:
			return executeRepoAudit(ws, task)
		case KindSafetyHandoff:
			return executeSafetyHandoff(ctx, ws, task, h, tracker)
		case KindCustomPrompt:
			return executeCustomPrompt(ws, task, r)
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
			"Frische Agent-Session mit dem generierten Resume-Prompt starten (`.agents/HANDOFF.md`).",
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

func executeCustomPrompt(ws config.Workspace, task Task, r *runner.Runner) (string, error) {
	if r == nil {
		return "", errors.New("runner not configured")
	}
	prompt := strings.TrimSpace(task.Prompt)
	if prompt == "" {
		return "", errors.New("custom_prompt automation requires a non-empty prompt")
	}

	job, err := r.EnqueueWithOptions(ws, runner.EnqueueOptions{
		Provider:    task.Provider,
		Model:       task.Model,
		Effort:      task.Effort,
		Mode:        "round",
		Prompt:      prompt,
		AgentName:   "automation:" + task.ID,
		LayerID:     task.LayerID,
		TaskSummary: task.Name,
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("Agent-Job %s eingereiht (%s, Modus: round).", job.ID, job.Provider), nil
}

// IsValidKind reports whether kind is one of the supported AutomationKind constants.
func IsValidKind(kind AutomationKind) bool {
	switch kind {
	case KindGraphRefresh, KindQualityGate, KindRepoAudit, KindSafetyHandoff, KindCustomPrompt:
		return true
	default:
		return false
	}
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
	for i := range loaded {
		loaded[i].IntervalMinutes = clampInterval(loaded[i].IntervalMinutes)
		if loaded[i].LastStatus == StatusRunning {
			loaded[i].LastStatus = ""
		}
		if len(loaded[i].History) > MaxHistoryEntries {
			loaded[i].History = append([]RunLog(nil), loaded[i].History[len(loaded[i].History)-MaxHistoryEntries:]...)
		}
	}
	e.tasks = loaded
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
			p := strings.TrimSpace(l.Path)
			if p == "" {
				p = ws.Path
			} else if !filepath.IsAbs(p) {
				p = filepath.Clean(filepath.Join(ws.Path, p))
			}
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

func roundSec(d time.Duration) float64 {
	return math.Round(d.Seconds()*100) / 100
}

func newTaskID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "sched-" + hex.EncodeToString(b[:])
}
