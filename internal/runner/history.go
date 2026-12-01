package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	maxJobHistoryPerWorkspace = 60
	defaultJobHistoryLimit    = 30
	maxStoredPromptRunes      = 1200
	promptTruncatedSuffix     = "\n… [gekürzt]"
)

var runnerHistoryStores sync.Map // map[*Runner]*jobHistoryStore

type jobHistoryStore struct {
	mu     sync.Mutex
	dir    string
	byWS   map[string][]Job
	loaded map[string]bool
}

func newJobHistoryStore(dir string) *jobHistoryStore {
	return &jobHistoryStore{
		dir:    dir,
		byWS:   make(map[string][]Job),
		loaded: make(map[string]bool),
	}
}

func (r *Runner) historyStore() *jobHistoryStore {
	if r == nil {
		return nil
	}
	if v, ok := runnerHistoryStores.Load(r); ok {
		return v.(*jobHistoryStore)
	}
	var dir string
	if r.store != nil {
		if dd := strings.TrimSpace(r.store.DataDir()); dd != "" {
			dir = filepath.Join(dd, "jobs")
		}
	}
	candidate := newJobHistoryStore(dir)
	actual, _ := runnerHistoryStores.LoadOrStore(r, candidate)
	return actual.(*jobHistoryStore)
}

// RecordJobHistory persists a finished (completed/failed/canceled) job to the workspace's
// newest-first job history under <dataDir>/jobs/<workspaceID>.json, truncating oversized
// prompts (> 1200 characters) and capping retained entries at 60 per workspace.
func (r *Runner) RecordJobHistory(job Job) {
	store := r.historyStore()
	if store == nil {
		return
	}
	wsID, ok := validateHistoryWorkspaceID(job.WorkspaceID)
	if !ok {
		return
	}
	job.WorkspaceID = wsID
	job = compactJobForHistory(job)
	store.record(wsID, job)
}

// JobHistory returns up to limit (default 30) newest-first persisted jobs for workspaceID.
// Always returns a non-nil slice.
func (r *Runner) JobHistory(workspaceID string, limit int) []Job {
	store := r.historyStore()
	if store == nil {
		return []Job{}
	}
	wsID, ok := validateHistoryWorkspaceID(workspaceID)
	if !ok {
		return []Job{}
	}
	if limit <= 0 {
		limit = defaultJobHistoryLimit
	}
	return store.list(wsID, limit)
}

func (s *jobHistoryStore) record(wsID string, job Job) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.ensureLoadedLocked(wsID)

	existing := s.byWS[wsID]
	next := make([]Job, 0, len(existing)+1)
	next = append(next, job)
	for _, item := range existing {
		if job.ID != "" && item.ID == job.ID {
			continue
		}
		next = append(next, item)
	}
	if len(next) > maxJobHistoryPerWorkspace {
		next = next[:maxJobHistoryPerWorkspace]
	}

	s.byWS[wsID] = next
	_ = s.saveWorkspaceLocked(wsID, next)
}

func (s *jobHistoryStore) list(wsID string, limit int) []Job {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.ensureLoadedLocked(wsID)

	items := s.byWS[wsID]
	if len(items) == 0 {
		return []Job{}
	}
	n := len(items)
	if limit > 0 && n > limit {
		n = limit
	}
	out := make([]Job, n)
	copy(out, items[:n])
	return out
}

func (s *jobHistoryStore) ensureLoadedLocked(wsID string) {
	if s.loaded[wsID] {
		return
	}
	s.loaded[wsID] = true
	if s.dir == "" {
		return
	}
	raw, err := os.ReadFile(filepath.Join(s.dir, wsID+".json"))
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return
		}
		return
	}
	var jobs []Job
	if err := json.Unmarshal(raw, &jobs); err != nil {
		return
	}
	if jobs == nil {
		jobs = []Job{}
	}
	if len(jobs) > maxJobHistoryPerWorkspace {
		jobs = jobs[:maxJobHistoryPerWorkspace]
	}
	s.byWS[wsID] = jobs
}

func (s *jobHistoryStore) saveWorkspaceLocked(wsID string, jobs []Job) error {
	if s.dir == "" {
		return nil
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("create jobs history directory: %w", err)
	}
	if jobs == nil {
		jobs = []Job{}
	}
	raw, err := json.MarshalIndent(jobs, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal job history: %w", err)
	}

	target := filepath.Join(s.dir, wsID+".json")
	tmpFile, err := os.CreateTemp(s.dir, wsID+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp job history file: %w", err)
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
		return fmt.Errorf("chmod temp job history file: %w", err)
	}
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp job history file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp job history file: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return fmt.Errorf("rename job history file: %w", err)
	}
	cleanup = false
	return nil
}

func compactJobForHistory(job Job) Job {
	runes := []rune(job.Prompt)
	if len(runes) > maxStoredPromptRunes {
		suffixRunes := []rune(promptTruncatedSuffix)
		keep := maxStoredPromptRunes - len(suffixRunes)
		if keep < 0 {
			keep = 0
		}
		job.Prompt = strings.TrimRight(string(runes[:keep]), " \t\r\n") + promptTruncatedSuffix
	}
	return job
}

func validateHistoryWorkspaceID(workspaceID string) (string, bool) {
	wsID := strings.TrimSpace(workspaceID)
	if wsID == "" || wsID == "." || wsID == ".." || strings.ContainsAny(wsID, `/\`) || filepath.Base(wsID) != wsID {
		return "", false
	}
	return wsID, true
}
