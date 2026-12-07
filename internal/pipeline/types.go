package pipeline

import (
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
)

// LayerState enumerates all lifecycle states of an individual pipeline layer.
type LayerState string

const (
	StateIdle             LayerState = "IDLE"
	StatePlanning         LayerState = "PLANNING"
	StateQueued           LayerState = "QUEUED"
	StateRunning          LayerState = "RUNNING"
	StateHookRunning      LayerState = "HOOK_RUNNING"
	StateWaitingUpstream  LayerState = "WAITING_UPSTREAM"
	StateAwaitingApproval LayerState = "AWAITING_APPROVAL"
	StateNeedsReview      LayerState = "NEEDS_REVIEW"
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
	OutcomeFailed        OutcomeStatus = "FAILED"
	OutcomeNeedsUpstream OutcomeStatus = "NEEDS_UPSTREAM"
	OutcomeBlocked       OutcomeStatus = "BLOCKED"
	OutcomeNeedsReview   OutcomeStatus = "NEEDS_REVIEW"
)

// SessionOutcome represents the parsed result of an ephemeral layer session.
type SessionOutcome struct {
	Status         OutcomeStatus `json:"status"`
	Summary        string        `json:"summary,omitempty"`
	TargetLayer    string        `json:"targetLayer,omitempty"`
	Request        string        `json:"request,omitempty"`
	Reason         string        `json:"reason,omitempty"`
	ContractDiff   string        `json:"contractDiff,omitempty"`
	ChangedFiles   []string      `json:"changedFiles,omitempty"`
	TestsRun       []string      `json:"testsRun,omitempty"`
	OpenQuestions  []string      `json:"openQuestions,omitempty"`
	ExplicitMarker bool          `json:"explicitMarker,omitempty"`
}

// UpstreamArtifact stores a structured handoff artifact emitted by an upstream layer
// so Fan-In barriers can merge multiple upstream contract diffs without overwriting.
type UpstreamArtifact struct {
	FromLayer       string   `json:"fromLayer"`
	Summary         string   `json:"summary,omitempty"`
	ContractSummary string   `json:"contractSummary,omitempty"`
	ChangedAPIFiles []string `json:"changedApiFiles,omitempty"`
	UpstreamRequest string   `json:"upstreamRequest,omitempty"`
}

// PlannedLayerTask captures the orchestrator's decomposed subtask instructions for one layer.
type PlannedLayerTask struct {
	LayerID            string   `json:"layerId"`
	Subagent           string   `json:"subagent,omitempty"`
	SubtaskPrompt      string   `json:"subtaskPrompt,omitempty"`
	AcceptanceCriteria []string `json:"acceptanceCriteria,omitempty"`
	FocusFiles         []string `json:"focusFiles,omitempty"`
	AffectedRoutes     []string `json:"affectedRoutes,omitempty"`
	AffectedTests      []string `json:"affectedTests,omitempty"`
	DependsOn          []string `json:"dependsOn,omitempty"`
	RiskLevel          string   `json:"riskLevel,omitempty"`
	RiskScore          int      `json:"riskScore,omitempty"`
	Skip               bool     `json:"skip,omitempty"`
	SkipReason         string   `json:"skipReason,omitempty"`
}

// OrchestratorPlan represents the hybrid Zero-LLM + Master-LLM plan produced before layer execution.
type OrchestratorPlan struct {
	Mode           string                      `json:"mode"` // "zero-llm" or "hybrid-llm"
	Rationale      string                      `json:"rationale,omitempty"`
	SelectedLayers []string                    `json:"selectedLayers"`
	RiskLevel      string                      `json:"riskLevel,omitempty"`
	RiskScore      int                         `json:"riskScore,omitempty"`
	Tasks          map[string]PlannedLayerTask `json:"tasks"`
	GeneratedAt    time.Time                   `json:"generatedAt"`
}

// SynthesisReport consolidates outcomes across all layers, static diff gates, and optional verifier review.
type SynthesisReport struct {
	Verdict          string    `json:"verdict"` // "PASS", "WARN", "CHANGES_REQUESTED", "FAILED"
	Summary          string    `json:"summary"`
	CompletedLayers  []string  `json:"completedLayers"`
	SkippedLayers    []string  `json:"skippedLayers,omitempty"`
	ContractLayers   []string  `json:"contractLayers,omitempty"`
	CriticalFindings int       `json:"criticalFindings"`
	WarningFindings  int       `json:"warningFindings"`
	VerifierAgent    string    `json:"verifierAgent,omitempty"`
	VerifierVerdict  string    `json:"verifierVerdict,omitempty"`
	VerifierOutput   string    `json:"verifierOutput,omitempty"`
	AffectedLayers   []string  `json:"affectedLayers,omitempty"`
	GeneratedAt      time.Time `json:"generatedAt"`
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

// PendingApproval aliases ApprovalRequest for multi-layer parallel approval tracking.
type PendingApproval = ApprovalRequest

// LayerInputContext stores persisted per-layer handoff/retry/HITL context injected into the next execution.
type LayerInputContext struct {
	FromLayer             string              `json:"fromLayer,omitempty"`
	ContractSummary       string              `json:"contractSummary,omitempty"`
	UpstreamRequest       string              `json:"upstreamRequest,omitempty"`
	UpstreamResult        string              `json:"upstreamResult,omitempty"`
	RetryErrorLog         string              `json:"retryErrorLog,omitempty"`
	PriorErrorReason      string              `json:"priorErrorReason,omitempty"`
	HumanAnswer           string              `json:"humanAnswer,omitempty"`
	ContinuationNote      string              `json:"continuationNote,omitempty"`
	PriorAnswers          []HumanAnswerRecord `json:"priorAnswers,omitempty"`
	WorktreeResumeSummary string              `json:"worktreeResumeSummary,omitempty"`
	Artifacts             []UpstreamArtifact  `json:"artifacts,omitempty"`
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

// LayerExecution tracks runtime telemetry, git branch/worktree, hook output, subagent spec,
// diff-review findings, and API/Contract changes for one layer repo.
type LayerExecution struct {
	LayerID              string             `json:"layerId"`
	LayerName            string             `json:"layerName"`
	Role                 string             `json:"role,omitempty"`
	AgentProfile         string             `json:"agentProfile,omitempty"`
	Access               string             `json:"access,omitempty"`
	SpanID               string             `json:"spanId,omitempty"`
	RepoPath             string             `json:"repoPath,omitempty"`
	WorkDir              string             `json:"workDir,omitempty"`
	WorktreeRoot         string             `json:"worktreeRoot,omitempty"`
	UsingWorktree        bool               `json:"usingWorktree,omitempty"`
	WorktreeCleaned      bool               `json:"worktreeCleaned,omitempty"`
	BaseBranch           string             `json:"baseBranch,omitempty"`
	Status               LayerState         `json:"status"`
	Provider             string             `json:"provider"`
	Model                string             `json:"model,omitempty"`
	Effort               string             `json:"effort,omitempty"`
	RoutingReason        string             `json:"routingReason,omitempty"`
	Branch               string             `json:"branch,omitempty"`
	DirtyWarning         bool               `json:"dirtyWarning,omitempty"`
	TimeoutSec           int                `json:"timeoutSec,omitempty"`
	DependsOn            []string           `json:"dependsOn,omitempty"`
	SubtaskPrompt        string             `json:"subtaskPrompt,omitempty"`
	AcceptanceCriteria   []string           `json:"acceptanceCriteria,omitempty"`
	StartedAt            time.Time          `json:"startedAt,omitempty"`
	FinishedAt           time.Time          `json:"finishedAt,omitempty"`
	RuntimeSec           float64            `json:"runtimeSec"`
	HookStatus           string             `json:"hookStatus,omitempty"` // RUNNING, PASSED, FAILED
	HookOutput           string             `json:"hookOutput,omitempty"`
	Summary              string             `json:"summary,omitempty"`
	LastError            string             `json:"lastError,omitempty"`
	RetryCount           int                `json:"retryCount"`
	UpstreamRequest      string             `json:"upstreamRequest,omitempty"`
	ContractChanged      bool               `json:"contractChanged,omitempty"`
	ChangedAPIFiles      []string           `json:"changedApiFiles,omitempty"`
	ContractSnippet      string             `json:"contractSnippet,omitempty"`
	ReviewSafe           *bool              `json:"reviewSafe,omitempty"`
	ReviewFindings       []reviewer.Finding `json:"reviewFindings,omitempty"`
	MissingOutcomeMarker bool               `json:"missingOutcomeMarker,omitempty"`
	PRURL                string             `json:"prUrl,omitempty"`
	LastActivityAt       time.Time          `json:"lastActivityAt,omitempty"`
	LastActivityMsg      string             `json:"lastActivityMsg,omitempty"`
	EventCount           int                `json:"eventCount,omitempty"`
	ToolCallCount        int                `json:"toolCallCount,omitempty"`
	LiveChangedFiles     []string           `json:"liveChangedFiles,omitempty"`
	InputTokens          int64              `json:"inputTokens,omitempty"`
	OutputTokens         int64              `json:"outputTokens,omitempty"`
	CacheTokens          int64              `json:"cacheTokens,omitempty"`
	TotalTokens          int64              `json:"totalTokens,omitempty"`
	CostUSD              float64            `json:"costUsd,omitempty"`
	CurrentPhase         string             `json:"currentPhase,omitempty"`
	HookRuntimeSec       float64            `json:"hookRuntimeSec,omitempty"`
	LayerOnly            bool               `json:"layerOnly,omitempty"`
}

// LiveFileChange describes a modified/untracked file currently present in a layer's worktree.
type LiveFileChange struct {
	Status string `json:"status"`
	Path   string `json:"path"`
}

// SteuererHubNode describes a single node (hub or spoke) in the Steuerer Hub-and-Spoke topology.
type SteuererHubNode struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Role          string `json:"role"`
	Status        string `json:"status"`
	Access        string `json:"access,omitempty"`
	SkippedReason string `json:"skippedReason,omitempty"`
}

// SteuererHubEdge describes a directed communication or dispatch edge in the Steuerer Hub topology.
type SteuererHubEdge struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Kind   string `json:"kind"` // "dispatch" | "direct" | "mediation"
	Status string `json:"status,omitempty"`
}

// QueuedMediation describes a spoke upstream request currently waiting in the mediation queue.
type QueuedMediation struct {
	FromLayerID   string `json:"fromLayerId"`
	TargetLayerID string `json:"targetLayerId"`
	Request       string `json:"request"`
}

// SteuererHubView provides a structured, UI-ready Hub-and-Spoke topology snapshot for orchestrator runs.
type SteuererHubView struct {
	HubLayerID       string            `json:"hubLayerId"`
	PlanRationale    string            `json:"planRationale,omitempty"`
	ParseWarning     string            `json:"parseWarning,omitempty"`
	Nodes            []SteuererHubNode `json:"nodes"`
	Edges            []SteuererHubEdge `json:"edges"`
	QueuedMediations []QueuedMediation `json:"queuedMediations,omitempty"`
}

// LiveLayerSnapshot aggregates live runtime metrics, worktree files, commits, and output tail for one layer.
type LiveLayerSnapshot struct {
	LayerID         string           `json:"layerId"`
	LayerName       string           `json:"layerName"`
	Status          LayerState       `json:"status"`
	Provider        string           `json:"provider"`
	Model           string           `json:"model,omitempty"`
	Effort          string           `json:"effort,omitempty"`
	Branch          string           `json:"branch,omitempty"`
	WorkDir         string           `json:"workDir,omitempty"`
	ElapsedSec      float64          `json:"elapsedSec"`
	IdleSec         float64          `json:"idleSec"`
	TimeoutSec      int              `json:"timeoutSec,omitempty"`
	EventCount      int              `json:"eventCount"`
	ToolCallCount   int              `json:"toolCallCount"`
	LastActivityAt  time.Time        `json:"lastActivityAt,omitempty"`
	LastActivityMsg string           `json:"lastActivityMsg,omitempty"`
	InputTokens     int64            `json:"inputTokens,omitempty"`
	OutputTokens    int64            `json:"outputTokens,omitempty"`
	CacheTokens     int64            `json:"cacheTokens,omitempty"`
	TotalTokens     int64            `json:"totalTokens,omitempty"`
	CostUSD         float64          `json:"costUsd,omitempty"`
	CurrentPhase    string           `json:"currentPhase,omitempty"`
	HookRuntimeSec  float64          `json:"hookRuntimeSec,omitempty"`
	ChangedFiles    []LiveFileChange `json:"changedFiles"`
	RecentCommits   []string         `json:"recentCommits"`
	OutputTail      []string         `json:"outputTail"`
}

// PipelineLiveSnapshot is returned by GET /api/workspaces/{id}/pipeline/{runId}/live for rich live observability.
type PipelineLiveSnapshot struct {
	RunID        string              `json:"runId"`
	WorkspaceID  string              `json:"workspaceId"`
	Status       RunStatus           `json:"status"`
	RunCostUSD   float64             `json:"runCostUsd"`
	TotalTokens  int64               `json:"totalTokens,omitempty"`
	DurationSec  float64             `json:"durationSec,omitempty"`
	CostSummary  *RunCostSummary     `json:"costSummary,omitempty"`
	HubView      *SteuererHubView    `json:"hubView,omitempty"`
	UpdatedAt    time.Time           `json:"updatedAt"`
	Layers       []LiveLayerSnapshot `json:"layers"`
	RecentEvents []bus.Event         `json:"recentEvents"`
}

// resumeFrame remembers which downstream layer is waiting on an upstream layer to finish.
type resumeFrame struct {
	CallerLayerID string `json:"callerLayerId"`
	TargetLayerID string `json:"targetLayerId"`
	Request       string `json:"request"`
}

type queuedUpstreamRequest struct {
	Frame   resumeFrame       `json:"frame"`
	Context LayerInputContext `json:"context"`
}

// DefaultAutoMergeTargetBranch is the fallback local target branch for Auto-Merge when unspecified.
const DefaultAutoMergeTargetBranch = "develop"

// DefaultProtectedBranches lists branch names and prefix/* patterns that Auto-Merge never targets by default.
var DefaultProtectedBranches = []string{"main", "master", "prod", "production", "release/*", "hotfix/*"}

// PipelineRun is the live state snapshot of an end-to-end multi-layer pipeline execution.
type PipelineRun struct {
	ID                    string                             `json:"id"`
	WorkspaceID           string                             `json:"workspaceId"`
	Ticket                string                             `json:"ticket"`
	StartLayer            string                             `json:"startLayer"`
	Status                RunStatus                          `json:"status"`
	UseWorktrees          bool                               `json:"useWorktrees"`
	AutoPlan              bool                               `json:"autoPlan,omitempty"`
	EnableVerifier        bool                               `json:"enableVerifier,omitempty"`
	VerifierAgent         string                             `json:"verifierAgent,omitempty"`
	StrictOutcome         bool                               `json:"strictOutcome,omitempty"`
	MaxCostUSD            float64                            `json:"maxCostUsd,omitempty"`
	RunCostUSD            float64                            `json:"runCostUsd,omitempty"`
	TotalTokens           int64                              `json:"totalTokens,omitempty"`
	DurationSec           float64                            `json:"durationSec,omitempty"`
	CostSummary           *RunCostSummary                    `json:"costSummary,omitempty"`
	HubView               *SteuererHubView                   `json:"hubView,omitempty"`
	TimeoutSec            int                                `json:"timeoutSec,omitempty"`
	ActiveLayers          []string                           `json:"activeLayers,omitempty"`
	HopCount              int                                `json:"hopCount"`
	MaxHops               int                                `json:"maxHops"`
	AutoRetry             bool                               `json:"autoRetry"`
	AutoCreatePRs         bool                               `json:"autoCreatePRs,omitempty"`
	AutoPRDraft           bool                               `json:"autoPRDraft,omitempty"`
	AutoMergeToDevelop    bool                               `json:"autoMergeToDevelop,omitempty"`
	AutoMergeTargetBranch string                             `json:"autoMergeTargetBranch,omitempty"`
	ProtectedBranches     []string                           `json:"protectedBranches,omitempty"`
	MaxVerifierFixLoops   int                                `json:"maxVerifierFixLoops,omitempty"`
	VerifierFixCount      int                                `json:"verifierFixCount,omitempty"`
	AutoPRError           string                             `json:"autoPrError,omitempty"`
	AutoMergeStatus       string                             `json:"autoMergeStatus,omitempty"` // pending, merged, failed, skipped
	AutoMergeError        string                             `json:"autoMergeError,omitempty"`
	DeployResults         []PipelineDeployLayerResult        `json:"deployResults,omitempty"`
	CreatedAt             time.Time                          `json:"createdAt"`
	UpdatedAt             time.Time                          `json:"updatedAt"`
	FinishedAt            time.Time                          `json:"finishedAt,omitempty"`
	LayerOrder            []string                           `json:"layerOrder"`
	Layers                map[string]*LayerExecution         `json:"layers"`
	Plan                  *OrchestratorPlan                  `json:"plan,omitempty"`
	Synthesis             *SynthesisReport                   `json:"synthesis,omitempty"`
	PendingApproval       *ApprovalRequest                   `json:"pendingApproval,omitempty"`
	PendingApprovals      map[string]*PendingApproval        `json:"pendingApprovals,omitempty"`
	BlockedLayer          string                             `json:"blockedLayer,omitempty"`
	BlockedReason         string                             `json:"blockedReason,omitempty"`
	BlockedLayers         map[string]string                  `json:"blockedLayers,omitempty"`
	HumanAnswers          []HumanAnswerRecord                `json:"humanAnswers,omitempty"`
	AbortReason           string                             `json:"abortReason,omitempty"`
	History               []TransitionRecord                 `json:"history"`
	ResumeStack           []resumeFrame                      `json:"resumeStack,omitempty"`
	VisitCount            map[string]int                     `json:"visitCount,omitempty"`
	PendingContext        map[string]LayerInputContext       `json:"pendingContext,omitempty"`
	PendingInputs         map[string][]UpstreamArtifact      `json:"pendingInputs,omitempty"`
	PendingUpstreamQueue  map[string][]queuedUpstreamRequest `json:"pendingUpstreamQueue,omitempty"`
	ExpectedParents       map[string][]string                `json:"expectedParents,omitempty"`
	CompletedParents      map[string][]string                `json:"completedParents,omitempty"`
}

// StartRequest defines the payload to start a new pipeline run.
type StartRequest struct {
	StartLayer            string   `json:"startLayer"`
	Ticket                string   `json:"ticket"`
	AutoRetry             bool     `json:"autoRetry"`
	UseWorktrees          *bool    `json:"useWorktrees,omitempty"`
	AutoPlan              bool     `json:"autoPlan,omitempty"`
	EnableVerifier        bool     `json:"enableVerifier,omitempty"`
	VerifierAgent         string   `json:"verifierAgent,omitempty"`
	StrictOutcome         bool     `json:"strictOutcome,omitempty"`
	MaxCostUSD            float64  `json:"maxCostUsd,omitempty"`
	TimeoutSec            int      `json:"timeoutSec,omitempty"`
	AutoCreatePRs         bool     `json:"autoCreatePRs,omitempty"`
	AutoPRDraft           bool     `json:"autoPRDraft,omitempty"`
	AutoMergeToDevelop    bool     `json:"autoMergeToDevelop,omitempty"`
	AutoMergeTargetBranch string   `json:"autoMergeTargetBranch,omitempty"`
	ProtectedBranches     []string `json:"protectedBranches,omitempty"`
	MaxVerifierFixLoops   int      `json:"maxVerifierFixLoops,omitempty"`
}

// RetryOptions configures granular retry behavior for an existing pipeline run.
type RetryOptions struct {
	LayerID   string `json:"layerId,omitempty"`
	Note      string `json:"note,omitempty"`
	LayerOnly bool   `json:"layerOnly,omitempty"`
	AllFailed bool   `json:"allFailed,omitempty"`
	Provider  string `json:"provider,omitempty"`
	Model     string `json:"model,omitempty"`
	Effort    string `json:"effort,omitempty"`
	// MaxCostUSD raises the run's per-run cost cap before relaunch; lower values are ignored.
	MaxCostUSD float64 `json:"maxCostUsd,omitempty"`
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
	TitlePrefix        string   `json:"titlePrefix,omitempty"`
	Draft              bool     `json:"draft,omitempty"`
	LayerIDs           []string `json:"layerIds,omitempty"`
	DryRun             bool     `json:"dryRun,omitempty"`
	AutoMergeWhenGreen *bool    `json:"autoMergeWhenGreen,omitempty"`
}

// PRPreviewItem describes a planned Pull/Merge Request produced during a dry-run preview.
type PRPreviewItem struct {
	LayerID      string   `json:"layerId"`
	LayerName    string   `json:"layerName"`
	Role         string   `json:"role,omitempty"`
	RepoPath     string   `json:"repoPath"`
	Branch       string   `json:"branch"`
	BaseBranch   string   `json:"baseBranch,omitempty"`
	Title        string   `json:"title"`
	Body         string   `json:"body"`
	CommitMsg    string   `json:"commitMsg,omitempty"`
	Draft        bool     `json:"draft,omitempty"`
	ChangedFiles []string `json:"changedFiles,omitempty"`
	CommitCount  int      `json:"commitCount,omitempty"`
	DiffStat     string   `json:"diffStat,omitempty"`
}

// LinkedPRsResult reports the created/reused Pull Requests (or dry-run preview) for all changed repos in a run.
type LinkedPRsResult struct {
	RunID   string            `json:"runId"`
	DryRun  bool              `json:"dryRun,omitempty"`
	Results []gitops.PRResult `json:"results"`
	Preview []PRPreviewItem   `json:"preview,omitempty"`
}

// PipelineMergeLayerResult reports the local git merge outcome for one layer in a pipeline run.
type PipelineMergeLayerResult struct {
	LayerID         string `json:"layerId"`
	LayerName       string `json:"layerName"`
	RepoPath        string `json:"repoPath"`
	SourceBranch    string `json:"sourceBranch"`
	TargetBranch    string `json:"targetBranch,omitempty"`
	Strategy        string `json:"strategy,omitempty"`
	Merged          bool   `json:"merged"`
	Skipped         bool   `json:"skipped,omitempty"`
	CommitSHA       string `json:"commitSha,omitempty"`
	WorktreeDeleted bool   `json:"worktreeDeleted,omitempty"`
	BranchDeleted   bool   `json:"branchDeleted,omitempty"`
	Message         string `json:"message,omitempty"`
	Error           string `json:"error,omitempty"`
}

// PipelineDeployLayerResult reports the deployment outcome for one layer in a pipeline run.
type PipelineDeployLayerResult struct {
	LayerID           string    `json:"layerId"`
	LayerName         string    `json:"layerName"`
	Mode              string    `json:"mode"` // "gitlab-ci" | "ssh" | "none"
	Environment       string    `json:"environment,omitempty"`
	Target            string    `json:"target,omitempty"`
	TargetBranch      string    `json:"targetBranch,omitempty"`
	PreCommand        string    `json:"preCommand,omitempty"`
	Command           string    `json:"command,omitempty"`
	HealthCheckURL    string    `json:"healthCheckUrl,omitempty"`
	RollbackCommand   string    `json:"rollbackCommand,omitempty"`
	DryRun            bool      `json:"dryRun,omitempty"`
	Phase             string    `json:"phase,omitempty"` // "waiting_for_mr" | "waiting_for_ci" | "pre_command" | "deploying_ssh" | "health_check" | "rolling_back" | "done"
	Status            string    `json:"status"`          // "running" | "deployed" | "rolled_back" | "ci_triggered" | "dry_run" | "skipped" | "failed"
	Host              string    `json:"host,omitempty"`
	ExitCode          int       `json:"exitCode,omitempty"`
	PreCommandOutput  string    `json:"preCommandOutput,omitempty"`
	Stdout            string    `json:"stdout,omitempty"`
	Stderr            string    `json:"stderr,omitempty"`
	HealthCheckStatus string    `json:"healthCheckStatus,omitempty"` // "passed" | "failed" | "skipped"
	HealthCheckOutput string    `json:"healthCheckOutput,omitempty"`
	RollbackStatus    string    `json:"rollbackStatus,omitempty"` // "rolled_back" | "rollback_failed"
	RollbackOutput    string    `json:"rollbackOutput,omitempty"`
	CleanupDone       bool      `json:"cleanupDone,omitempty"`
	PRURL             string    `json:"prUrl,omitempty"`
	Message           string    `json:"message,omitempty"`
	Error             string    `json:"error,omitempty"`
	StartedAt         time.Time `json:"startedAt,omitempty"`
	FinishedAt        time.Time `json:"finishedAt,omitempty"`
}
