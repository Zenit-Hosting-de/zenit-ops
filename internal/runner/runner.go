package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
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
	laneWG               sync.WaitGroup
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

// WaitIdle blocks until all active workspace lane workers have finished
// executing and persisting history/events, or until ctx expires.
func (r *Runner) WaitIdle(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	done := make(chan struct{})
	go func() {
		r.laneWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func newJobID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return "job-" + hex.EncodeToString(b[:])
}
