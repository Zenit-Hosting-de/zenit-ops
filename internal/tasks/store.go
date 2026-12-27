package tasks

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

// Status represents a Kanban column state for a project task.
type Status string

const (
	StatusBacklog    Status = "backlog"
	StatusInProgress Status = "in_progress"
	StatusReview     Status = "review"
	StatusDone       Status = "done"
)

// Priority represents the urgency level of a project task.
type Priority string

const (
	PriorityLow      Priority = "low"
	PriorityMedium   Priority = "medium"
	PriorityHigh     Priority = "high"
	PriorityCritical Priority = "critical"
)

// Common unified task/ticket categories.
const (
	CategoryTask     = "task"
	CategoryBug      = "bug"
	CategoryIncident = "incident"
	CategoryFeature  = "feature"
	CategoryChore    = "chore"
	CategorySupport  = "support"
)

// TriageStatus lifecycle values for background AI triage.
const (
	TriageStatusPending = "pending"
	TriageStatusRunning = "running"
	TriageStatusDone    = "done"
	TriageStatusFailed  = "failed"
)

const (
	fileLockTimeout  = 10 * time.Second
	fileLockStaleAge = 15 * time.Second
)

var (
	// ErrNotFound is returned when a requested task does not exist in the workspace.
	ErrNotFound = errors.New("task not found")
	// ErrInvalidTask is returned when a task payload fails validation.
	ErrInvalidTask = errors.New("invalid task")
)

// Task models a persistent Kanban board item / ticket scoped to a single workspace.
type Task struct {
	ID                  string     `json:"id"`
	WorkspaceID         string     `json:"workspaceId"`
	Title               string     `json:"title"`
	Description         string     `json:"description"`
	Status              Status     `json:"status"`
	Priority            Priority   `json:"priority"`
	Category            string     `json:"category,omitempty"`
	Source              string     `json:"source,omitempty"`
	AutoTriage          bool       `json:"autoTriage,omitempty"`
	TriageStatus        string     `json:"triageStatus,omitempty"`
	TriageSummary       string     `json:"triageSummary,omitempty"`
	TriageRootCause     string     `json:"triageRootCause,omitempty"`
	TriageFixPlan       string     `json:"triageFixPlan,omitempty"`
	TriageAffectedFiles []string   `json:"triageAffectedFiles,omitempty"`
	TriageUpdatedAt     *time.Time `json:"triageUpdatedAt,omitempty"`
	TriageError         string     `json:"triageError,omitempty"`
	TargetLayer         string     `json:"targetLayer,omitempty"`
	Tags                []string   `json:"tags"`
	GitHubIssue         int        `json:"githubIssue,omitempty"`
	PipelineRunID       string     `json:"pipelineRunId,omitempty"`
	JobID               string     `json:"jobId,omitempty"`
	SubagentRunID       string     `json:"subagentRunId,omitempty"`
	Branch              string     `json:"branch,omitempty"`
	WorktreePath        string     `json:"worktreePath,omitempty"`
	ForgeIssueURL       string     `json:"forgeIssueUrl,omitempty"`
	ForgeProvider       string     `json:"forgeProvider,omitempty"`
	PRURLs              []string   `json:"prUrls,omitempty"`
	GoalID              string     `json:"goalId,omitempty"`
	DependsOn           []string   `json:"dependsOn,omitempty"`
	AutoRetryCount      int        `json:"autoRetryCount,omitempty"`
	LastError           string     `json:"lastError,omitempty"`
	ReleaseTag          string     `json:"releaseTag,omitempty"`
	CreatedAt           time.Time  `json:"createdAt"`
	UpdatedAt           time.Time  `json:"updatedAt"`
}

// TaskPatch defines partial updates applied to an existing Task.
// Nil pointer fields are left untouched.
type TaskPatch struct {
	Title               *string    `json:"title,omitempty"`
	Description         *string    `json:"description,omitempty"`
	Status              *Status    `json:"status,omitempty"`
	Priority            *Priority  `json:"priority,omitempty"`
	Category            *string    `json:"category,omitempty"`
	Source              *string    `json:"source,omitempty"`
	AutoTriage          *bool      `json:"autoTriage,omitempty"`
	TriageStatus        *string    `json:"triageStatus,omitempty"`
	TriageSummary       *string    `json:"triageSummary,omitempty"`
	TriageRootCause     *string    `json:"triageRootCause,omitempty"`
	TriageFixPlan       *string    `json:"triageFixPlan,omitempty"`
	TriageAffectedFiles *[]string  `json:"triageAffectedFiles,omitempty"`
	TriageUpdatedAt     *time.Time `json:"triageUpdatedAt,omitempty"`
	TriageError         *string    `json:"triageError,omitempty"`
	TargetLayer         *string    `json:"targetLayer,omitempty"`
	Tags                *[]string  `json:"tags,omitempty"`
	GitHubIssue         *int       `json:"githubIssue,omitempty"`
	PipelineRunID       *string    `json:"pipelineRunId,omitempty"`
	JobID               *string    `json:"jobId,omitempty"`
	SubagentRunID       *string    `json:"subagentRunId,omitempty"`
	Branch              *string    `json:"branch,omitempty"`
	WorktreePath        *string    `json:"worktreePath,omitempty"`
	ForgeIssueURL       *string    `json:"forgeIssueUrl,omitempty"`
	ForgeProvider       *string    `json:"forgeProvider,omitempty"`
	PRURLs              *[]string  `json:"prUrls,omitempty"`
	GoalID              *string    `json:"goalId,omitempty"`
	DependsOn           *[]string  `json:"dependsOn,omitempty"`
	AutoRetryCount      *int       `json:"autoRetryCount,omitempty"`
	LastError           *string    `json:"lastError,omitempty"`
	ReleaseTag          *string    `json:"releaseTag,omitempty"`
}

type fileStamp struct {
	exists  bool
	modTime time.Time
	size    int64
}

func (a fileStamp) equal(b fileStamp) bool {
	if a.exists != b.exists {
		return false
	}
	if !a.exists {
		return true
	}
	return a.size == b.size && a.modTime.Equal(b.modTime)
}

// Store persists workspace Kanban tasks permanently under <dataDir>/tasks/<workspaceId>.json.
// Reads verify on-disk file metadata (mtime/size) and writes acquire a cross-process advisory
// lockfile + reload-before-mutate so multiple processes (daemon + MCP CLI) never clobber updates.
type Store struct {
	mu     sync.RWMutex
	dir    string
	byWS   map[string][]Task
	stamps map[string]fileStamp
}

// NewStore opens or initializes a persistent task store under <dataDir>/tasks.
func NewStore(dataDir string) (*Store, error) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return nil, fmt.Errorf("%w: dataDir is required", ErrInvalidTask)
	}
	dir := filepath.Join(dataDir, "tasks")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create tasks directory: %w", err)
	}
	s := &Store{
		dir:    dir,
		byWS:   make(map[string][]Task),
		stamps: make(map[string]fileStamp),
	}
	if err := s.loadAll(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) workspaceFilePath(wsID string) string {
	return filepath.Join(s.dir, wsID+".json")
}

func (s *Store) loadAll() error {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return fmt.Errorf("read tasks directory: %w", err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasPrefix(name, ".") || !strings.HasSuffix(name, ".json") {
			continue
		}
		wsID := strings.TrimSuffix(name, ".json")
		validWS, err := validateWorkspaceID(wsID)
		if err != nil || validWS != wsID {
			continue
		}
		if err := s.reloadWorkspaceLocked(validWS); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) reloadWorkspaceLocked(wsID string) error {
	target := s.workspaceFilePath(wsID)
	info, err := os.Stat(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.byWS[wsID] = []Task{}
			s.stamps[wsID] = fileStamp{exists: false}
			return nil
		}
		return fmt.Errorf("stat task file %s: %w", filepath.Base(target), err)
	}

	raw, err := os.ReadFile(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.byWS[wsID] = []Task{}
			s.stamps[wsID] = fileStamp{exists: false}
			return nil
		}
		return fmt.Errorf("read task file %s: %w", filepath.Base(target), err)
	}

	var loaded []Task
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &loaded); err != nil {
			return fmt.Errorf("parse task file %s: %w", filepath.Base(target), err)
		}
	}
	if loaded == nil {
		loaded = []Task{}
	}
	for i := range loaded {
		loaded[i].WorkspaceID = wsID
		if loaded[i].Status == "" {
			loaded[i].Status = StatusBacklog
		}
		if loaded[i].Priority == "" {
			loaded[i].Priority = PriorityMedium
		}
		loaded[i].Category = NormalizeCategory(loaded[i].Category)
		if loaded[i].Tags == nil {
			loaded[i].Tags = []string{}
		}
	}
	s.byWS[wsID] = loaded
	s.stamps[wsID] = fileStamp{
		exists:  true,
		modTime: info.ModTime(),
		size:    info.Size(),
	}
	return nil
}

func (s *Store) statWorkspaceFile(wsID string) fileStamp {
	info, err := os.Stat(s.workspaceFilePath(wsID))
	if err != nil {
		return fileStamp{exists: false}
	}
	return fileStamp{
		exists:  true,
		modTime: info.ModTime(),
		size:    info.Size(),
	}
}

// refreshWorkspaceIfChanged checks the on-disk file mtime/size and reloads the workspace cache
// only when another process has created, modified, or removed the file.
func (s *Store) refreshWorkspaceIfChanged(wsID string) {
	if _, err := validateWorkspaceID(wsID); err != nil {
		return
	}
	cur := s.statWorkspaceFile(wsID)

	s.mu.RLock()
	prev, known := s.stamps[wsID]
	s.mu.RUnlock()
	if known && prev.equal(cur) {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	cur = s.statWorkspaceFile(wsID)
	if prev, known = s.stamps[wsID]; known && prev.equal(cur) {
		return
	}
	_ = s.reloadWorkspaceLocked(wsID)
}

// List returns all tasks for a workspace sorted by priority weight descending,
// then updatedAt descending.
func (s *Store) List(workspaceID string) []Task {
	wsID := strings.TrimSpace(workspaceID)
	s.refreshWorkspaceIfChanged(wsID)

	s.mu.RLock()
	items := s.byWS[wsID]
	out := make([]Task, len(items))
	for i, t := range items {
		out[i] = cloneTask(t)
	}
	s.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		wi, wj := priorityWeight(out[i].Priority), priorityWeight(out[j].Priority)
		if wi != wj {
			return wi > wj
		}
		if !out[i].UpdatedAt.Equal(out[j].UpdatedAt) {
			return out[i].UpdatedAt.After(out[j].UpdatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Get retrieves a single task by workspace and task ID.
func (s *Store) Get(workspaceID, taskID string) (Task, bool) {
	wsID := strings.TrimSpace(workspaceID)
	taskID = strings.TrimSpace(taskID)
	s.refreshWorkspaceIfChanged(wsID)

	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, t := range s.byWS[wsID] {
		if t.ID == taskID {
			return cloneTask(t), true
		}
	}
	return Task{}, false
}

// Create validates and persists a new task for the specified workspace.
func (s *Store) Create(workspaceID string, t Task) (Task, error) {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return Task{}, err
	}

	title := strings.TrimSpace(t.Title)
	if title == "" {
		return Task{}, fmt.Errorf("%w: title is required", ErrInvalidTask)
	}

	status := Status(strings.ToLower(strings.TrimSpace(string(t.Status))))
	if status == "" {
		status = StatusBacklog
	}
	if !isValidStatus(status) {
		return Task{}, fmt.Errorf("%w: unsupported status %q", ErrInvalidTask, t.Status)
	}

	priority := Priority(strings.ToLower(strings.TrimSpace(string(t.Priority))))
	if priority == "" {
		priority = PriorityMedium
	}
	if !isValidPriority(priority) {
		return Task{}, fmt.Errorf("%w: unsupported priority %q", ErrInvalidTask, t.Priority)
	}

	if t.GitHubIssue < 0 {
		return Task{}, fmt.Errorf("%w: githubIssue must be non-negative", ErrInvalidTask)
	}
	if t.AutoRetryCount < 0 {
		return Task{}, fmt.Errorf("%w: autoRetryCount must be non-negative", ErrInvalidTask)
	}

	triageStatus := strings.ToLower(strings.TrimSpace(t.TriageStatus))
	if !isValidTriageStatus(triageStatus) {
		return Task{}, fmt.Errorf("%w: unsupported triageStatus %q", ErrInvalidTask, t.TriageStatus)
	}

	var triageUpdatedAt *time.Time
	if t.TriageUpdatedAt != nil && !t.TriageUpdatedAt.IsZero() {
		ts := t.TriageUpdatedAt.UTC()
		triageUpdatedAt = &ts
	}

	now := time.Now().UTC()
	created := Task{
		ID:                  newTaskID(),
		WorkspaceID:         wsID,
		Title:               title,
		Description:         strings.TrimSpace(t.Description),
		Status:              status,
		Priority:            priority,
		Category:            NormalizeCategory(t.Category),
		Source:              strings.ToLower(strings.TrimSpace(t.Source)),
		AutoTriage:          t.AutoTriage,
		TriageStatus:        triageStatus,
		TriageSummary:       strings.TrimSpace(t.TriageSummary),
		TriageRootCause:     strings.TrimSpace(t.TriageRootCause),
		TriageFixPlan:       strings.TrimSpace(t.TriageFixPlan),
		TriageAffectedFiles: cleanStringSlice(t.TriageAffectedFiles, false),
		TriageUpdatedAt:     triageUpdatedAt,
		TriageError:         strings.TrimSpace(t.TriageError),
		TargetLayer:         strings.TrimSpace(t.TargetLayer),
		Tags:                cleanStringSlice(t.Tags, true),
		GitHubIssue:         t.GitHubIssue,
		PipelineRunID:       strings.TrimSpace(t.PipelineRunID),
		JobID:               strings.TrimSpace(t.JobID),
		SubagentRunID:       strings.TrimSpace(t.SubagentRunID),
		Branch:              strings.TrimSpace(t.Branch),
		WorktreePath:        strings.TrimSpace(t.WorktreePath),
		ForgeIssueURL:       strings.TrimSpace(t.ForgeIssueURL),
		ForgeProvider:       strings.TrimSpace(t.ForgeProvider),
		PRURLs:              cleanStringSlice(t.PRURLs, false),
		GoalID:              strings.TrimSpace(t.GoalID),
		DependsOn:           cleanStringSlice(t.DependsOn, false),
		AutoRetryCount:      t.AutoRetryCount,
		LastError:           strings.TrimSpace(t.LastError),
		ReleaseTag:          strings.TrimSpace(t.ReleaseTag),
		CreatedAt:           now,
		UpdatedAt:           now,
	}

	unlock, err := acquireFileLock(s.workspaceFilePath(wsID)+".lock", fileLockTimeout, fileLockStaleAge)
	if err != nil {
		return Task{}, err
	}
	defer unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reloadWorkspaceLocked(wsID); err != nil {
		return Task{}, err
	}

	next := make([]Task, len(s.byWS[wsID])+1)
	copy(next, s.byWS[wsID])
	next[len(next)-1] = created

	if err := s.saveWorkspaceLocked(wsID, next); err != nil {
		return Task{}, err
	}
	s.byWS[wsID] = next
	return cloneTask(created), nil
}

// Update applies a partial TaskPatch to an existing task and persists the change atomically.
func (s *Store) Update(workspaceID, taskID string, patch TaskPatch) (Task, error) {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return Task{}, err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return Task{}, ErrNotFound
	}

	unlock, err := acquireFileLock(s.workspaceFilePath(wsID)+".lock", fileLockTimeout, fileLockStaleAge)
	if err != nil {
		return Task{}, err
	}
	defer unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reloadWorkspaceLocked(wsID); err != nil {
		return Task{}, err
	}

	current := s.byWS[wsID]
	idx := -1
	for i := range current {
		if current[i].ID == taskID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Task{}, ErrNotFound
	}

	updated := cloneTask(current[idx])
	if patch.Title != nil {
		title := strings.TrimSpace(*patch.Title)
		if title == "" {
			return Task{}, fmt.Errorf("%w: title cannot be empty", ErrInvalidTask)
		}
		updated.Title = title
	}
	if patch.Description != nil {
		updated.Description = strings.TrimSpace(*patch.Description)
	}
	if patch.Status != nil {
		st := Status(strings.ToLower(strings.TrimSpace(string(*patch.Status))))
		if !isValidStatus(st) {
			return Task{}, fmt.Errorf("%w: unsupported status %q", ErrInvalidTask, *patch.Status)
		}
		updated.Status = st
	}
	if patch.Priority != nil {
		pr := Priority(strings.ToLower(strings.TrimSpace(string(*patch.Priority))))
		if !isValidPriority(pr) {
			return Task{}, fmt.Errorf("%w: unsupported priority %q", ErrInvalidTask, *patch.Priority)
		}
		updated.Priority = pr
	}
	if patch.Category != nil {
		updated.Category = NormalizeCategory(*patch.Category)
	}
	if patch.Source != nil {
		updated.Source = strings.ToLower(strings.TrimSpace(*patch.Source))
	}
	if patch.AutoTriage != nil {
		updated.AutoTriage = *patch.AutoTriage
	}
	if patch.TriageStatus != nil {
		ts := strings.ToLower(strings.TrimSpace(*patch.TriageStatus))
		if !isValidTriageStatus(ts) {
			return Task{}, fmt.Errorf("%w: unsupported triageStatus %q", ErrInvalidTask, *patch.TriageStatus)
		}
		updated.TriageStatus = ts
	}
	if patch.TriageSummary != nil {
		updated.TriageSummary = strings.TrimSpace(*patch.TriageSummary)
	}
	if patch.TriageRootCause != nil {
		updated.TriageRootCause = strings.TrimSpace(*patch.TriageRootCause)
	}
	if patch.TriageFixPlan != nil {
		updated.TriageFixPlan = strings.TrimSpace(*patch.TriageFixPlan)
	}
	if patch.TriageAffectedFiles != nil {
		updated.TriageAffectedFiles = cleanStringSlice(*patch.TriageAffectedFiles, false)
	}
	if patch.TriageUpdatedAt != nil {
		if patch.TriageUpdatedAt.IsZero() {
			updated.TriageUpdatedAt = nil
		} else {
			ts := patch.TriageUpdatedAt.UTC()
			updated.TriageUpdatedAt = &ts
		}
	}
	if patch.TriageError != nil {
		updated.TriageError = strings.TrimSpace(*patch.TriageError)
	}
	if patch.TargetLayer != nil {
		updated.TargetLayer = strings.TrimSpace(*patch.TargetLayer)
	}
	if patch.Tags != nil {
		updated.Tags = cleanStringSlice(*patch.Tags, true)
	}
	if patch.GitHubIssue != nil {
		if *patch.GitHubIssue < 0 {
			return Task{}, fmt.Errorf("%w: githubIssue must be non-negative", ErrInvalidTask)
		}
		updated.GitHubIssue = *patch.GitHubIssue
	}
	if patch.PipelineRunID != nil {
		updated.PipelineRunID = strings.TrimSpace(*patch.PipelineRunID)
	}
	if patch.JobID != nil {
		updated.JobID = strings.TrimSpace(*patch.JobID)
	}
	if patch.SubagentRunID != nil {
		updated.SubagentRunID = strings.TrimSpace(*patch.SubagentRunID)
	}
	if patch.Branch != nil {
		updated.Branch = strings.TrimSpace(*patch.Branch)
	}
	if patch.WorktreePath != nil {
		updated.WorktreePath = strings.TrimSpace(*patch.WorktreePath)
	}
	if patch.ForgeIssueURL != nil {
		updated.ForgeIssueURL = strings.TrimSpace(*patch.ForgeIssueURL)
	}
	if patch.ForgeProvider != nil {
		updated.ForgeProvider = strings.TrimSpace(*patch.ForgeProvider)
	}
	if patch.PRURLs != nil {
		updated.PRURLs = cleanStringSlice(*patch.PRURLs, false)
	}
	if patch.GoalID != nil {
		updated.GoalID = strings.TrimSpace(*patch.GoalID)
	}
	if patch.DependsOn != nil {
		updated.DependsOn = cleanStringSlice(*patch.DependsOn, false)
	}
	if patch.AutoRetryCount != nil {
		if *patch.AutoRetryCount < 0 {
			return Task{}, fmt.Errorf("%w: autoRetryCount must be non-negative", ErrInvalidTask)
		}
		updated.AutoRetryCount = *patch.AutoRetryCount
	}
	if patch.LastError != nil {
		updated.LastError = strings.TrimSpace(*patch.LastError)
	}
	if patch.ReleaseTag != nil {
		updated.ReleaseTag = strings.TrimSpace(*patch.ReleaseTag)
	}
	updated.UpdatedAt = time.Now().UTC()

	next := make([]Task, len(current))
	copy(next, current)
	next[idx] = updated

	if err := s.saveWorkspaceLocked(wsID, next); err != nil {
		return Task{}, err
	}
	s.byWS[wsID] = next
	return cloneTask(updated), nil
}

// UpdateByPipelineRun updates the status and merges any newly created PR URLs on all tasks
// in wsID linked to pipeline run runID. Returns the updated tasks (empty slice if none matched).
func (s *Store) UpdateByPipelineRun(wsID, runID, status string, prURLs []string) ([]Task, error) {
	cleanWS, err := validateWorkspaceID(wsID)
	if err != nil {
		return nil, err
	}
	runID = strings.TrimSpace(runID)
	if runID == "" {
		return []Task{}, nil
	}

	var parsedStatus Status
	if sTrim := strings.ToLower(strings.TrimSpace(status)); sTrim != "" {
		parsedStatus = Status(sTrim)
		if !isValidStatus(parsedStatus) {
			return nil, fmt.Errorf("%w: unsupported status %q", ErrInvalidTask, status)
		}
	}
	cleanedPRs := cleanStringSlice(prURLs, false)

	unlock, err := acquireFileLock(s.workspaceFilePath(cleanWS)+".lock", fileLockTimeout, fileLockStaleAge)
	if err != nil {
		return nil, err
	}
	defer unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reloadWorkspaceLocked(cleanWS); err != nil {
		return nil, err
	}

	current := s.byWS[cleanWS]
	next := make([]Task, len(current))
	copy(next, current)

	now := time.Now().UTC()
	updated := make([]Task, 0)
	for i := range next {
		if next[i].PipelineRunID != runID {
			continue
		}
		t := cloneTask(next[i])
		if parsedStatus != "" {
			t.Status = parsedStatus
		}
		if len(cleanedPRs) > 0 {
			merged := append(append([]string(nil), t.PRURLs...), cleanedPRs...)
			t.PRURLs = cleanStringSlice(merged, false)
		}
		t.UpdatedAt = now
		next[i] = t
		updated = append(updated, cloneTask(t))
	}

	if len(updated) == 0 {
		return []Task{}, nil
	}
	if err := s.saveWorkspaceLocked(cleanWS, next); err != nil {
		return nil, err
	}
	s.byWS[cleanWS] = next
	return updated, nil
}

// UpdateByJobID updates the status on all tasks in wsID linked to runner job jobID.
// Returns the updated tasks (empty slice if none matched).
func (s *Store) UpdateByJobID(wsID, jobID, status string) ([]Task, error) {
	cleanWS, err := validateWorkspaceID(wsID)
	if err != nil {
		return nil, err
	}
	jobID = strings.TrimSpace(jobID)
	if jobID == "" {
		return []Task{}, nil
	}

	var parsedStatus Status
	if sTrim := strings.ToLower(strings.TrimSpace(status)); sTrim != "" {
		parsedStatus = Status(sTrim)
		if !isValidStatus(parsedStatus) {
			return nil, fmt.Errorf("%w: unsupported status %q", ErrInvalidTask, status)
		}
	}

	unlock, err := acquireFileLock(s.workspaceFilePath(cleanWS)+".lock", fileLockTimeout, fileLockStaleAge)
	if err != nil {
		return nil, err
	}
	defer unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reloadWorkspaceLocked(cleanWS); err != nil {
		return nil, err
	}

	current := s.byWS[cleanWS]
	next := make([]Task, len(current))
	copy(next, current)

	now := time.Now().UTC()
	updated := make([]Task, 0)
	for i := range next {
		if next[i].JobID != jobID {
			continue
		}
		t := cloneTask(next[i])
		if parsedStatus != "" {
			t.Status = parsedStatus
		}
		t.UpdatedAt = now
		next[i] = t
		updated = append(updated, cloneTask(t))
	}

	if len(updated) == 0 {
		return []Task{}, nil
	}
	if err := s.saveWorkspaceLocked(cleanWS, next); err != nil {
		return nil, err
	}
	s.byWS[cleanWS] = next
	return updated, nil
}

// ListByGoal returns all tasks for a workspace belonging to goalID, sorted by priority weight
// descending, then CreatedAt ascending (oldest first) for predictable execution order.
func (s *Store) ListByGoal(wsID, goalID string) []Task {
	wsID = strings.TrimSpace(wsID)
	goalID = strings.TrimSpace(goalID)
	if wsID == "" || goalID == "" {
		return []Task{}
	}
	s.refreshWorkspaceIfChanged(wsID)

	s.mu.RLock()
	items := s.byWS[wsID]
	out := make([]Task, 0)
	for _, t := range items {
		if t.GoalID == goalID {
			out = append(out, cloneTask(t))
		}
	}
	s.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		wi, wj := priorityWeight(out[i].Priority), priorityWeight(out[j].Priority)
		if wi != wj {
			return wi > wj
		}
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.Before(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// FindNextReady returns the highest-priority backlog task in wsID (optionally filtered to goalID)
// whose DependsOn task IDs are all satisfied (either missing/deleted or in StatusReview/StatusDone).
// Priority order: critical > high > medium > low, tie-broken by oldest CreatedAt.
func (s *Store) FindNextReady(wsID, goalID string) (Task, bool) {
	wsID = strings.TrimSpace(wsID)
	goalID = strings.TrimSpace(goalID)
	if wsID == "" {
		return Task{}, false
	}
	s.refreshWorkspaceIfChanged(wsID)

	s.mu.RLock()
	items := s.byWS[wsID]
	byID := make(map[string]Status, len(items))
	for _, t := range items {
		byID[t.ID] = t.Status
	}

	candidates := make([]Task, 0)
	for _, t := range items {
		if t.Status != StatusBacklog {
			continue
		}
		if goalID != "" && t.GoalID != goalID {
			continue
		}
		ready := true
		for _, depID := range t.DependsOn {
			depID = strings.TrimSpace(depID)
			if depID == "" || depID == t.ID {
				continue
			}
			depStatus, exists := byID[depID]
			if !exists {
				// Missing/deleted dependencies are considered satisfied.
				continue
			}
			if depStatus != StatusReview && depStatus != StatusDone {
				ready = false
				break
			}
		}
		if ready {
			candidates = append(candidates, cloneTask(t))
		}
	}
	s.mu.RUnlock()

	if len(candidates) == 0 {
		return Task{}, false
	}

	sort.Slice(candidates, func(i, j int) bool {
		wi, wj := priorityWeight(candidates[i].Priority), priorityWeight(candidates[j].Priority)
		if wi != wj {
			return wi > wj
		}
		if !candidates[i].CreatedAt.Equal(candidates[j].CreatedAt) {
			return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
		}
		return candidates[i].ID < candidates[j].ID
	})
	return candidates[0], true
}

// DeleteByGoal deletes all tasks belonging to goalID in wsID and returns the number of deleted tasks.
func (s *Store) DeleteByGoal(wsID, goalID string) (int, error) {
	cleanWS, err := validateWorkspaceID(wsID)
	if err != nil {
		return 0, err
	}
	goalID = strings.TrimSpace(goalID)
	if goalID == "" {
		return 0, nil
	}

	unlock, err := acquireFileLock(s.workspaceFilePath(cleanWS)+".lock", fileLockTimeout, fileLockStaleAge)
	if err != nil {
		return 0, err
	}
	defer unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reloadWorkspaceLocked(cleanWS); err != nil {
		return 0, err
	}

	current := s.byWS[cleanWS]
	next := make([]Task, 0, len(current))
	deleted := 0
	for _, t := range current {
		if t.GoalID == goalID {
			deleted++
			continue
		}
		next = append(next, t)
	}
	if deleted == 0 {
		return 0, nil
	}

	if err := s.saveWorkspaceLocked(cleanWS, next); err != nil {
		return 0, err
	}
	s.byWS[cleanWS] = next
	return deleted, nil
}

// Delete removes a task from a workspace and persists the updated list atomically.
func (s *Store) Delete(workspaceID, taskID string) error {
	wsID, err := validateWorkspaceID(workspaceID)
	if err != nil {
		return err
	}
	taskID = strings.TrimSpace(taskID)
	if taskID == "" {
		return ErrNotFound
	}

	unlock, err := acquireFileLock(s.workspaceFilePath(wsID)+".lock", fileLockTimeout, fileLockStaleAge)
	if err != nil {
		return err
	}
	defer unlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.reloadWorkspaceLocked(wsID); err != nil {
		return err
	}

	current := s.byWS[wsID]
	idx := -1
	for i := range current {
		if current[i].ID == taskID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}

	next := make([]Task, 0, len(current)-1)
	next = append(next, current[:idx]...)
	next = append(next, current[idx+1:]...)

	if err := s.saveWorkspaceLocked(wsID, next); err != nil {
		return err
	}
	s.byWS[wsID] = next
	return nil
}

func (s *Store) saveWorkspaceLocked(workspaceID string, list []Task) error {
	if list == nil {
		list = []Task{}
	}
	raw, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal tasks: %w", err)
	}
	target := s.workspaceFilePath(workspaceID)
	if err := fsutil.WriteFileAtomicWithDir(target, raw, 0o700, 0o600); err != nil {
		return fmt.Errorf("write task file: %w", err)
	}

	s.stamps[workspaceID] = s.statWorkspaceFile(workspaceID)
	return nil
}

const maxFileLockTokenBytes = 1024

func newFileLockToken() (string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("generate lock token: %w", err)
	}
	return fmt.Sprintf("%d %d %s", os.Getpid(), time.Now().UTC().UnixNano(), hex.EncodeToString(nonce[:])), nil
}

func readFileLockState(lockPath string) (string, os.FileInfo, error) {
	f, err := os.Open(lockPath)
	if err != nil {
		return "", nil, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", nil, err
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxFileLockTokenBytes))
	if err != nil {
		return "", nil, err
	}
	return strings.TrimSpace(string(raw)), info, nil
}

func releaseFileLock(lockPath, token string) {
	if token == "" {
		return
	}
	currentToken, currentInfo, err := readFileLockState(lockPath)
	if err != nil || currentToken != token {
		return
	}
	pathInfo, err := os.Stat(lockPath)
	if err != nil || !os.SameFile(currentInfo, pathInfo) {
		return
	}
	_ = os.Remove(lockPath)
}

func removeStaleFileLock(lockPath, expectedToken string, staleAfter time.Duration) bool {
	currentToken, currentInfo, err := readFileLockState(lockPath)
	if err != nil {
		return false
	}
	if currentToken != expectedToken || time.Since(currentInfo.ModTime()) <= staleAfter {
		return false
	}
	pathInfo, err := os.Stat(lockPath)
	if err != nil || !os.SameFile(currentInfo, pathInfo) || time.Since(pathInfo.ModTime()) <= staleAfter {
		return false
	}
	return os.Remove(lockPath) == nil
}

// acquireFileLock creates an atomic cross-process advisory lockfile using O_CREATE|O_EXCL,
// retrying with short backoff up to timeout and recovering stale lockfiles older than staleAfter.
func acquireFileLock(lockPath string, timeout, staleAfter time.Duration) (func(), error) {
	if timeout <= 0 {
		timeout = fileLockTimeout
	}
	if staleAfter <= 0 {
		staleAfter = fileLockStaleAge
	}
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return nil, fmt.Errorf("ensure lock dir: %w", err)
	}
	token, err := newFileLockToken()
	if err != nil {
		return nil, err
	}

	deadline := time.Now().Add(timeout)
	backoff := 2 * time.Millisecond
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, writeErr := f.WriteString(token + "\n")
			closeErr := f.Close()
			if writeErr != nil || closeErr != nil {
				_ = os.Remove(lockPath)
				if writeErr != nil {
					return nil, fmt.Errorf("write lock %s: %w", filepath.Base(lockPath), writeErr)
				}
				return nil, fmt.Errorf("close lock %s: %w", filepath.Base(lockPath), closeErr)
			}
			var once sync.Once
			return func() {
				once.Do(func() {
					releaseFileLock(lockPath, token)
				})
			}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("acquire lock %s: %w", filepath.Base(lockPath), err)
		}

		// Recover stale locks left behind by crashed processes only when both token
		// and age still match immediately before removal.
		if observedToken, info, stateErr := readFileLockState(lockPath); stateErr == nil && time.Since(info.ModTime()) > staleAfter {
			if removeStaleFileLock(lockPath, observedToken, staleAfter) {
				continue
			}
		}

		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timeout acquiring lock %s after %s", filepath.Base(lockPath), timeout)
		}
		time.Sleep(backoff)
		if backoff < 20*time.Millisecond {
			backoff *= 2
		}
	}
}

func validateWorkspaceID(workspaceID string) (string, error) {
	if strings.ContainsRune(workspaceID, 0) {
		return "", fmt.Errorf("%w: invalid workspace id %q", ErrInvalidTask, workspaceID)
	}
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" || wsID == "." || wsID == ".." || strings.ContainsAny(wsID, `/\`) || filepath.Base(wsID) != wsID {
		return "", fmt.Errorf("%w: invalid workspace id %q", ErrInvalidTask, workspaceID)
	}
	return wsID, nil
}

func isValidStatus(st Status) bool {
	switch st {
	case StatusBacklog, StatusInProgress, StatusReview, StatusDone:
		return true
	default:
		return false
	}
}

func isValidPriority(pr Priority) bool {
	switch pr {
	case PriorityLow, PriorityMedium, PriorityHigh, PriorityCritical:
		return true
	default:
		return false
	}
}

func isValidTriageStatus(st string) bool {
	switch st {
	case "", TriageStatusPending, TriageStatusRunning, TriageStatusDone, TriageStatusFailed:
		return true
	default:
		return false
	}
}

// NormalizeCategory converts a task/ticket category into a clean lowercase slug,
// defaulting to "task" when empty or containing no valid slug characters.
func NormalizeCategory(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return CategoryTask
	}
	var b strings.Builder
	b.Grow(len(s))
	lastSep := false
	for _, r := range s {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			lastSep = false
		case r == '-' || r == '_' || r == ' ' || r == '/':
			if b.Len() > 0 && !lastSep {
				b.WriteByte('-')
				lastSep = true
			}
		}
		if b.Len() >= 32 {
			break
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" {
		return CategoryTask
	}
	return slug
}

func priorityWeight(pr Priority) int {
	switch pr {
	case PriorityCritical:
		return 4
	case PriorityHigh:
		return 3
	case PriorityMedium:
		return 2
	case PriorityLow:
		return 1
	default:
		return 0
	}
}

func cleanStringSlice(in []string, alwaysNonNil bool) []string {
	if len(in) == 0 {
		if alwaysNonNil {
			return []string{}
		}
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	if len(out) == 0 && !alwaysNonNil {
		return nil
	}
	return out
}

func cloneTask(t Task) Task {
	cp := t
	if len(t.Tags) > 0 {
		cp.Tags = append([]string(nil), t.Tags...)
	} else {
		cp.Tags = []string{}
	}
	if len(t.PRURLs) > 0 {
		cp.PRURLs = append([]string(nil), t.PRURLs...)
	} else {
		cp.PRURLs = nil
	}
	if len(t.DependsOn) > 0 {
		cp.DependsOn = append([]string(nil), t.DependsOn...)
	} else {
		cp.DependsOn = nil
	}
	if len(t.TriageAffectedFiles) > 0 {
		cp.TriageAffectedFiles = append([]string(nil), t.TriageAffectedFiles...)
	} else {
		cp.TriageAffectedFiles = nil
	}
	if t.TriageUpdatedAt != nil {
		ts := *t.TriageUpdatedAt
		cp.TriageUpdatedAt = &ts
	}
	return cp
}

func newTaskID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "task-" + hex.EncodeToString(b[:])
}
