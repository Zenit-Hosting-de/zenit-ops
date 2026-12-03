package selfdev

import (
	"errors"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
)

// Run kinds.
const (
	KindVerify   = "verify"
	KindPromote  = "promote"
	KindAutoLoop = "auto-loop"
	KindRollback = "rollback"
)

// Run lifecycle statuses.
const (
	StatusRunning        = "RUNNING"
	StatusPassed         = "PASSED"
	StatusReadyToPromote = "READY_TO_PROMOTE"
	StatusFailed         = "FAILED"
	StatusCanceled       = "CANCELED"
)

// Step lifecycle statuses.
const (
	StepStatusPending = "PENDING"
	StepStatusRunning = "RUNNING"
	StepStatusPassed  = "PASSED"
	StepStatusFailed  = "FAILED"
	StepStatusSkipped = "SKIPPED"
)

// Sentinel errors returned by Manager pre-flight checks.
var (
	ErrNotZenitOpsRepo  = errors.New("workspace is not a zenit-ops repository")
	ErrRunAlreadyActive = errors.New("a self-dev run is already active for this workspace")
	ErrBackupNotFound   = errors.New("backup binary (.prev) not found")
)

// Status describes the live self-development environment, harness, toolchain,
// isolated dev stack, production daemon, and recent self-dev runs.
type Status struct {
	IsZenitOpsRepo      bool            `json:"isZenitOpsRepo"`
	RepoPath            string          `json:"repoPath"`
	CurrentVersion      string          `json:"currentVersion"`
	GitBranch           string          `json:"gitBranch"`
	GitCommit           string          `json:"gitCommit"`
	GitDirty            bool            `json:"gitDirty"`
	ChangedFiles        []string        `json:"changedFiles"`
	TargetBinary        string          `json:"targetBinary"`
	BackupBinary        string          `json:"backupBinary"`
	HasBackup           bool            `json:"hasBackup"`
	RunningExecutable   string          `json:"runningExecutable"`
	HarnessReady        bool            `json:"harnessReady"`
	MissingHarnessFiles []string        `json:"missingHarnessFiles"`
	Toolchain           ToolchainStatus `json:"toolchain"`
	DevStack            DevStackStatus  `json:"devStack"`
	Prod                ProdStatus      `json:"prod"`
	ActiveRun           *Run            `json:"activeRun"`
	LastRun             *Run            `json:"lastRun"`
	RecentRuns          []Run           `json:"recentRuns"`
}

// ToolchainStatus reports local compiler and browser availability.
type ToolchainStatus struct {
	GoVersion      string `json:"goVersion"`
	NodeVersion    string `json:"nodeVersion"`
	NpmVersion     string `json:"npmVersion"`
	HasNodeModules bool   `json:"hasNodeModules"`
	HasChrome      bool   `json:"hasChrome"`
	ChromePath     string `json:"chromePath"`
	GoFound        bool   `json:"goFound"`
	NodeFound      bool   `json:"nodeFound"`
	NpmFound       bool   `json:"npmFound"`
}

// DevStackStatus reports the isolated self-development backend (:3334) and frontend (:4200).
type DevStackStatus struct {
	BackendRunning  bool   `json:"backendRunning"`
	BackendHealthy  bool   `json:"backendHealthy"`
	BackendURL      string `json:"backendUrl"`
	FrontendRunning bool   `json:"frontendRunning"`
	FrontendHealthy bool   `json:"frontendHealthy"`
	FrontendURL     string `json:"frontendUrl"`
}

// ProdStatus reports the active production Zenit Ops daemon instance.
type ProdStatus struct {
	Running bool   `json:"running"`
	Healthy bool   `json:"healthy"`
	Port    int    `json:"port"`
	PID     int    `json:"pid"`
	Mode    string `json:"mode"`
}

// StepResult records one verification, agent, browser QA, or promote step.
type StepResult struct {
	ID          string     `json:"id"`
	Name        string     `json:"name"`
	Phase       string     `json:"phase"`
	Iteration   int        `json:"iteration,omitempty"`
	Status      string     `json:"status"`
	Command     string     `json:"command,omitempty"`
	DurationSec float64    `json:"durationSec"`
	ExitCode    int        `json:"exitCode"`
	Output      string     `json:"output,omitempty"`
	StartedAt   time.Time  `json:"startedAt"`
	FinishedAt  *time.Time `json:"finishedAt,omitempty"`
}

// BrowserSummary summarizes a single live headless browser route audit.
type BrowserSummary struct {
	Route         string `json:"route"`
	URL           string `json:"url"`
	Passed        bool   `json:"passed"`
	Score         int    `json:"score"`
	Grade         string `json:"grade"`
	ConsoleErrors int    `json:"consoleErrors"`
	NetworkErrors int    `json:"networkErrors"`
	Summary       string `json:"summary"`
}

// Run captures the complete state and history of one self-dev execution.
type Run struct {
	ID               string           `json:"id"`
	WorkspaceID      string           `json:"workspaceId"`
	RepoPath         string           `json:"repoPath"`
	Kind             string           `json:"kind"`
	Status           string           `json:"status"`
	Task             string           `json:"task,omitempty"`
	Provider         string           `json:"provider,omitempty"`
	Model            string           `json:"model,omitempty"`
	Effort           string           `json:"effort,omitempty"`
	SessionID        string           `json:"sessionId,omitempty"`
	Iteration        int              `json:"iteration"`
	MaxIterations    int              `json:"maxIterations"`
	Steps            []StepResult     `json:"steps"`
	BrowserResults   []BrowserSummary `json:"browserResults"`
	PromotedBinary   string           `json:"promotedBinary,omitempty"`
	BackupBinary     string           `json:"backupBinary,omitempty"`
	RolledBack       bool             `json:"rolledBack"`
	HealthOK         bool             `json:"healthOk"`
	RestartScheduled bool             `json:"restartScheduled"`
	Summary          string           `json:"summary"`
	Error            string           `json:"error,omitempty"`
	AgentOutput      string           `json:"agentOutput,omitempty"`
	LogTail          string           `json:"logTail,omitempty"`
	StartedAt        time.Time        `json:"startedAt"`
	FinishedAt       *time.Time       `json:"finishedAt,omitempty"`
	DurationSec      float64          `json:"durationSec"`
}

// VerifyOptions configures the verification pipeline.
type VerifyOptions struct {
	Fast        bool     `json:"fast"`
	SkipTests   bool     `json:"skipTests"`
	CSSOnly     bool     `json:"cssOnly"`
	WithBrowser bool     `json:"withBrowser"`
	BrowserURL  string   `json:"browserUrl"`
	Routes      []string `json:"routes"`
}

// PromoteOptions configures safe atomic binary promotion.
type PromoteOptions struct {
	TargetBinary         string `json:"targetBinary"`
	Port                 int    `json:"port"`
	Fast                 bool   `json:"fast"`
	SkipTests            bool   `json:"skipTests"`
	SkipVerify           bool   `json:"skipVerify"`
	WithBrowser          bool   `json:"withBrowser"`
	NoRestart            bool   `json:"noRestart"`
	InProcessSelfRestart bool   `json:"inProcessSelfRestart"`
}

// RollbackOptions configures rollback to the previous backup binary (.prev).
type RollbackOptions struct {
	TargetBinary string `json:"targetBinary"`
	Port         int    `json:"port"`
	NoRestart    bool   `json:"noRestart"`
}

// AutoLoopOptions configures the autonomous AI implement -> verify -> fix loop.
type AutoLoopOptions struct {
	Task          string `json:"task"`
	Provider      string `json:"provider"`
	Model         string `json:"model"`
	Effort        string `json:"effort"`
	MaxIterations int    `json:"maxIterations"`
	FastVerify    bool   `json:"fastVerify"`
	WithBrowser   bool   `json:"withBrowser"`
	BrowserURL    string `json:"browserUrl"`
	AutoPromote   bool   `json:"autoPromote"`
	Port          int    `json:"port"`
}

// DetectOptions configures live environment inspection in Detect.
type DetectOptions struct {
	Workspace    *config.Workspace
	RepoPath     string
	TargetBinary string
	Version      string
	ProdPort     int
	DataDir      string
	DevStack     *devstack.Manager
}

// cloneRun creates a deep copy of Run so concurrent readers never race with mutations.
func cloneRun(src Run) Run {
	cp := src
	if src.Steps != nil {
		cp.Steps = make([]StepResult, len(src.Steps))
		for i, st := range src.Steps {
			stCopy := st
			if st.FinishedAt != nil {
				t := *st.FinishedAt
				stCopy.FinishedAt = &t
			}
			cp.Steps[i] = stCopy
		}
	} else {
		cp.Steps = []StepResult{}
	}
	if src.BrowserResults != nil {
		cp.BrowserResults = make([]BrowserSummary, len(src.BrowserResults))
		copy(cp.BrowserResults, src.BrowserResults)
	} else {
		cp.BrowserResults = []BrowserSummary{}
	}
	if src.FinishedAt != nil {
		t := *src.FinishedAt
		cp.FinishedAt = &t
	}
	return cp
}
