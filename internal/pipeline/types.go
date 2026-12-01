package pipeline

import (
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

// LayerState enumerates all lifecycle states of an individual pipeline layer.
type LayerState string

const (
	StateIdle             LayerState = "IDLE"
	StateQueued           LayerState = "QUEUED"
	StateRunning          LayerState = "RUNNING"
	StateHookRunning      LayerState = "HOOK_RUNNING"
	StateWaitingUpstream  LayerState = "WAITING_UPSTREAM"
	StateAwaitingApproval LayerState = "AWAITING_APPROVAL"
	StateDone             LayerState = "DONE"
	StateFailed           LayerState = "FAILED"
	StateFailedHook       LayerState = "FAILED_HOOK"
	StateBlocked          LayerState = "BLOCKED"
	StateAborted          LayerState = "ABORTED"
	StateSkipped          LayerState = "SKIPPED"
)

// RunStatus enumerates the aggregate status of a PipelineRun.
type RunStatus string

const (
	RunRunning          RunStatus = "RUNNING"
	RunAwaitingApproval RunStatus = "AWAITING_APPROVAL"
	RunBlocked          RunStatus = "BLOCKED"
	RunDone             RunStatus = "DONE"
	RunFailed           RunStatus = "FAILED"
	RunAborted          RunStatus = "ABORTED"
)

// OutcomeStatus is the structured exit signal emitted by every ephemeral agent session.
type OutcomeStatus string

const (
	OutcomeDone          OutcomeStatus = "DONE"
	OutcomeNeedsUpstream OutcomeStatus = "NEEDS_UPSTREAM"
	OutcomeBlocked       OutcomeStatus = "BLOCKED"
)

// SessionOutcome represents the parsed result of an ephemeral layer session.
type SessionOutcome struct {
	Status       OutcomeStatus `json:"status"`
	Summary      string        `json:"summary,omitempty"`
	TargetLayer  string        `json:"targetLayer,omitempty"`
	Request      string        `json:"request,omitempty"`
	Reason       string        `json:"reason,omitempty"`
	ContractDiff string        `json:"contractDiff,omitempty"`
}

// ApprovalRequest describes an upstream layer execution awaiting explicit human approval.
type ApprovalRequest struct {
	ID           string    `json:"id"`
	FromLayer    string    `json:"fromLayer"`
	TargetLayer  string    `json:"targetLayer"`
	Request      string    `json:"request"`
	TargetBranch string    `json:"targetBranch,omitempty"`
	CreatedAt    time.Time `json:"createdAt"`
}

// HumanAnswerRecord stores a user's answer to a BLOCKED agent question so the session can resume.
type HumanAnswerRecord struct {
	Timestamp time.Time `json:"timestamp"`
	LayerID   string    `json:"layerId"`
	Question  string    `json:"question"`
	Answer    string    `json:"answer"`
}

// TransitionRecord logs a timestamped state transition within a pipeline run.
type TransitionRecord struct {
	Timestamp time.Time  `json:"timestamp"`
	LayerID   string     `json:"layerId"`
	State     LayerState `json:"state"`
	Message   string     `json:"message"`
}

// LayerExecution tracks runtime telemetry, git branch/worktree, hook output, and API/Contract changes for one layer repo.
type LayerExecution struct {
	LayerID         string     `json:"layerId"`
	LayerName       string     `json:"layerName"`
	Role            string     `json:"role,omitempty"`
	RepoPath        string     `json:"repoPath,omitempty"`
	WorkDir         string     `json:"workDir,omitempty"`
	WorktreeRoot    string     `json:"worktreeRoot,omitempty"`
	UsingWorktree   bool       `json:"usingWorktree,omitempty"`
	BaseBranch      string     `json:"baseBranch,omitempty"`
	Status          LayerState `json:"status"`
	Provider        string     `json:"provider"`
	Model           string     `json:"model,omitempty"`
	Effort          string     `json:"effort,omitempty"`
	RoutingReason   string     `json:"routingReason,omitempty"`
	Branch          string     `json:"branch,omitempty"`
	DirtyWarning    bool       `json:"dirtyWarning,omitempty"`
	StartedAt       time.Time  `json:"startedAt,omitempty"`
	FinishedAt      time.Time  `json:"finishedAt,omitempty"`
	RuntimeSec      float64    `json:"runtimeSec"`
	HookStatus      string     `json:"hookStatus,omitempty"` // RUNNING, PASSED, FAILED
	HookOutput      string     `json:"hookOutput,omitempty"`
	Summary         string     `json:"summary,omitempty"`
	LastError       string     `json:"lastError,omitempty"`
	RetryCount      int        `json:"retryCount"`
	UpstreamRequest string     `json:"upstreamRequest,omitempty"`
	ContractChanged bool       `json:"contractChanged,omitempty"`
	ChangedAPIFiles []string   `json:"changedApiFiles,omitempty"`
	ContractSnippet string     `json:"contractSnippet,omitempty"`
	PRURL           string     `json:"prUrl,omitempty"`
}

// resumeFrame remembers which downstream layer is waiting on an upstream layer to finish.
type resumeFrame struct {
	CallerLayerID string
	TargetLayerID string
	Request       string
}

// PipelineRun is the live state snapshot of an end-to-end multi-layer pipeline execution.
type PipelineRun struct {
	ID              string                     `json:"id"`
	WorkspaceID     string                     `json:"workspaceId"`
	Ticket          string                     `json:"ticket"`
	StartLayer      string                     `json:"startLayer"`
	Status          RunStatus                  `json:"status"`
	UseWorktrees    bool                       `json:"useWorktrees"`
	ActiveLayers    []string                   `json:"activeLayers,omitempty"`
	HopCount        int                        `json:"hopCount"`
	MaxHops         int                        `json:"maxHops"`
	AutoRetry       bool                       `json:"autoRetry"`
	CreatedAt       time.Time                  `json:"createdAt"`
	UpdatedAt       time.Time                  `json:"updatedAt"`
	FinishedAt      time.Time                  `json:"finishedAt,omitempty"`
	LayerOrder      []string                   `json:"layerOrder"`
	Layers          map[string]*LayerExecution `json:"layers"`
	PendingApproval *ApprovalRequest           `json:"pendingApproval,omitempty"`
	BlockedLayer    string                     `json:"blockedLayer,omitempty"`
	BlockedReason   string                     `json:"blockedReason,omitempty"`
	HumanAnswers    []HumanAnswerRecord        `json:"humanAnswers,omitempty"`
	AbortReason     string                     `json:"abortReason,omitempty"`
	History         []TransitionRecord         `json:"history"`
}

// StartRequest defines the payload to start a new pipeline run.
type StartRequest struct {
	StartLayer   string `json:"startLayer"`
	Ticket       string `json:"ticket"`
	AutoRetry    bool   `json:"autoRetry"`
	UseWorktrees *bool  `json:"useWorktrees,omitempty"`
}

// PipelineReview aggregates unified diffs across all repos touched in a pipeline run.
type PipelineReview struct {
	RunID        string                   `json:"runId"`
	WorkspaceID  string                   `json:"workspaceId"`
	Ticket       string                   `json:"ticket"`
	Layers       []gitops.LayerReviewDiff `json:"layers"`
	ChangedRepos int                      `json:"changedRepos"`
}

// CreatePRsRequest configures 1-click linked Pull Request creation across a pipeline run.
type CreatePRsRequest struct {
	TitlePrefix string   `json:"titlePrefix,omitempty"`
	Draft       bool     `json:"draft,omitempty"`
	LayerIDs    []string `json:"layerIds,omitempty"`
}

// LinkedPRsResult reports the created/reused Pull Requests for all changed repos in a run.
type LinkedPRsResult struct {
	RunID   string            `json:"runId"`
	Results []gitops.PRResult `json:"results"`
}
