package autopilot

import (
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

// GoalStatus enumerates the lifecycle states of an autonomous multi-ticket Goal.
type GoalStatus string

const (
	GoalDraft     GoalStatus = "draft"
	GoalPlanning  GoalStatus = "planning"
	GoalActive    GoalStatus = "active"
	GoalPaused    GoalStatus = "paused"
	GoalCompleted GoalStatus = "completed"
	GoalFailed    GoalStatus = "failed"
)

// GoalProgress aggregates live Kanban task completion metrics for a Goal.
type GoalProgress struct {
	TotalTasks      int `json:"totalTasks"`
	CompletedTasks  int `json:"completedTasks"`
	InProgressTasks int `json:"inProgressTasks"`
	ReviewTasks     int `json:"reviewTasks"`
	BacklogTasks    int `json:"backlogTasks"`
	Percent         int `json:"percent"`
}

// Goal represents a high-level engineering objective decomposed into dependency-ordered
// workspace tasks and executed autonomously by the Autopilot engine.
type Goal struct {
	ID                    string         `json:"id"`
	WorkspaceID           string         `json:"workspaceId"`
	Title                 string         `json:"title"`
	Description           string         `json:"description"`
	Status                GoalStatus     `json:"status"`
	Priority              tasks.Priority `json:"priority"`
	TargetLayers          []string       `json:"targetLayers,omitempty"`
	AutoCreatePRs         bool           `json:"autoCreatePRs,omitempty"`
	AutoPRDraft           bool           `json:"autoPRDraft,omitempty"`
	AutoMergeToDevelop    bool           `json:"autoMergeToDevelop,omitempty"`
	AutoMergeTargetBranch string         `json:"autoMergeTargetBranch,omitempty"`
	ProtectedBranches     []string       `json:"protectedBranches,omitempty"`
	UseWorktrees          bool           `json:"useWorktrees,omitempty"`
	EnableVerifier        bool           `json:"enableVerifier,omitempty"`
	MaxVerifierFixLoops   int            `json:"maxVerifierFixLoops,omitempty"`
	AutoPlan              bool           `json:"autoPlan,omitempty"`
	MaxRetriesPerTask     int            `json:"maxRetriesPerTask,omitempty"`
	MaxConcurrentRuns     int            `json:"maxConcurrentRuns,omitempty"`
	StopOnFailure         bool           `json:"stopOnFailure,omitempty"`
	TargetReleaseTag      string         `json:"targetReleaseTag,omitempty"`
	Progress              GoalProgress   `json:"progress"`
	CreatedAt             time.Time      `json:"createdAt"`
	UpdatedAt             time.Time      `json:"updatedAt"`
	StartedAt             *time.Time     `json:"startedAt,omitempty"`
	CompletedAt           *time.Time     `json:"completedAt,omitempty"`
}

// GoalPatch defines partial updates applied to an existing Goal. Nil pointer fields are untouched.
type GoalPatch struct {
	Title                 *string         `json:"title,omitempty"`
	Description           *string         `json:"description,omitempty"`
	Status                *GoalStatus     `json:"status,omitempty"`
	Priority              *tasks.Priority `json:"priority,omitempty"`
	TargetLayers          *[]string       `json:"targetLayers,omitempty"`
	AutoCreatePRs         *bool           `json:"autoCreatePRs,omitempty"`
	AutoPRDraft           *bool           `json:"autoPRDraft,omitempty"`
	AutoMergeToDevelop    *bool           `json:"autoMergeToDevelop,omitempty"`
	AutoMergeTargetBranch *string         `json:"autoMergeTargetBranch,omitempty"`
	ProtectedBranches     *[]string       `json:"protectedBranches,omitempty"`
	UseWorktrees          *bool           `json:"useWorktrees,omitempty"`
	EnableVerifier        *bool           `json:"enableVerifier,omitempty"`
	MaxVerifierFixLoops   *int            `json:"maxVerifierFixLoops,omitempty"`
	AutoPlan              *bool           `json:"autoPlan,omitempty"`
	MaxRetriesPerTask     *int            `json:"maxRetriesPerTask,omitempty"`
	MaxConcurrentRuns     *int            `json:"maxConcurrentRuns,omitempty"`
	StopOnFailure         *bool           `json:"stopOnFailure,omitempty"`
	TargetReleaseTag      *string         `json:"targetReleaseTag,omitempty"`
	StartedAt             *time.Time      `json:"startedAt,omitempty"`
	CompletedAt           *time.Time      `json:"completedAt,omitempty"`
}

// WorkspaceConfig configures autonomous background pipeline dispatch for a single workspace.
type WorkspaceConfig struct {
	Enabled                bool       `json:"enabled"`
	MaxConcurrentPipelines int        `json:"maxConcurrentPipelines"`
	AutoCreatePRs          bool       `json:"autoCreatePRs"`
	AutoPRDraft            bool       `json:"autoPRDraft"`
	AutoMergeToDevelop     bool       `json:"autoMergeToDevelop,omitempty"`
	AutoMergeTargetBranch  string     `json:"autoMergeTargetBranch,omitempty"`
	ProtectedBranches      []string   `json:"protectedBranches,omitempty"`
	UseWorktrees           bool       `json:"useWorktrees"`
	EnableVerifier         bool       `json:"enableVerifier"`
	MaxVerifierFixLoops    int        `json:"maxVerifierFixLoops"`
	AutoPlan               bool       `json:"autoPlan"`
	DefaultStartLayer      string     `json:"defaultStartLayer,omitempty"`
	PauseOnFailure         bool       `json:"pauseOnFailure"`
	LastTickAt             *time.Time `json:"lastTickAt,omitempty"`
	LastAction             string     `json:"lastAction,omitempty"`
	LastError              string     `json:"lastError,omitempty"`
}

// DefaultWorkspaceConfig returns safe default Autopilot settings for a workspace.
func DefaultWorkspaceConfig() WorkspaceConfig {
	return WorkspaceConfig{
		Enabled:                false,
		MaxConcurrentPipelines: 3,
		UseWorktrees:           true,
		EnableVerifier:         true,
		MaxVerifierFixLoops:    1,
		AutoPlan:               true,
		PauseOnFailure:         false,
	}
}

// TicketDraft is an intermediate ticket blueprint produced by instant or AI goal decomposition.
type TicketDraft struct {
	Title          string         `json:"title"`
	Description    string         `json:"description"`
	Priority       tasks.Priority `json:"priority"`
	TargetLayer    string         `json:"targetLayer,omitempty"`
	Tags           []string       `json:"tags,omitempty"`
	DependsOnIndex []int          `json:"dependsOnIndex,omitempty"`
}

// TickResult summarizes what a single Engine.TickWorkspace invocation observed and dispatched.
type TickResult struct {
	WorkspaceID string   `json:"workspaceId"`
	Started     []string `json:"started"`
	RunIDs      []string `json:"runIds"`
	ActiveRuns  int      `json:"activeRuns"`
	QueuedTasks int      `json:"queuedTasks"`
	Message     string   `json:"message"`
}
