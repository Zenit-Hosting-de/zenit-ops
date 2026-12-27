package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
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

// JobStatus tracks a queued or executing Master/Subagent job.
type JobStatus string

const (
	JobQueued    JobStatus = "QUEUED"
	JobRunning   JobStatus = "RUNNING"
	JobCompleted JobStatus = "COMPLETED"
	JobCanceled  JobStatus = "CANCELED"
	JobFailed    JobStatus = "FAILED"
)

// Job represents an agent task submitted to a workspace/directory lane.
type Job struct {
	ID            string         `json:"id"`
	WorkspaceID   string         `json:"workspaceId"`
	WorkspacePath string         `json:"workspacePath"`
	Provider      string         `json:"provider"`
	Model         string         `json:"model,omitempty"`
	Effort        string         `json:"effort,omitempty"`
	AgentName     string         `json:"agentName"`
	Subagent      string         `json:"subagent,omitempty"`
	Access        string         `json:"access,omitempty"`
	LayerID       string         `json:"layerId,omitempty"`
	Mode          string         `json:"mode"` // chat, round, verifier, new_round, release_notes, handoff, ci_debug, k8s_debug, subagent
	Prompt        string         `json:"prompt"`
	RawPrompt     string         `json:"rawPrompt,omitempty"`
	Context       ContextOptions `json:"context,omitempty"`
	TaskSummary   string         `json:"taskSummary,omitempty"`
	ContextTokens int64          `json:"contextTokens,omitempty"`
	TotalTokens   int64          `json:"totalTokens,omitempty"`
	CostUSD       float64        `json:"costUsd,omitempty"`
	DurationSec   float64        `json:"durationSec,omitempty"`
	TimeoutSec    int            `json:"timeoutSec,omitempty"`
	RunID         string         `json:"runId,omitempty"`
	SpanID        string         `json:"spanId,omitempty"`
	ParentSpanID  string         `json:"parentSpanId,omitempty"`
	AllowedTools  []string       `json:"allowedTools,omitempty"`
	Status        JobStatus      `json:"status"`
	CreatedAt     time.Time      `json:"createdAt"`
	StartedAt     time.Time      `json:"startedAt,omitempty"`
	FinishedAt    time.Time      `json:"finishedAt,omitempty"`
	Output        string         `json:"output,omitempty"`
	Error         string         `json:"error,omitempty"`
}

// ContextOptions lets callers selectively toggle injected context layers to save tokens intentionally.
type ContextOptions struct {
	IncludePolicies *bool `json:"includePolicies,omitempty"`
	IncludeMemory   *bool `json:"includeMemory,omitempty"`
	IncludeGraph    *bool `json:"includeGraph,omitempty"`
	IncludeSSH      *bool `json:"includeSSH,omitempty"`
}

func cloneBoolPtr(b *bool) *bool {
	if b == nil {
		return nil
	}
	v := *b
	return &v
}

func cloneContextOptions(in ContextOptions) ContextOptions {
	return ContextOptions{
		IncludePolicies: cloneBoolPtr(in.IncludePolicies),
		IncludeMemory:   cloneBoolPtr(in.IncludeMemory),
		IncludeGraph:    cloneBoolPtr(in.IncludeGraph),
		IncludeSSH:      cloneBoolPtr(in.IncludeSSH),
	}
}

func boolOrTrue(b *bool) bool {
	if b == nil {
		return true
	}
	return *b
}

// EnqueueOptions configures optional model, effort, subagent persona, layer, timeout, trace, and context metadata.
type EnqueueOptions struct {
	Provider     string
	Model        string
	Effort       string
	Mode         string
	Prompt       string
	AgentName    string
	Subagent     string
	SubagentSpec *config.SubagentSpec
	Access       string
	LayerID      string
	TaskSummary  string
	TimeoutSec   int
	RunID        string
	SpanID       string
	ParentSpanID string
	AllowedTools []string
	Context      ContextOptions
}

// WorkspaceRuntimeState exposes the live status, active job(s), and queue of a workspace.
type WorkspaceRuntimeState struct {
	WorkspaceID string          `json:"workspaceId"`
	Status      WorkspaceStatus `json:"status"`
	BlockReason string          `json:"blockReason,omitempty"`
	ActiveJob   *Job            `json:"activeJob,omitempty"`
	ActiveJobs  []*Job          `json:"activeJobs,omitempty"`
	Queue       []*Job          `json:"queue"`
}

type workspaceLane struct {
	mu           sync.Mutex
	workspaceID  string
	workDir      string
	active       *Job
	activeCancel context.CancelFunc
	queue        []*Job
	workerBusy   bool
	blocked      bool
	blockReason  string
}

type jobTrackerEntry struct {
	mu   sync.RWMutex
	job  Job
	done chan struct{}
}

// Runner enforces per-directory mutex locking (max 1 writing process per repo/worktree path)
// while allowing isolated git worktrees and distinct multi-repo layers to execute in parallel,
// with a visible, manageable FIFO queue and reliable kill-switch.
type Runner struct {
	mu                   sync.Mutex
	lanes                map[string]*workspaceLane
	jobs                 map[string]*jobTrackerEntry
	subagentsMu          sync.RWMutex
	subagents            map[string]*SubagentRun
	reservedSubagents    map[string]int
	subagentDone         map[string]chan struct{}
	maxParallelSubagents int
	bus                  *bus.Bus
	registry             *providers.Registry
	store                *config.Store
	tracker              *telemetry.Tracker
	guardian             *telemetry.Guardian
	collector            *telemetry.MetricsCollector
	sshStore             *sshclient.Store
	memoryStore          *memory.Store
	onJobLifecycle       func(wsID, jobID, status, summary string)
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
		lanes:                make(map[string]*workspaceLane),
		jobs:                 make(map[string]*jobTrackerEntry),
		subagents:            make(map[string]*SubagentRun),
		reservedSubagents:    make(map[string]int),
		subagentDone:         make(map[string]chan struct{}),
		maxParallelSubagents: defaultMaxParallelSubagents,
		bus:                  eventBus,
		registry:             registry,
		store:                store,
		tracker:              tracker,
		guardian:             guardian,
		collector:            collector,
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

// SetJobLifecycleCallback registers an optional callback invoked when a Runner job reaches
// a terminal state (COMPLETED, FAILED, CANCELED) so external stores (e.g. tasks.Store) can sync
// without introducing circular imports.
func (r *Runner) SetJobLifecycleCallback(fn func(wsID, jobID, status, summary string)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onJobLifecycle = fn
}

func (r *Runner) notifyJobLifecycle(job Job) {
	if r == nil {
		return
	}
	r.mu.Lock()
	cb := r.onJobLifecycle
	r.mu.Unlock()
	if cb == nil {
		return
	}
	summary := strings.TrimSpace(job.Error)
	if summary == "" {
		summary = extractSubagentSummary(job.Output, "")
	}
	if summary == "" {
		summary = strings.TrimSpace(job.TaskSummary)
	}
	defer func() {
		_ = recover()
	}()
	cb(job.WorkspaceID, job.ID, string(job.Status), summary)
}

func makeLaneKey(workspaceID, workDir string) string {
	trimmed := strings.TrimSpace(workDir)
	if trimmed == "" {
		return workspaceID
	}
	clean := filepath.Clean(trimmed)
	if clean == "" || clean == "." {
		return workspaceID
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		clean = filepath.Clean(resolved)
		if clean == "" || clean == "." {
			return workspaceID
		}
	}
	return workspaceID + "::" + clean
}

func (r *Runner) getLane(workspaceID, workDir string) *workspaceLane {
	key := makeLaneKey(workspaceID, workDir)
	r.mu.Lock()
	defer r.mu.Unlock()
	lane, ok := r.lanes[key]
	if !ok {
		lane = &workspaceLane{
			workspaceID: workspaceID,
			workDir:     filepath.Clean(strings.TrimSpace(workDir)),
			queue:       []*Job{},
		}
		r.lanes[key] = lane
	}
	return lane
}

func (r *Runner) workspaceLanes(workspaceID string) []*workspaceLane {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*workspaceLane
	for _, l := range r.lanes {
		if l.workspaceID == workspaceID {
			out = append(out, l)
		}
	}
	return out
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

func (r *Runner) updateTrackedJob(job Job, finish bool) {
	r.mu.Lock()
	entry := r.jobs[job.ID]
	r.mu.Unlock()
	if entry == nil {
		return
	}
	entry.mu.Lock()
	entry.job = job
	entry.mu.Unlock()
	if finish {
		select {
		case <-entry.done:
		default:
			close(entry.done)
		}
	}
}

// GetJob returns a thread-safe snapshot of a tracked job by ID.
func (r *Runner) GetJob(jobID string) (Job, bool) {
	r.mu.Lock()
	entry := r.jobs[jobID]
	r.mu.Unlock()
	if entry == nil {
		return Job{}, false
	}
	entry.mu.RLock()
	defer entry.mu.RUnlock()
	return entry.job, true
}

// WaitJob blocks until jobID completes or ctx is canceled.
func (r *Runner) WaitJob(ctx context.Context, jobID string) (Job, bool, error) {
	r.mu.Lock()
	entry := r.jobs[jobID]
	r.mu.Unlock()
	if entry == nil {
		return Job{}, false, nil
	}
	select {
	case <-entry.done:
		entry.mu.RLock()
		cp := entry.job
		entry.mu.RUnlock()
		return cp, true, nil
	case <-ctx.Done():
		entry.mu.RLock()
		cp := entry.job
		entry.mu.RUnlock()
		return cp, true, ctx.Err()
	}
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
			failedSnap := *job
			lane.blocked = true
			lane.blockReason = budgetSt.Reason
			lane.mu.Unlock()

			r.RecordJobHistory(failedSnap)
			r.notifyJobLifecycle(failedSnap)
			r.updateTrackedJob(failedSnap, true)
			r.bus.Publish(bus.Event{
				WorkspaceID:  workspaceID,
				Provider:     job.Provider,
				AgentName:    "budget-guardian",
				RunID:        job.RunID,
				SpanID:       job.SpanID,
				ParentSpanID: job.ParentSpanID,
				Subagent:     job.Subagent,
				Type:         bus.EventError,
				Message:      budgetSt.Reason,
				Data:         map[string]any{"jobId": job.ID},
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

		r.updateTrackedJob(jobSnap, false)
		execRes := r.executeJob(ctx, jobSnap)
		cancel()

		lane.mu.Lock()
		job.Status = execRes.status
		job.Error = execRes.errMsg
		job.Output = execRes.output
		job.FinishedAt = execRes.finishedAt
		if !job.StartedAt.IsZero() && !execRes.finishedAt.IsZero() {
			if d := execRes.finishedAt.Sub(job.StartedAt).Seconds(); d >= 0 {
				job.DurationSec = d
			}
		}
		job.TotalTokens = execRes.totalTokens
		job.CostUSD = execRes.costUSD
		finishedSnap := *job
		lane.active = nil
		lane.activeCancel = nil
		lane.mu.Unlock()

		r.RecordJobHistory(finishedSnap)
		r.notifyJobLifecycle(finishedSnap)
		r.updateTrackedJob(finishedSnap, true)
	}
}

type jobExecResult struct {
	status      JobStatus
	errMsg      string
	output      string
	finishedAt  time.Time
	totalTokens int64
	costUSD     float64
}

func (r *Runner) executeJob(ctx context.Context, job Job) (res jobExecResult) {
	defer func() {
		if rec := recover(); rec != nil {
			res.status = JobFailed
			res.errMsg = fmt.Sprintf("Interner Fehler abgefangen (Auto-Recovery): %v", rec)
			res.finishedAt = time.Now().UTC()
			if r.bus != nil {
				r.bus.Publish(bus.Event{
					WorkspaceID:  job.WorkspaceID,
					Provider:     job.Provider,
					AgentName:    job.AgentName,
					RunID:        job.RunID,
					SpanID:       job.SpanID,
					ParentSpanID: job.ParentSpanID,
					Subagent:     job.Subagent,
					Type:         bus.EventError,
					Message:      res.errMsg,
					Data:         map[string]any{"jobId": job.ID, "status": JobFailed, "recoveredPanic": true},
				})
			}
		}
	}()

	prov, ok := r.registry.Get(job.Provider)
	if !ok {
		return jobExecResult{status: JobFailed, errMsg: "provider not found", finishedAt: time.Now().UTC()}
	}

	var watchdog *providers.IdleWatchdog
	execCtx := ctx
	if job.TimeoutSec > 0 {
		watchdog = providers.NewIdleWatchdog(ctx, time.Duration(job.TimeoutSec)*time.Second, job.WorkspacePath)
		execCtx = watchdog.Context()
		defer watchdog.Stop()
	}

	// Capture git status baseline for read-only subagent enforcement.
	isReadOnly := strings.EqualFold(job.Access, config.AccessReadOnly)
	var beforeFiles map[string]string
	if isReadOnly && strings.TrimSpace(job.WorkspacePath) != "" {
		beforeFiles = snapshotGitDirtyFiles(job.WorkspacePath)
	}

	r.bus.Publish(bus.Event{
		WorkspaceID:  job.WorkspaceID,
		Provider:     job.Provider,
		AgentName:    job.AgentName,
		RunID:        job.RunID,
		SpanID:       job.SpanID,
		ParentSpanID: job.ParentSpanID,
		Subagent:     job.Subagent,
		Type:         bus.EventTask,
		Message:      fmt.Sprintf("Starte %s (%s) — Job %s", prov.Name(), job.Mode, job.ID),
		Data:         map[string]any{"jobId": job.ID, "mode": job.Mode, "subagent": job.Subagent, "access": job.Access},
	})

	outputBuf := newBoundedTailBuffer(maxJobOutputBufferBytes)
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

	err := prov.Run(execCtx, providers.RunRequest{
		WorkspaceID:   job.WorkspaceID,
		WorkspacePath: job.WorkspacePath,
		Prompt:        job.Prompt,
		AgentName:     job.AgentName,
		Mode:          job.Mode,
		Model:         job.Model,
		Effort:        job.Effort,
		ReadOnly:      isReadOnly,
		AllowedTools:  job.AllowedTools,
	}, func(line providers.ParsedLine) {
		watchdog.Touch()
		outputBuf.WriteString(line.Message)
		outputBuf.WriteByte('\n')

		if line.Usage != nil {
			rec := r.tracker.RecordFromHintWithMeta(job.WorkspaceID, job.Provider, line.Usage, usageMeta)
			recordedExactUsage = true
			res.totalTokens += rec.TotalTokens
			res.costUSD += rec.CostUSD
			r.bus.Publish(bus.Event{
				WorkspaceID:  job.WorkspaceID,
				Provider:     job.Provider,
				AgentName:    "telemetry",
				RunID:        job.RunID,
				SpanID:       job.SpanID,
				ParentSpanID: job.ParentSpanID,
				Subagent:     job.Subagent,
				Type:         bus.EventMetric,
				Message:      fmt.Sprintf("Tokens (%s): %d in / %d out / %d cache — $%.4f", rec.Source, rec.InputTokens, rec.OutputTokens, rec.CacheReadTokens+rec.CacheWriteTokens, rec.CostUSD),
				Data:         map[string]any{"usage": rec, "jobId": job.ID},
			})
		} else if parsedRec, ok := telemetry.ParseUsageLine(job.WorkspaceID, job.Provider, line.Raw); ok {
			telemetry.ApplyMeta(parsedRec, usageMeta)
			rec := r.tracker.Record(*parsedRec)
			recordedExactUsage = true
			res.totalTokens += rec.TotalTokens
			res.costUSD += rec.CostUSD
			r.bus.Publish(bus.Event{
				WorkspaceID:  job.WorkspaceID,
				Provider:     job.Provider,
				AgentName:    "telemetry",
				RunID:        job.RunID,
				SpanID:       job.SpanID,
				ParentSpanID: job.ParentSpanID,
				Subagent:     job.Subagent,
				Type:         bus.EventMetric,
				Message:      fmt.Sprintf("Tokens (%s): %d in / %d out — $%.4f", rec.Source, rec.InputTokens, rec.OutputTokens, rec.CostUSD),
				Data:         map[string]any{"usage": rec, "jobId": job.ID},
			})
		}

		evData := line.Data
		if line.ToolName != "" {
			if evData == nil {
				evData = map[string]any{}
			}
			evData["toolName"] = line.ToolName
		}
		r.bus.Publish(bus.Event{
			WorkspaceID:  job.WorkspaceID,
			Provider:     job.Provider,
			AgentName:    line.AgentName,
			RunID:        job.RunID,
			SpanID:       job.SpanID,
			ParentSpanID: job.ParentSpanID,
			Subagent:     job.Subagent,
			Type:         line.EventType,
			Message:      line.Message,
			Data:         evData,
		})
	})

	res.output = gitops.TruncateUTF8Tail(strings.TrimSpace(outputBuf.String()), 32*1024)

	// Character-based fallback if provider emitted no structured usage figures
	if !recordedExactUsage && (len(job.Prompt) > 0 || outputBuf.TotalBytes() > 0) {
		fallback := telemetry.EstimateFallbackWithMeta(job.WorkspaceID, job.Provider, job.Prompt, "", usageMeta)
		if outTotal := outputBuf.TotalBytes(); outTotal > 0 {
			outTokens := outTotal / 4
			if outTotal%4 != 0 {
				outTokens++
			}
			fallback.OutputTokens = outTokens
			fallback.TotalTokens = fallback.InputTokens + outTokens
			fallback.CostUSD = telemetry.EstimateCostUSDForModel(fallback.Provider, fallback.Model, fallback.InputTokens, fallback.OutputTokens, fallback.CacheReadTokens, fallback.CacheWriteTokens)
		}
		rec := r.tracker.Record(fallback)
		res.totalTokens += rec.TotalTokens
		res.costUSD += rec.CostUSD
		r.bus.Publish(bus.Event{
			WorkspaceID:  job.WorkspaceID,
			Provider:     job.Provider,
			AgentName:    "telemetry",
			RunID:        job.RunID,
			SpanID:       job.SpanID,
			ParentSpanID: job.ParentSpanID,
			Subagent:     job.Subagent,
			Type:         bus.EventMetric,
			Message:      fmt.Sprintf("Tokens [geschätzt / char-fallback]: ~%d in / ~%d out — ~$%.4f", rec.InputTokens, rec.OutputTokens, rec.CostUSD),
			Data:         map[string]any{"usage": rec, "estimated": true, "jobId": job.ID},
		})
	}

	res.finishedAt = time.Now().UTC()
	if watchdog.TimedOut() || errors.Is(err, context.DeadlineExceeded) {
		msg := fmt.Sprintf("Job %s nach Inaktivitäts-Timeout (%ds ohne Output/Aktivität) abgebrochen.", job.ID, job.TimeoutSec)
		r.bus.Publish(bus.Event{
			WorkspaceID:  job.WorkspaceID,
			Provider:     job.Provider,
			AgentName:    job.AgentName,
			RunID:        job.RunID,
			SpanID:       job.SpanID,
			ParentSpanID: job.ParentSpanID,
			Subagent:     job.Subagent,
			Type:         bus.EventError,
			Message:      msg,
			Data:         map[string]any{"jobId": job.ID, "status": JobFailed, "timeoutSec": job.TimeoutSec, "idleTimeout": true},
		})
		res.status = JobFailed
		res.errMsg = msg
		return res
	}
	if errors.Is(err, context.Canceled) {
		r.bus.Publish(bus.Event{
			WorkspaceID:  job.WorkspaceID,
			Provider:     job.Provider,
			AgentName:    "runner",
			RunID:        job.RunID,
			SpanID:       job.SpanID,
			ParentSpanID: job.ParentSpanID,
			Subagent:     job.Subagent,
			Type:         bus.EventHandoff,
			Message:      fmt.Sprintf("Job %s wurde per Kill-Switch gestoppt.", job.ID),
			Data:         map[string]any{"jobId": job.ID, "status": JobCanceled},
		})
		res.status = JobCanceled
		res.errMsg = "stopped by user"
		return res
	}
	if err != nil {
		r.bus.Publish(bus.Event{
			WorkspaceID:  job.WorkspaceID,
			Provider:     job.Provider,
			AgentName:    job.AgentName,
			RunID:        job.RunID,
			SpanID:       job.SpanID,
			ParentSpanID: job.ParentSpanID,
			Subagent:     job.Subagent,
			Type:         bus.EventError,
			Message:      fmt.Sprintf("Job %s fehlgeschlagen: %v", job.ID, err),
			Data:         map[string]any{"jobId": job.ID, "status": JobFailed},
		})
		res.status = JobFailed
		res.errMsg = err.Error()
		return res
	}

	// Verify read-only guardrail post-run if enforced.
	if isReadOnly && beforeFiles != nil {
		afterFiles := snapshotGitDirtyFiles(job.WorkspacePath)
		if violations := diffDirtySnapshots(beforeFiles, afterFiles); len(violations) > 0 {
			msg := fmt.Sprintf("Read-Only-Verletzung durch Subagent %s: unerlaubte Dateiänderungen erkannt (%s)", job.AgentName, strings.Join(violations, ", "))
			r.bus.Publish(bus.Event{
				WorkspaceID:  job.WorkspaceID,
				Provider:     job.Provider,
				AgentName:    job.AgentName,
				RunID:        job.RunID,
				SpanID:       job.SpanID,
				ParentSpanID: job.ParentSpanID,
				Subagent:     job.Subagent,
				Type:         bus.EventError,
				Message:      msg,
				Data:         map[string]any{"jobId": job.ID, "status": JobFailed, "violations": violations},
			})
			res.status = JobFailed
			res.errMsg = msg
			return res
		}
	}

	r.bus.Publish(bus.Event{
		WorkspaceID:  job.WorkspaceID,
		Provider:     job.Provider,
		AgentName:    job.AgentName,
		RunID:        job.RunID,
		SpanID:       job.SpanID,
		ParentSpanID: job.ParentSpanID,
		Subagent:     job.Subagent,
		Type:         bus.EventHandoff,
		Message:      fmt.Sprintf("Job %s abgeschlossen (Laufzeit %.1fs).", job.ID, res.finishedAt.Sub(job.StartedAt).Seconds()),
		Data:         map[string]any{"jobId": job.ID, "status": JobCompleted},
	})
	res.status = JobCompleted
	return res
}

// StopWorkspace immediately kills all active process groups for workspaceID across its directory lanes.
// If clearQueue is true, queued jobs in all lanes of workspaceID are also canceled.
func (r *Runner) StopWorkspace(workspaceID string, clearQueue bool) (stoppedActive bool, clearedCount int) {
	lanes := r.workspaceLanes(workspaceID)
	var canceledQueued []Job
	for _, lane := range lanes {
		lane.mu.Lock()
		if lane.activeCancel != nil {
			lane.activeCancel()
			stoppedActive = true
		}
		if clearQueue && len(lane.queue) > 0 {
			clearedCount += len(lane.queue)
			now := time.Now().UTC()
			for _, q := range lane.queue {
				q.Status = JobCanceled
				if q.Error == "" {
					q.Error = "canceled while queued"
				}
				q.FinishedAt = now
				canceledQueued = append(canceledQueued, *q)
			}
			lane.queue = []*Job{}
		}
		lane.mu.Unlock()
	}
	for _, cp := range canceledQueued {
		r.updateTrackedJob(cp, true)
		r.RecordJobHistory(cp)
		r.notifyJobLifecycle(cp)
	}
	return stoppedActive, clearedCount
}

// CancelQueuedJob removes a specific queued job before it starts running.
func (r *Runner) CancelQueuedJob(workspaceID, jobID string) bool {
	lanes := r.workspaceLanes(workspaceID)
	for _, lane := range lanes {
		lane.mu.Lock()
		for i, j := range lane.queue {
			if j.ID == jobID {
				j.Status = JobCanceled
				if j.Error == "" {
					j.Error = "canceled while queued"
				}
				j.FinishedAt = time.Now().UTC()
				cp := *j
				lane.queue = append(lane.queue[:i], lane.queue[i+1:]...)
				lane.mu.Unlock()
				r.updateTrackedJob(cp, true)
				r.RecordJobHistory(cp)
				r.notifyJobLifecycle(cp)
				return true
			}
		}
		lane.mu.Unlock()
	}
	return false
}

// CancelJob cancels either a currently running job or a queued job matching jobID in workspaceID.
func (r *Runner) CancelJob(workspaceID, jobID string) bool {
	if r.CancelQueuedJob(workspaceID, jobID) {
		return true
	}
	lanes := r.workspaceLanes(workspaceID)
	for _, lane := range lanes {
		lane.mu.Lock()
		if lane.active != nil && lane.active.ID == jobID && lane.activeCancel != nil {
			lane.activeCancel()
			lane.mu.Unlock()
			return true
		}
		lane.mu.Unlock()
	}
	return false
}

// State returns the aggregated live status, active job(s), and queue of a single workspace
// across all of its directory/worktree lanes.
func (r *Runner) State(workspaceID string) WorkspaceRuntimeState {
	lanes := r.workspaceLanes(workspaceID)
	st := WorkspaceRuntimeState{
		WorkspaceID: workspaceID,
		Status:      StatusIdle,
		ActiveJobs:  []*Job{},
		Queue:       []*Job{},
	}
	for _, lane := range lanes {
		lane.mu.Lock()
		if lane.active != nil {
			cp := *lane.active
			st.ActiveJobs = append(st.ActiveJobs, &cp)
			if st.ActiveJob == nil {
				st.ActiveJob = &cp
			}
			st.Status = StatusRunning
		} else if lane.blocked && st.Status == StatusIdle {
			st.Status = StatusBlocked
			st.BlockReason = lane.blockReason
		}
		for _, q := range lane.queue {
			cp := *q
			st.Queue = append(st.Queue, &cp)
		}
		lane.mu.Unlock()
	}
	sort.Slice(st.ActiveJobs, func(i, j int) bool {
		return st.ActiveJobs[i].CreatedAt.Before(st.ActiveJobs[j].CreatedAt)
	})
	sort.Slice(st.Queue, func(i, j int) bool {
		return st.Queue[i].CreatedAt.Before(st.Queue[j].CreatedAt)
	})
	if len(st.ActiveJobs) > 0 {
		st.ActiveJob = st.ActiveJobs[0]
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

func snapshotGitDirtyFiles(dir string) map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	st := gitops.Status(ctx, dir)
	if !st.IsGitRepo {
		return nil
	}
	out := make(map[string]string, len(st.ChangedFiles))
	for _, ch := range st.ChangedFiles {
		out[ch.Path] = ch.Status
	}
	return out
}

func isEphemeralReadOnlyPath(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	p := strings.ToLower(filepath.ToSlash(filepath.Clean(trimmed)))
	p = strings.TrimPrefix(p, "./")
	if p == "" || p == "." {
		return true
	}
	base := filepath.Base(p)
	switch base {
	case "handoff.md", "contracts.md", ".ds_store", "thumbs.db":
		return true
	}
	for _, ext := range []string{".log", ".tmp", ".jsonl", ".pid", ".bak"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	for _, prefix := range []string{
		".zenit-graph/", ".angular/", ".cache/",
		"state/", "logs/", "coverage/", "testresults/",
	} {
		if strings.HasPrefix(p, prefix) || strings.Contains(p, "/"+prefix) {
			return true
		}
	}
	return false
}

func diffDirtySnapshots(before, after map[string]string) []string {
	var changed []string
	for p, st := range after {
		if isEphemeralReadOnlyPath(p) {
			continue
		}
		if prev, ok := before[p]; !ok || prev != st {
			changed = append(changed, p)
		}
	}
	sort.Strings(changed)
	return changed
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

const maxJobOutputBufferBytes = 64 * 1024

// boundedTailBuffer retains at most max bytes from the tail of a stream while
// counting total bytes written for token-estimation fallback.
type boundedTailBuffer struct {
	max   int
	buf   []byte
	total int64
}

func newBoundedTailBuffer(maxBytes int) *boundedTailBuffer {
	if maxBytes <= 0 {
		maxBytes = maxJobOutputBufferBytes
	}
	return &boundedTailBuffer{max: maxBytes}
}

func (b *boundedTailBuffer) WriteString(s string) {
	if len(s) == 0 {
		return
	}
	b.total += int64(len(s))
	if b.max <= 0 {
		return
	}
	if len(s) >= b.max {
		if cap(b.buf) < b.max {
			b.buf = make([]byte, b.max)
		} else {
			b.buf = b.buf[:b.max]
		}
		copy(b.buf, s[len(s)-b.max:])
		return
	}
	if overflow := len(b.buf) + len(s) - b.max; overflow > 0 {
		copy(b.buf, b.buf[overflow:])
		b.buf = b.buf[:len(b.buf)-overflow]
	}
	if len(b.buf)+len(s) > cap(b.buf) {
		nextCap := cap(b.buf) * 2
		if nextCap < len(b.buf)+len(s) {
			nextCap = len(b.buf) + len(s)
		}
		if nextCap > b.max {
			nextCap = b.max
		}
		nb := make([]byte, len(b.buf), nextCap)
		copy(nb, b.buf)
		b.buf = nb
	}
	b.buf = append(b.buf, s...)
}

func (b *boundedTailBuffer) WriteByte(c byte) error {
	b.total++
	if b.max <= 0 {
		return nil
	}
	if len(b.buf) >= b.max {
		copy(b.buf, b.buf[1:])
		b.buf[len(b.buf)-1] = c
		return nil
	}
	b.buf = append(b.buf, c)
	return nil
}

func (b *boundedTailBuffer) String() string {
	return string(b.buf)
}

func (b *boundedTailBuffer) TotalBytes() int64 {
	return b.total
}

func newJobID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "job-" + hex.EncodeToString(b[:])
}
