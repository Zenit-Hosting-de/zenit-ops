package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

// WorkspaceStatus reflects the live execution state of a workspace.
type WorkspaceStatus string

const (
	StatusIdle    WorkspaceStatus = "IDLE"
	StatusRunning WorkspaceStatus = "RUNNING"
	StatusBlocked WorkspaceStatus = "BLOCKED"
)

// JobStatus tracks a queued or executing Master job.
type JobStatus string

const (
	JobQueued    JobStatus = "QUEUED"
	JobRunning   JobStatus = "RUNNING"
	JobCompleted JobStatus = "COMPLETED"
	JobCanceled  JobStatus = "CANCELED"
	JobFailed    JobStatus = "FAILED"
)

// Job represents an agent task submitted to a workspace queue.
type Job struct {
	ID            string    `json:"id"`
	WorkspaceID   string    `json:"workspaceId"`
	WorkspacePath string    `json:"workspacePath"`
	Provider      string    `json:"provider"`
	Model         string    `json:"model,omitempty"`
	Effort        string    `json:"effort,omitempty"`
	AgentName     string    `json:"agentName"`
	LayerID       string    `json:"layerId,omitempty"`
	Mode          string    `json:"mode"` // chat, round, verifier, new_round, release_notes, handoff, ci_debug, k8s_debug
	Prompt        string    `json:"prompt"`
	TaskSummary   string    `json:"taskSummary,omitempty"`
	ContextTokens int64     `json:"contextTokens,omitempty"`
	Status        JobStatus `json:"status"`
	CreatedAt     time.Time `json:"createdAt"`
	StartedAt     time.Time `json:"startedAt,omitempty"`
	FinishedAt    time.Time `json:"finishedAt,omitempty"`
	Error         string    `json:"error,omitempty"`
}

// ContextOptions lets callers selectively toggle injected context layers to save tokens intentionally.
type ContextOptions struct {
	IncludePolicies *bool `json:"includePolicies,omitempty"`
	IncludeMemory   *bool `json:"includeMemory,omitempty"`
	IncludeGraph    *bool `json:"includeGraph,omitempty"`
	IncludeSSH      *bool `json:"includeSSH,omitempty"`
}

func boolOrTrue(b *bool) bool {
	if b == nil {
		return true
	}
	return *b
}

// EnqueueOptions configures optional model, effort, layer, context toggles, and task metadata for a queued job.
type EnqueueOptions struct {
	Provider    string
	Model       string
	Effort      string
	Mode        string
	Prompt      string
	AgentName   string
	LayerID     string
	TaskSummary string
	Context     ContextOptions
}

// WorkspaceRuntimeState exposes the live status, active job, and queue of a workspace.
type WorkspaceRuntimeState struct {
	WorkspaceID string          `json:"workspaceId"`
	Status      WorkspaceStatus `json:"status"`
	BlockReason string          `json:"blockReason,omitempty"`
	ActiveJob   *Job            `json:"activeJob,omitempty"`
	Queue       []*Job          `json:"queue"`
}

type workspaceLane struct {
	mu          sync.Mutex
	active      *Job
	activeCancel context.CancelFunc
	queue       []*Job
	workerBusy  bool
	blocked     bool
	blockReason string
}

// Runner enforces per-workspace mutex locking (max 1 writing Master process)
// with a visible, manageable FIFO queue and reliable kill-switch.
type Runner struct {
	mu        sync.Mutex
	lanes     map[string]*workspaceLane
	bus       *bus.Bus
	registry  *providers.Registry
	store     *config.Store
	tracker   *telemetry.Tracker
	guardian  *telemetry.Guardian
	collector   *telemetry.MetricsCollector
	sshStore    *sshclient.Store
	memoryStore *memory.Store
}

// New creates a Runner connected to the central EventBus, Provider Registry, and Telemetry.
func New(
	eventBus *bus.Bus,
	registry *providers.Registry,
	store *config.Store,
	tracker *telemetry.Tracker,
	guardian *telemetry.Guardian,
	collector *telemetry.MetricsCollector,
) *Runner {
	return &Runner{
		lanes:     make(map[string]*workspaceLane),
		bus:       eventBus,
		registry:  registry,
		store:     store,
		tracker:   tracker,
		guardian:  guardian,
		collector: collector,
	}
}

// SetSSHStore attaches the SSH store so agents receive their scoped SSH group context.
func (r *Runner) SetSSHStore(s *sshclient.Store) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sshStore = s
}

// SetMemoryStore attaches the structured Long-Term Memory store so agents receive pinned + relevant learnings.
func (r *Runner) SetMemoryStore(m *memory.Store) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.memoryStore = m
}

func (r *Runner) getLane(workspaceID string) *workspaceLane {
	r.mu.Lock()
	defer r.mu.Unlock()
	lane, ok := r.lanes[workspaceID]
	if !ok {
		lane = &workspaceLane{queue: []*Job{}}
		r.lanes[workspaceID] = lane
	}
	return lane
}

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

// EnqueueWithOptions submits a job with optional model, effort, layer, and task attribution metadata.
func (r *Runner) EnqueueWithOptions(ws config.Workspace, opts EnqueueOptions) (*Job, error) {
	providerID := strings.TrimSpace(opts.Provider)
	mode := strings.TrimSpace(opts.Mode)
	prompt := opts.Prompt
	agentName := strings.TrimSpace(opts.AgentName)
	model := strings.TrimSpace(opts.Model)
	effort := strings.TrimSpace(opts.Effort)
	layerID := strings.TrimSpace(opts.LayerID)
	taskSummary := strings.TrimSpace(opts.TaskSummary)
	if taskSummary == "" {
		taskSummary = strings.TrimSpace(prompt)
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

	// Budget Guardian check (75% warning / 95% auto-pause)
	allowed, budgetSt := r.guardian.AllowRun(providerID)
	if !allowed {
		lane := r.getLane(ws.ID)
		lane.mu.Lock()
		lane.blocked = true
		lane.blockReason = budgetSt.Reason
		lane.mu.Unlock()

		r.bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    providerID,
			AgentName:   "budget-guardian",
			Type:        bus.EventError,
			Message:     budgetSt.Reason,
			Data:        map[string]any{"budget": budgetSt},
		})
		return nil, errors.New(budgetSt.Reason)
	}
	if budgetSt.Warning {
		r.bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    providerID,
			AgentName:   "budget-guardian",
			Type:        bus.EventMetric,
			Message:     budgetSt.Reason,
			Data:        map[string]any{"budget": budgetSt},
		})
	}

	if agentName == "" {
		if mode == "verifier" {
			agentName = "master->verifier"
		} else {
			agentName = "master"
		}
	}
	if mode == "" {
		mode = "chat"
	}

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
	r.mu.Lock()
	sshStore := r.sshStore
	memStore := r.memoryStore
	r.mu.Unlock()
	if boolOrTrue(opts.Context.IncludeMemory) {
		if memStore != nil {
			if ltmBlock := memStore.RenderRelevantPromptBlock(ws.ID, prompt, 3000); ltmBlock != "" {
				fullPrompt = ltmBlock + "\n" + fullPrompt
			}
		} else if memBlock := config.RenderMemoryPromptBlock(ws.Path); memBlock != "" {
			fullPrompt = memBlock + "\n" + fullPrompt
		}
	}
	if boolOrTrue(opts.Context.IncludeSSH) && sshStore != nil && len(ws.SSHGroups) > 0 {
		if sshBlock := sshStore.RenderAgentSSHContext(ws.SSHGroups, ws.ID, ""); sshBlock != "" {
			fullPrompt = sshBlock + "\n" + fullPrompt
		}
	}
	if boolOrTrue(opts.Context.IncludeGraph) {
		if graphBlock := codegraph.RenderPromptGraphBlock(ws.Path, prompt, 1800); graphBlock != "" {
			fullPrompt = graphBlock + "\n" + fullPrompt
		}
	}
	if mode != "handoff" {
		_, _ = r.MaybeAutoHandoff(ws, model)
	}
	contextChars := len(fullPrompt) - len(prompt)
	var contextTokens int64
	if contextChars > 0 {
		contextTokens = int64((contextChars + 3) / 4)
	}
	job := &Job{
		ID:            newJobID(),
		WorkspaceID:   ws.ID,
		WorkspacePath: ws.Path,
		Provider:      providerID,
		Model:         model,
		Effort:        effort,
		AgentName:     agentName,
		LayerID:       layerID,
		Mode:          mode,
		Prompt:        fullPrompt,
		TaskSummary:   taskSummary,
		ContextTokens: contextTokens,
		Status:        JobQueued,
		CreatedAt:     time.Now().UTC(),
	}

	lane := r.getLane(ws.ID)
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
		WorkspaceID: ws.ID,
		Provider:    providerID,
		AgentName:   "user",
		Type:        bus.EventChat,
		Message:     prompt,
		Data:        map[string]any{"jobId": cp.ID, "mode": mode, "queuePosition": queuePos},
	})

	if shouldStart {
		go r.processLane(ws.ID, lane)
	} else {
		r.bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    providerID,
			AgentName:   "runner",
			Type:        bus.EventTask,
			Message:     fmt.Sprintf("Auftrag %s in Warteschlange eingereiht (Position %d)", cp.ID, queuePos),
			Data:        map[string]any{"jobId": cp.ID, "queuePosition": queuePos},
		})
	}

	return &cp, nil
}

func (r *Runner) processLane(workspaceID string, lane *workspaceLane) {
	for {
		lane.mu.Lock()
		if len(lane.queue) == 0 {
			lane.workerBusy = false
			lane.active = nil
			lane.activeCancel = nil
			lane.mu.Unlock()
			return
		}
		job := lane.queue[0]
		lane.queue = lane.queue[1:]

		// Re-check budget before starting queued job
		allowed, budgetSt := r.guardian.AllowRun(job.Provider)
		if !allowed {
			job.Status = JobFailed
			job.Error = budgetSt.Reason
			job.FinishedAt = time.Now().UTC()
			lane.blocked = true
			lane.blockReason = budgetSt.Reason
			lane.mu.Unlock()

			r.bus.Publish(bus.Event{
				WorkspaceID: workspaceID,
				Provider:    job.Provider,
				AgentName:   "budget-guardian",
				Type:        bus.EventError,
				Message:     budgetSt.Reason,
				Data:        map[string]any{"jobId": job.ID},
			})
			continue
		}

		ctx, cancel := context.WithCancel(context.Background())
		job.Status = JobRunning
		job.StartedAt = time.Now().UTC()
		lane.active = job
		lane.activeCancel = cancel
		jobSnap := *job
		lane.mu.Unlock()

		status, errMsg, finishedAt := r.executeJob(ctx, jobSnap)
		cancel()

		lane.mu.Lock()
		job.Status = status
		job.Error = errMsg
		job.FinishedAt = finishedAt
		finishedSnap := *job
		lane.active = nil
		lane.activeCancel = nil
		lane.mu.Unlock()

		r.RecordJobHistory(finishedSnap)
	}
}

func (r *Runner) executeJob(ctx context.Context, job Job) (JobStatus, string, time.Time) {
	prov, ok := r.registry.Get(job.Provider)
	if !ok {
		return JobFailed, "provider not found", time.Now().UTC()
	}

	r.bus.Publish(bus.Event{
		WorkspaceID: job.WorkspaceID,
		Provider:    job.Provider,
		AgentName:   job.AgentName,
		Type:        bus.EventTask,
		Message:     fmt.Sprintf("Starte %s (%s) — Job %s", prov.Name(), job.Mode, job.ID),
		Data:        map[string]any{"jobId": job.ID, "mode": job.Mode},
	})

	var outputBuf strings.Builder
	recordedExactUsage := false
	usageMeta := telemetry.UsageMeta{
		Model:         job.Model,
		Purpose:       job.Mode,
		AgentName:     job.AgentName,
		LayerID:       job.LayerID,
		TaskSummary:   job.TaskSummary,
		JobID:         job.ID,
		ContextTokens: job.ContextTokens,
	}

	err := prov.Run(ctx, providers.RunRequest{
		WorkspaceID:   job.WorkspaceID,
		WorkspacePath: job.WorkspacePath,
		Prompt:        job.Prompt,
		AgentName:     job.AgentName,
		Mode:          job.Mode,
		Model:         job.Model,
		Effort:        job.Effort,
	}, func(line providers.ParsedLine) {
		outputBuf.WriteString(line.Message)
		outputBuf.WriteByte('\n')

		if line.Usage != nil {
			rec := r.tracker.RecordFromHintWithMeta(job.WorkspaceID, job.Provider, line.Usage, usageMeta)
			recordedExactUsage = true
			r.bus.Publish(bus.Event{
				WorkspaceID: job.WorkspaceID,
				Provider:    job.Provider,
				AgentName:   "telemetry",
				Type:        bus.EventMetric,
				Message:     fmt.Sprintf("Tokens (%s): %d in / %d out / %d cache — $%.4f", rec.Source, rec.InputTokens, rec.OutputTokens, rec.CacheReadTokens+rec.CacheWriteTokens, rec.CostUSD),
				Data:        map[string]any{"usage": rec, "jobId": job.ID},
			})
		} else if parsedRec, ok := telemetry.ParseUsageLine(job.WorkspaceID, job.Provider, line.Raw); ok {
			telemetry.ApplyMeta(parsedRec, usageMeta)
			rec := r.tracker.Record(*parsedRec)
			recordedExactUsage = true
			r.bus.Publish(bus.Event{
				WorkspaceID: job.WorkspaceID,
				Provider:    job.Provider,
				AgentName:   "telemetry",
				Type:        bus.EventMetric,
				Message:     fmt.Sprintf("Tokens (%s): %d in / %d out — $%.4f", rec.Source, rec.InputTokens, rec.OutputTokens, rec.CostUSD),
				Data:        map[string]any{"usage": rec, "jobId": job.ID},
			})
		}

		r.bus.Publish(bus.Event{
			WorkspaceID: job.WorkspaceID,
			Provider:    job.Provider,
			AgentName:   line.AgentName,
			Type:        line.EventType,
			Message:     line.Message,
			Data:        line.Data,
		})
	})

	// Character-based fallback if provider emitted no structured usage figures
	if !recordedExactUsage && (len(job.Prompt) > 0 || outputBuf.Len() > 0) {
		fallback := telemetry.EstimateFallbackWithMeta(job.WorkspaceID, job.Provider, job.Prompt, outputBuf.String(), usageMeta)
		rec := r.tracker.Record(fallback)
		r.bus.Publish(bus.Event{
			WorkspaceID: job.WorkspaceID,
			Provider:    job.Provider,
			AgentName:   "telemetry",
			Type:        bus.EventMetric,
			Message:     fmt.Sprintf("Tokens [geschätzt / char-fallback]: ~%d in / ~%d out — ~$%.4f", rec.InputTokens, rec.OutputTokens, rec.CostUSD),
			Data:        map[string]any{"usage": rec, "estimated": true, "jobId": job.ID},
		})
	}

	finishedAt := time.Now().UTC()
	if errors.Is(err, context.Canceled) {
		r.bus.Publish(bus.Event{
			WorkspaceID: job.WorkspaceID,
			Provider:    job.Provider,
			AgentName:   "runner",
			Type:        bus.EventHandoff,
			Message:     fmt.Sprintf("Job %s wurde per Kill-Switch gestoppt.", job.ID),
			Data:        map[string]any{"jobId": job.ID, "status": JobCanceled},
		})
		return JobCanceled, "stopped by user", finishedAt
	}
	if err != nil {
		r.bus.Publish(bus.Event{
			WorkspaceID: job.WorkspaceID,
			Provider:    job.Provider,
			AgentName:   job.AgentName,
			Type:        bus.EventError,
			Message:     fmt.Sprintf("Job %s fehlgeschlagen: %v", job.ID, err),
			Data:        map[string]any{"jobId": job.ID, "status": JobFailed},
		})
		return JobFailed, err.Error(), finishedAt
	}

	r.bus.Publish(bus.Event{
		WorkspaceID: job.WorkspaceID,
		Provider:    job.Provider,
		AgentName:   job.AgentName,
		Type:        bus.EventHandoff,
		Message:     fmt.Sprintf("Job %s abgeschlossen (Laufzeit %.1fs).", job.ID, finishedAt.Sub(job.StartedAt).Seconds()),
		Data:        map[string]any{"jobId": job.ID, "status": JobCompleted},
	})
	return JobCompleted, "", finishedAt
}

// StopWorkspace immediately kills the active process group for workspaceID.
// If clearQueue is true, queued jobs are also canceled.
func (r *Runner) StopWorkspace(workspaceID string, clearQueue bool) (stoppedActive bool, clearedCount int) {
	lane := r.getLane(workspaceID)
	lane.mu.Lock()
	if lane.activeCancel != nil {
		lane.activeCancel()
		stoppedActive = true
	}
	if clearQueue && len(lane.queue) > 0 {
		clearedCount = len(lane.queue)
		for _, q := range lane.queue {
			q.Status = JobCanceled
		}
		lane.queue = []*Job{}
	}
	lane.mu.Unlock()
	return stoppedActive, clearedCount
}

// CancelQueuedJob removes a specific queued job before it starts running.
func (r *Runner) CancelQueuedJob(workspaceID, jobID string) bool {
	lane := r.getLane(workspaceID)
	lane.mu.Lock()
	defer lane.mu.Unlock()
	for i, j := range lane.queue {
		if j.ID == jobID {
			j.Status = JobCanceled
			lane.queue = append(lane.queue[:i], lane.queue[i+1:]...)
			return true
		}
	}
	return false
}

// State returns the live status, active job, and queue of a single workspace.
func (r *Runner) State(workspaceID string) WorkspaceRuntimeState {
	lane := r.getLane(workspaceID)
	lane.mu.Lock()
	defer lane.mu.Unlock()

	st := WorkspaceRuntimeState{
		WorkspaceID: workspaceID,
		Status:      StatusIdle,
		Queue:       make([]*Job, len(lane.queue)),
	}
	if lane.active != nil {
		cp := *lane.active
		st.ActiveJob = &cp
		st.Status = StatusRunning
	} else if lane.blocked {
		st.Status = StatusBlocked
		st.BlockReason = lane.blockReason
	}
	for i, q := range lane.queue {
		cp := *q
		st.Queue[i] = &cp
	}
	return st
}

// AllStates returns the runtime status for all provided workspace IDs.
func (r *Runner) AllStates(workspaceIDs []string) map[string]WorkspaceRuntimeState {
	out := make(map[string]WorkspaceRuntimeState, len(workspaceIDs))
	for _, id := range workspaceIDs {
		out[id] = r.State(id)
	}
	return out
}

// SystemMetrics returns live process & host telemetry including active runs and total queue depth.
func (r *Runner) SystemMetrics() telemetry.SystemMetrics {
	r.mu.Lock()
	lanes := make([]*workspaceLane, 0, len(r.lanes))
	for _, l := range r.lanes {
		lanes = append(lanes, l)
	}
	r.mu.Unlock()

	var active []telemetry.ActiveRunMetric
	totalQueue := 0
	for _, l := range lanes {
		l.mu.Lock()
		totalQueue += len(l.queue)
		if l.active != nil {
			active = append(active, telemetry.ActiveRunMetric{
				WorkspaceID: l.active.WorkspaceID,
				JobID:       l.active.ID,
				Provider:    l.active.Provider,
				AgentName:   l.active.AgentName,
				Mode:        l.active.Mode,
				RuntimeSec:  time.Since(l.active.StartedAt).Seconds(),
			})
		}
		l.mu.Unlock()
	}
	return r.collector.Collect(active, totalQueue)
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

func newJobID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "job-" + hex.EncodeToString(b[:])
}
