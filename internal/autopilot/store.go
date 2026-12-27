package autopilot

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

	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

var (
	// ErrNotFound is returned when a requested goal does not exist.
	ErrNotFound = errors.New("goal not found")
	// ErrInvalidGoal is returned when a goal or workspace ID fails validation.
	ErrInvalidGoal = errors.New("invalid goal")
)

type workspaceRecord struct {
	Config WorkspaceConfig `json:"config"`
	Goals  []Goal          `json:"goals"`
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

// Store persists per-workspace Autopilot configuration and Goals atomically under
// <dataDir>/autopilot/<wsID>.json.
type Store struct {
	mu     sync.RWMutex
	dir    string
	byWS   map[string]*workspaceRecord
	stamps map[string]fileStamp
}

// NewStore opens or initializes the Autopilot store under <dataDir>/autopilot.
func NewStore(dataDir string) (*Store, error) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return nil, fmt.Errorf("%w: dataDir is required", ErrInvalidGoal)
	}
	dir := filepath.Join(dataDir, "autopilot")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create autopilot directory: %w", err)
	}
	s := &Store{
		dir:    dir,
		byWS:   make(map[string]*workspaceRecord),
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
		return fmt.Errorf("read autopilot directory: %w", err)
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
		if err := s.reloadWorkspaceLocked(wsID); err != nil {
			return err
		}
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

func (s *Store) reloadWorkspaceLocked(wsID string) error {
	target := s.workspaceFilePath(wsID)
	info, err := os.Stat(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.byWS[wsID] = &workspaceRecord{
				Config: DefaultWorkspaceConfig(),
				Goals:  []Goal{},
			}
			s.stamps[wsID] = fileStamp{exists: false}
			return nil
		}
		return fmt.Errorf("stat autopilot file %s: %w", filepath.Base(target), err)
	}

	raw, err := os.ReadFile(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.byWS[wsID] = &workspaceRecord{
				Config: DefaultWorkspaceConfig(),
				Goals:  []Goal{},
			}
			s.stamps[wsID] = fileStamp{exists: false}
			return nil
		}
		return fmt.Errorf("read autopilot file %s: %w", filepath.Base(target), err)
	}

	rec := workspaceRecord{
		Config: DefaultWorkspaceConfig(),
		Goals:  []Goal{},
	}
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &rec); err != nil {
			return fmt.Errorf("parse autopilot file %s: %w", filepath.Base(target), err)
		}
	}
	rec.Config = normalizeConfig(rec.Config)
	if rec.Goals == nil {
		rec.Goals = []Goal{}
	}
	for i := range rec.Goals {
		rec.Goals[i].WorkspaceID = wsID
		if rec.Goals[i].Status == "" {
			rec.Goals[i].Status = GoalDraft
		}
		if rec.Goals[i].Priority == "" {
			rec.Goals[i].Priority = tasks.PriorityMedium
		}
	}

	s.byWS[wsID] = &rec
	s.stamps[wsID] = fileStamp{
		exists:  true,
		modTime: info.ModTime(),
		size:    info.Size(),
	}
	return nil
}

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

func (s *Store) ensureRecordLocked(wsID string) *workspaceRecord {
	rec, ok := s.byWS[wsID]
	if !ok || rec == nil {
		rec = &workspaceRecord{
			Config: DefaultWorkspaceConfig(),
			Goals:  []Goal{},
		}
		s.byWS[wsID] = rec
	}
	return rec
}

func (s *Store) saveWorkspaceLocked(wsID string, rec *workspaceRecord) error {
	if rec == nil {
		rec = &workspaceRecord{
			Config: DefaultWorkspaceConfig(),
			Goals:  []Goal{},
		}
	}
	if rec.Goals == nil {
		rec.Goals = []Goal{}
	}
	raw, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal autopilot record: %w", err)
	}
	target := s.workspaceFilePath(wsID)

	tmpFile, err := os.CreateTemp(s.dir, wsID+".*.tmp")
	if err != nil {
		return fmt.Errorf("create temp autopilot file: %w", err)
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
		return fmt.Errorf("chmod temp autopilot file: %w", err)
	}
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp autopilot file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp autopilot file: %w", err)
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return fmt.Errorf("rename autopilot file: %w", err)
	}
	cleanup = false

	s.stamps[wsID] = s.statWorkspaceFile(wsID)
	return nil
}

// GetConfig returns the persisted WorkspaceConfig for wsID (or defaults if none saved yet).
func (s *Store) GetConfig(wsID string) WorkspaceConfig {
	wsID = strings.TrimSpace(wsID)
	s.refreshWorkspaceIfChanged(wsID)

	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.byWS[wsID]
	if !ok || rec == nil {
		return DefaultWorkspaceConfig()
	}
	return cloneConfig(rec.Config)
}

// SetConfig normalizes and persists the WorkspaceConfig for wsID.
func (s *Store) SetConfig(wsID string, cfg WorkspaceConfig) (WorkspaceConfig, error) {
	cleanWS, err := validateWorkspaceID(wsID)
	if err != nil {
		return WorkspaceConfig{}, err
	}
	norm := normalizeConfig(cfg)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reloadWorkspaceLocked(cleanWS); err != nil {
		return WorkspaceConfig{}, err
	}
	rec := s.ensureRecordLocked(cleanWS)
	rec.Config = norm
	if err := s.saveWorkspaceLocked(cleanWS, rec); err != nil {
		return WorkspaceConfig{}, err
	}
	return cloneConfig(rec.Config), nil
}

// ListGoals returns all goals for wsID sorted by priority descending, then CreatedAt descending.
func (s *Store) ListGoals(wsID string) []Goal {
	wsID = strings.TrimSpace(wsID)
	s.refreshWorkspaceIfChanged(wsID)

	s.mu.RLock()
	rec, ok := s.byWS[wsID]
	var out []Goal
	if ok && rec != nil {
		out = make([]Goal, len(rec.Goals))
		for i, g := range rec.Goals {
			out[i] = cloneGoal(g)
		}
	} else {
		out = []Goal{}
	}
	s.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		wi, wj := priorityWeight(out[i].Priority), priorityWeight(out[j].Priority)
		if wi != wj {
			return wi > wj
		}
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// GetGoal retrieves a single goal by workspace and goal ID.
func (s *Store) GetGoal(wsID, goalID string) (Goal, bool) {
	wsID = strings.TrimSpace(wsID)
	goalID = strings.TrimSpace(goalID)
	s.refreshWorkspaceIfChanged(wsID)

	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.byWS[wsID]
	if !ok || rec == nil {
		return Goal{}, false
	}
	for _, g := range rec.Goals {
		if g.ID == goalID {
			return cloneGoal(g), true
		}
	}
	return Goal{}, false
}

// CreateGoal validates and persists a new Goal for wsID.
func (s *Store) CreateGoal(wsID string, goal Goal) (Goal, error) {
	cleanWS, err := validateWorkspaceID(wsID)
	if err != nil {
		return Goal{}, err
	}
	title := strings.TrimSpace(goal.Title)
	if title == "" {
		return Goal{}, fmt.Errorf("%w: title is required", ErrInvalidGoal)
	}
	status := GoalStatus(strings.ToLower(strings.TrimSpace(string(goal.Status))))
	if status == "" {
		status = GoalDraft
	}
	if !isValidGoalStatus(status) {
		return Goal{}, fmt.Errorf("%w: unsupported status %q", ErrInvalidGoal, goal.Status)
	}
	priority := tasks.Priority(strings.ToLower(strings.TrimSpace(string(goal.Priority))))
	if priority == "" {
		priority = tasks.PriorityMedium
	}
	if !isValidPriority(priority) {
		return Goal{}, fmt.Errorf("%w: unsupported priority %q", ErrInvalidGoal, goal.Priority)
	}

	now := time.Now().UTC()
	maxConc := goal.MaxConcurrentRuns
	if maxConc < 0 {
		maxConc = 0
	}
	if maxConc > 10 {
		maxConc = 10
	}
	maxRetries := goal.MaxRetriesPerTask
	if maxRetries < 0 {
		maxRetries = 0
	}
	maxFix := goal.MaxVerifierFixLoops
	if maxFix < 0 {
		maxFix = 0
	}

	created := Goal{
		ID:                    newGoalID(),
		WorkspaceID:           cleanWS,
		Title:                 title,
		Description:           strings.TrimSpace(goal.Description),
		Status:                status,
		Priority:              priority,
		TargetLayers:          cleanStringSlice(goal.TargetLayers),
		AutoCreatePRs:         goal.AutoCreatePRs,
		AutoPRDraft:           goal.AutoPRDraft,
		AutoMergeToDevelop:    goal.AutoMergeToDevelop,
		AutoMergeTargetBranch: strings.TrimSpace(goal.AutoMergeTargetBranch),
		ProtectedBranches:     cleanStringSlice(goal.ProtectedBranches),
		UseWorktrees:          goal.UseWorktrees,
		EnableVerifier:        goal.EnableVerifier,
		MaxVerifierFixLoops:   maxFix,
		AutoPlan:              goal.AutoPlan,
		MaxRetriesPerTask:     maxRetries,
		MaxConcurrentRuns:     maxConc,
		StopOnFailure:         goal.StopOnFailure,
		TargetReleaseTag:      strings.TrimSpace(goal.TargetReleaseTag),
		CreatedAt:             now,
		UpdatedAt:             now,
		StartedAt:             cloneTimePtr(goal.StartedAt),
		CompletedAt:           cloneTimePtr(goal.CompletedAt),
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reloadWorkspaceLocked(cleanWS); err != nil {
		return Goal{}, err
	}
	rec := s.ensureRecordLocked(cleanWS)
	rec.Goals = append(rec.Goals, created)
	if err := s.saveWorkspaceLocked(cleanWS, rec); err != nil {
		return Goal{}, err
	}
	return cloneGoal(created), nil
}

// UpdateGoal applies a partial GoalPatch to an existing goal and persists atomically.
func (s *Store) UpdateGoal(wsID, goalID string, patch GoalPatch) (Goal, error) {
	cleanWS, err := validateWorkspaceID(wsID)
	if err != nil {
		return Goal{}, err
	}
	goalID = strings.TrimSpace(goalID)
	if goalID == "" {
		return Goal{}, ErrNotFound
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reloadWorkspaceLocked(cleanWS); err != nil {
		return Goal{}, err
	}
	rec := s.ensureRecordLocked(cleanWS)
	idx := -1
	for i := range rec.Goals {
		if rec.Goals[i].ID == goalID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Goal{}, ErrNotFound
	}

	g := cloneGoal(rec.Goals[idx])
	if patch.Title != nil {
		title := strings.TrimSpace(*patch.Title)
		if title == "" {
			return Goal{}, fmt.Errorf("%w: title cannot be empty", ErrInvalidGoal)
		}
		g.Title = title
	}
	if patch.Description != nil {
		g.Description = strings.TrimSpace(*patch.Description)
	}
	if patch.Status != nil {
		st := GoalStatus(strings.ToLower(strings.TrimSpace(string(*patch.Status))))
		if !isValidGoalStatus(st) {
			return Goal{}, fmt.Errorf("%w: unsupported status %q", ErrInvalidGoal, *patch.Status)
		}
		g.Status = st
	}
	if patch.Priority != nil {
		pr := tasks.Priority(strings.ToLower(strings.TrimSpace(string(*patch.Priority))))
		if !isValidPriority(pr) {
			return Goal{}, fmt.Errorf("%w: unsupported priority %q", ErrInvalidGoal, *patch.Priority)
		}
		g.Priority = pr
	}
	if patch.TargetLayers != nil {
		g.TargetLayers = cleanStringSlice(*patch.TargetLayers)
	}
	if patch.AutoCreatePRs != nil {
		g.AutoCreatePRs = *patch.AutoCreatePRs
	}
	if patch.AutoPRDraft != nil {
		g.AutoPRDraft = *patch.AutoPRDraft
	}
	if patch.AutoMergeToDevelop != nil {
		g.AutoMergeToDevelop = *patch.AutoMergeToDevelop
	}
	if patch.AutoMergeTargetBranch != nil {
		g.AutoMergeTargetBranch = strings.TrimSpace(*patch.AutoMergeTargetBranch)
	}
	if patch.ProtectedBranches != nil {
		g.ProtectedBranches = cleanStringSlice(*patch.ProtectedBranches)
	}
	if patch.UseWorktrees != nil {
		g.UseWorktrees = *patch.UseWorktrees
	}
	if patch.EnableVerifier != nil {
		g.EnableVerifier = *patch.EnableVerifier
	}
	if patch.MaxVerifierFixLoops != nil {
		v := *patch.MaxVerifierFixLoops
		if v < 0 {
			v = 0
		}
		g.MaxVerifierFixLoops = v
	}
	if patch.AutoPlan != nil {
		g.AutoPlan = *patch.AutoPlan
	}
	if patch.MaxRetriesPerTask != nil {
		v := *patch.MaxRetriesPerTask
		if v < 0 {
			v = 0
		}
		g.MaxRetriesPerTask = v
	}
	if patch.MaxConcurrentRuns != nil {
		v := *patch.MaxConcurrentRuns
		if v < 0 {
			v = 0
		}
		if v > 10 {
			v = 10
		}
		g.MaxConcurrentRuns = v
	}
	if patch.StopOnFailure != nil {
		g.StopOnFailure = *patch.StopOnFailure
	}
	if patch.TargetReleaseTag != nil {
		g.TargetReleaseTag = strings.TrimSpace(*patch.TargetReleaseTag)
	}
	if patch.StartedAt != nil {
		g.StartedAt = cloneTimePtr(patch.StartedAt)
	}
	if patch.CompletedAt != nil {
		g.CompletedAt = cloneTimePtr(patch.CompletedAt)
	}
	g.UpdatedAt = time.Now().UTC()

	rec.Goals[idx] = g
	if err := s.saveWorkspaceLocked(cleanWS, rec); err != nil {
		return Goal{}, err
	}
	return cloneGoal(g), nil
}

// DeleteGoal removes a goal from wsID and persists atomically.
func (s *Store) DeleteGoal(wsID, goalID string) error {
	cleanWS, err := validateWorkspaceID(wsID)
	if err != nil {
		return err
	}
	goalID = strings.TrimSpace(goalID)
	if goalID == "" {
		return ErrNotFound
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reloadWorkspaceLocked(cleanWS); err != nil {
		return err
	}
	rec := s.ensureRecordLocked(cleanWS)
	idx := -1
	for i := range rec.Goals {
		if rec.Goals[i].ID == goalID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return ErrNotFound
	}
	rec.Goals = append(rec.Goals[:idx], rec.Goals[idx+1:]...)
	return s.saveWorkspaceLocked(cleanWS, rec)
}

func normalizeConfig(cfg WorkspaceConfig) WorkspaceConfig {
	if cfg.MaxConcurrentPipelines < 1 {
		cfg.MaxConcurrentPipelines = 1
	}
	if cfg.MaxConcurrentPipelines > 10 {
		cfg.MaxConcurrentPipelines = 10
	}
	if cfg.MaxVerifierFixLoops < 0 {
		cfg.MaxVerifierFixLoops = 0
	}
	cfg.AutoMergeTargetBranch = strings.TrimSpace(cfg.AutoMergeTargetBranch)
	cfg.ProtectedBranches = cleanStringSlice(cfg.ProtectedBranches)
	cfg.DefaultStartLayer = strings.TrimSpace(cfg.DefaultStartLayer)
	cfg.LastAction = strings.TrimSpace(cfg.LastAction)
	cfg.LastError = strings.TrimSpace(cfg.LastError)
	cfg.LastTickAt = cloneTimePtr(cfg.LastTickAt)
	return cfg
}

func cloneConfig(cfg WorkspaceConfig) WorkspaceConfig {
	cp := cfg
	if len(cfg.ProtectedBranches) > 0 {
		cp.ProtectedBranches = append([]string(nil), cfg.ProtectedBranches...)
	} else {
		cp.ProtectedBranches = nil
	}
	cp.LastTickAt = cloneTimePtr(cfg.LastTickAt)
	return cp
}

func cloneGoal(g Goal) Goal {
	cp := g
	if len(g.TargetLayers) > 0 {
		cp.TargetLayers = append([]string(nil), g.TargetLayers...)
	} else {
		cp.TargetLayers = nil
	}
	if len(g.ProtectedBranches) > 0 {
		cp.ProtectedBranches = append([]string(nil), g.ProtectedBranches...)
	} else {
		cp.ProtectedBranches = nil
	}
	cp.StartedAt = cloneTimePtr(g.StartedAt)
	cp.CompletedAt = cloneTimePtr(g.CompletedAt)
	return cp
}

func cloneTimePtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	cp := *t
	return &cp
}

func validateWorkspaceID(wsID string) (string, error) {
	wsID = strings.TrimSpace(wsID)
	if wsID == "" || wsID == "." || wsID == ".." || strings.ContainsAny(wsID, `/\`) || filepath.Base(wsID) != wsID {
		return "", fmt.Errorf("%w: invalid workspace id %q", ErrInvalidGoal, wsID)
	}
	return wsID, nil
}

func isValidGoalStatus(st GoalStatus) bool {
	switch st {
	case GoalDraft, GoalPlanning, GoalActive, GoalPaused, GoalCompleted, GoalFailed:
		return true
	default:
		return false
	}
}

func isValidPriority(pr tasks.Priority) bool {
	switch pr {
	case tasks.PriorityLow, tasks.PriorityMedium, tasks.PriorityHigh, tasks.PriorityCritical:
		return true
	default:
		return false
	}
}

func priorityWeight(pr tasks.Priority) int {
	switch pr {
	case tasks.PriorityCritical:
		return 4
	case tasks.PriorityHigh:
		return 3
	case tasks.PriorityMedium:
		return 2
	case tasks.PriorityLow:
		return 1
	default:
		return 0
	}
}

func cleanStringSlice(in []string) []string {
	if len(in) == 0 {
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
	if len(out) == 0 {
		return nil
	}
	return out
}

func newGoalID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "goal-" + hex.EncodeToString(b[:])
}
