package tasks

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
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

var (
	// ErrNotFound is returned when a requested task does not exist in the workspace.
	ErrNotFound = errors.New("task not found")
	// ErrInvalidTask is returned when a task payload fails validation.
	ErrInvalidTask = errors.New("invalid task")
)

// Task models a persistent Kanban board item scoped to a single workspace.
type Task struct {
	ID            string    `json:"id"`
	WorkspaceID   string    `json:"workspaceId"`
	Title         string    `json:"title"`
	Description   string    `json:"description"`
	Status        Status    `json:"status"`
	Priority      Priority  `json:"priority"`
	TargetLayer   string    `json:"targetLayer,omitempty"`
	Tags          []string  `json:"tags"`
	GitHubIssue   int       `json:"githubIssue,omitempty"`
	PipelineRunID string    `json:"pipelineRunId,omitempty"`
	PRURLs        []string  `json:"prUrls,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// TaskPatch defines partial updates applied to an existing Task.
// Nil pointer fields are left untouched.
type TaskPatch struct {
	Title         *string   `json:"title,omitempty"`
	Description   *string   `json:"description,omitempty"`
	Status        *Status   `json:"status,omitempty"`
	Priority      *Priority `json:"priority,omitempty"`
	TargetLayer   *string   `json:"targetLayer,omitempty"`
	Tags          *[]string `json:"tags,omitempty"`
	GitHubIssue   *int      `json:"githubIssue,omitempty"`
	PipelineRunID *string   `json:"pipelineRunId,omitempty"`
	PRURLs        *[]string `json:"prUrls,omitempty"`
}

// Store persists workspace Kanban tasks permanently under <dataDir>/tasks/<workspaceId>.json.
type Store struct {
	mu   sync.RWMutex
	dir  string
	byWS map[string][]Task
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
		dir:  dir,
		byWS: make(map[string][]Task),
	}
	if err := s.loadAll(); err != nil {
		return nil, err
	}
	return s, nil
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
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		wsID := strings.TrimSuffix(name, ".json")
		if wsID == "" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(s.dir, name))
		if err != nil {
			return fmt.Errorf("read task file %s: %w", name, err)
		}
		var loaded []Task
		if err := json.Unmarshal(raw, &loaded); err != nil {
			return fmt.Errorf("parse task file %s: %w", name, err)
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
			if loaded[i].Tags == nil {
				loaded[i].Tags = []string{}
			}
		}
		s.byWS[wsID] = loaded
	}
	return nil
}

// List returns all tasks for a workspace sorted by priority weight descending,
// then updatedAt descending.
func (s *Store) List(workspaceID string) []Task {
	wsID := strings.TrimSpace(workspaceID)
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

	now := time.Now().UTC()
	created := Task{
		ID:            newTaskID(),
		WorkspaceID:   wsID,
		Title:         title,
		Description:   strings.TrimSpace(t.Description),
		Status:        status,
		Priority:      priority,
		TargetLayer:   strings.TrimSpace(t.TargetLayer),
		Tags:          cleanStringSlice(t.Tags, true),
		GitHubIssue:   t.GitHubIssue,
		PipelineRunID: strings.TrimSpace(t.PipelineRunID),
		PRURLs:        cleanStringSlice(t.PRURLs, false),
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	s.mu.Lock()
	defer s.mu.Unlock()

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

	s.mu.Lock()
	defer s.mu.Unlock()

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
	if patch.PRURLs != nil {
		updated.PRURLs = cleanStringSlice(*patch.PRURLs, false)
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

	s.mu.Lock()
	defer s.mu.Unlock()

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
	target := filepath.Join(s.dir, workspaceID+".json")

	tmpFile, err := os.CreateTemp(s.dir, workspaceID+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp task file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod temp task file: %w", err)
	}
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp task file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp task file: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return fmt.Errorf("rename task file: %w", err)
	}
	cleanup = false
	return nil
}

func validateWorkspaceID(workspaceID string) (string, error) {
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
	if t.Tags != nil {
		cp.Tags = append([]string(nil), t.Tags...)
	} else {
		cp.Tags = []string{}
	}
	if len(t.PRURLs) > 0 {
		cp.PRURLs = append([]string(nil), t.PRURLs...)
	} else {
		cp.PRURLs = nil
	}
	return cp
}

func newTaskID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "task-" + hex.EncodeToString(b[:])
}
