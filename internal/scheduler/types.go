package scheduler

import (
	"context"
	"errors"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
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
