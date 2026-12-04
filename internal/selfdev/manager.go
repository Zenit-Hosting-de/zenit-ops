package selfdev

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

const (
	maxPersistedRuns = 20
	defaultLocalWSID = "local"
)

// ManagerOptions configures a selfdev.Manager instance.
type ManagerOptions struct {
	DataDir            string
	Version            string
	Port               int
	Bus                *bus.Bus
	Registry           *providers.Registry
	DevStack           *devstack.Manager
	Browser            *browser.Manager
	Tracker            *telemetry.Tracker
	Guardian           *telemetry.Guardian
	DisableSelfRestart bool
	InProcessRestarter func(ctx context.Context, targetBinary string, port int) error
}

type activeRunEntry struct {
	run      *Run
	cancel   context.CancelFunc
	canceled bool
}

// Manager orchestrates Zenit Ops self-verification, autonomous AI self-improvement loops,
// safe atomic binary promotion, rollback, live EventBus streaming, and atomic run history persistence.
type Manager struct {
	mu                 sync.RWMutex
	dataDir            string
	version            string
	port               int
	bus                *bus.Bus
	registry           *providers.Registry
	devStack           *devstack.Manager
	browser            *browser.Manager
	tracker            *telemetry.Tracker
	guardian           *telemetry.Guardian
	disableSelfRestart bool
	inProcessRestarter func(ctx context.Context, targetBinary string, port int) error

	activeRuns map[string]*activeRunEntry
	runs       map[string][]Run
	loaded     map[string]bool
	wg         sync.WaitGroup

	// Internal hooks for deterministic testing.
	cmdRunner          cmdRunnerFunc
	healthProber       func(ctx context.Context, rawURL string) bool
	browserAuditor     func(ctx context.Context, targetURL string) (browser.PageAuditReport, error)
	daemonCtrl         daemonController
	ephemeralVerifier  func(ctx context.Context, binPath string) error
	healthTimeout      time.Duration
	healthPollInterval time.Duration
}

// NewManager creates a new self-development Manager.
func NewManager(opts ManagerOptions) *Manager {
	port := opts.Port
	if port <= 0 {
		port = defaultProdPort
	}
	ver := strings.TrimSpace(opts.Version)
	if ver == "" {
		ver = "dev"
	}
	return &Manager{
		dataDir:            strings.TrimSpace(opts.DataDir),
		version:            ver,
		port:               port,
		bus:                opts.Bus,
		registry:           opts.Registry,
		devStack:           opts.DevStack,
		browser:            opts.Browser,
		tracker:            opts.Tracker,
		guardian:           opts.Guardian,
		disableSelfRestart: opts.DisableSelfRestart,
		inProcessRestarter: opts.InProcessRestarter,
		activeRuns:         make(map[string]*activeRunEntry),
		runs:               make(map[string][]Run),
		loaded:             make(map[string]bool),
	}
}

// Detect inspects live environment status for ws and attaches active/recent self-dev runs.
func (m *Manager) Detect(ctx context.Context, ws config.Workspace) Status {
	wsCopy := ws
	st := Detect(ctx, DetectOptions{
		Workspace: &wsCopy,
		RepoPath:  ws.Path,
		Version:   m.version,
		ProdPort:  m.port,
		DataDir:   m.dataDir,
		DevStack:  m.devStack,
	})
	m.attachRunHistory(normalizeWorkspaceID(ws.ID), &st)
	return st
}

// DetectPath inspects live environment status for a local filesystem checkout path.
func (m *Manager) DetectPath(ctx context.Context, repoPath string) Status {
	st := Detect(ctx, DetectOptions{
		RepoPath: repoPath,
		Version:  m.version,
		ProdPort: m.port,
		DataDir:  m.dataDir,
		DevStack: m.devStack,
	})
	m.attachRunHistory(defaultLocalWSID, &st)
	return st
}

func (m *Manager) attachRunHistory(wsID string, st *Status) {
	m.mu.Lock()
	m.ensureLoadedLocked(wsID)
	if entry := m.activeRuns[wsID]; entry != nil && entry.run != nil {
		cp := cloneRun(*entry.run)
		st.ActiveRun = &cp
	}
	stored := m.runs[wsID]
	recent := make([]Run, 0, len(stored))
	for _, r := range stored {
		recent = append(recent, cloneRun(r))
	}
	if len(recent) > 0 {
		cp := cloneRun(recent[0])
		st.LastRun = &cp
	}
	st.RecentRuns = recent
	m.mu.Unlock()
}

// StartVerify launches the verification pipeline asynchronously for ws.
// Returns ErrRunAlreadyActive if another run is currently executing for ws.
func (m *Manager) StartVerify(ws config.Workspace, opts VerifyOptions) (Run, error) {
	if !IsZenitOpsRepo(ws.Path) {
		return Run{}, ErrNotZenitOpsRepo
	}
	wsID := normalizeWorkspaceID(ws.ID)
	runCtx, cancel := context.WithCancel(context.Background())
	run, snap, err := m.beginRun(wsID, ws.Path, KindVerify, cancel, nil)
	if err != nil {
		cancel()
		return Run{}, err
	}

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		m.finishVerifyRun(runCtx, run, ws.Path, opts)
	}()
	return snap, nil
}

// RunVerifySync executes the verification pipeline synchronously (for CLI & MCP).
func (m *Manager) RunVerifySync(ctx context.Context, ws config.Workspace, opts VerifyOptions) (Run, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !IsZenitOpsRepo(ws.Path) {
		return Run{}, ErrNotZenitOpsRepo
	}
	wsID := normalizeWorkspaceID(ws.ID)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	run, _, err := m.beginRun(wsID, ws.Path, KindVerify, cancel, nil)
	if err != nil {
		return Run{}, err
	}
	return m.finishVerifyRun(runCtx, run, ws.Path, opts), nil
}

func (m *Manager) finishVerifyRun(ctx context.Context, run *Run, repoPath string, opts VerifyOptions) Run {
	passed, msg := m.runVerifyPipeline(ctx, run, repoPath, opts, 0)
	switch {
	case ctx.Err() != nil:
		return m.finalizeRun(run, StatusCanceled, "Verifikation abgebrochen", ctx.Err().Error())
	case passed:
		return m.finalizeRun(run, StatusPassed, msg, "")
	default:
		return m.finalizeRun(run, StatusFailed, "Verifikation fehlgeschlagen: "+firstLine(msg), msg)
	}
}

// StartPromote launches safe atomic binary promotion asynchronously for ws.
func (m *Manager) StartPromote(ws config.Workspace, opts PromoteOptions) (Run, error) {
	if err := m.validatePromotePreflight(ws.Path, opts); err != nil {
		return Run{}, err
	}
	wsID := normalizeWorkspaceID(ws.ID)
	runCtx, cancel := context.WithCancel(context.Background())
	run, snap, err := m.beginRun(wsID, ws.Path, KindPromote, cancel, nil)
	if err != nil {
		cancel()
		return Run{}, err
	}

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		m.finishPromoteRun(runCtx, run, ws.Path, opts)
	}()
	return snap, nil
}

// RunPromoteSync executes safe atomic binary promotion synchronously (for CLI & MCP).
func (m *Manager) RunPromoteSync(ctx context.Context, ws config.Workspace, opts PromoteOptions) (Run, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := m.validatePromotePreflight(ws.Path, opts); err != nil {
		return Run{}, err
	}
	wsID := normalizeWorkspaceID(ws.ID)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	run, _, err := m.beginRun(wsID, ws.Path, KindPromote, cancel, nil)
	if err != nil {
		return Run{}, err
	}
	return m.finishPromoteRun(runCtx, run, ws.Path, opts), nil
}

func (m *Manager) validatePromotePreflight(repoPath string, opts PromoteOptions) error {
	if !IsZenitOpsRepo(repoPath) {
		return ErrNotZenitOpsRepo
	}
	if _, _, err := m.resolvePromoteTarget(opts.TargetBinary); err != nil {
		return err
	}
	if _, err := m.resolvePort(opts.Port); err != nil {
		return err
	}
	return nil
}

func (m *Manager) finishPromoteRun(ctx context.Context, run *Run, repoPath string, opts PromoteOptions) Run {
	passed, msg := m.runPromotePipeline(ctx, run, repoPath, opts)
	switch {
	case ctx.Err() != nil:
		return m.finalizeRun(run, StatusCanceled, "Self-Promote abgebrochen", ctx.Err().Error())
	case passed:
		return m.finalizeRun(run, StatusPassed, msg, "")
	default:
		return m.finalizeRun(run, StatusFailed, "Self-Promote fehlgeschlagen: "+firstLine(msg), msg)
	}
}

// Rollback atomically restores <target>.prev over <target>, optionally restarts the daemon
// and verifies /api/health, and persists a KindRollback run.
func (m *Manager) Rollback(ctx context.Context, ws config.Workspace, opts RollbackOptions) (Run, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	_, backup, err := m.resolvePromoteTarget(opts.TargetBinary)
	if err != nil {
		return Run{}, err
	}
	if _, err := m.resolvePort(opts.Port); err != nil {
		return Run{}, err
	}
	if !fileExists(backup) {
		return Run{}, ErrBackupNotFound
	}

	wsID := normalizeWorkspaceID(ws.ID)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	run, _, err := m.beginRun(wsID, ws.Path, KindRollback, cancel, nil)
	if err != nil {
		return Run{}, err
	}

	passed, msg := m.runRollbackPipeline(runCtx, run, opts)
	switch {
	case runCtx.Err() != nil:
		return m.finalizeRun(run, StatusCanceled, "Rollback abgebrochen", runCtx.Err().Error()), nil
	case passed:
		return m.finalizeRun(run, StatusPassed, msg, ""), nil
	default:
		return m.finalizeRun(run, StatusFailed, "Rollback fehlgeschlagen: "+firstLine(msg), msg), nil
	}
}

// StartAutoLoop starts an autonomous implement -> verify -> fix (and optional promote) loop asynchronously.
func (m *Manager) StartAutoLoop(ws config.Workspace, opts AutoLoopOptions) (Run, error) {
	providerID, prov, maxIter, err := m.prepareAutoLoop(ws, opts)
	if err != nil {
		return Run{}, err
	}
	wsID := normalizeWorkspaceID(ws.ID)
	runCtx, cancel := context.WithCancel(context.Background())

	run, snap, err := m.beginRun(wsID, ws.Path, KindAutoLoop, cancel, func(r *Run) {
		r.Task = strings.TrimSpace(opts.Task)
		r.Provider = providerID
		r.Model = strings.TrimSpace(opts.Model)
		r.Effort = strings.TrimSpace(opts.Effort)
		r.MaxIterations = maxIter
	})
	if err != nil {
		cancel()
		return Run{}, err
	}

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		status, summary, errMsg := m.runAutoLoop(runCtx, ws, run, providerID, prov, maxIter, opts)
		m.finalizeRun(run, status, summary, errMsg)
	}()
	return snap, nil
}

// RunAutoLoopSync executes an autonomous implement -> verify -> fix loop synchronously.
func (m *Manager) RunAutoLoopSync(ctx context.Context, ws config.Workspace, opts AutoLoopOptions) (Run, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	providerID, prov, maxIter, err := m.prepareAutoLoop(ws, opts)
	if err != nil {
		return Run{}, err
	}
	wsID := normalizeWorkspaceID(ws.ID)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	run, _, err := m.beginRun(wsID, ws.Path, KindAutoLoop, cancel, func(r *Run) {
		r.Task = strings.TrimSpace(opts.Task)
		r.Provider = providerID
		r.Model = strings.TrimSpace(opts.Model)
		r.Effort = strings.TrimSpace(opts.Effort)
		r.MaxIterations = maxIter
	})
	if err != nil {
		return Run{}, err
	}

	status, summary, errMsg := m.runAutoLoop(runCtx, ws, run, providerID, prov, maxIter, opts)
	return m.finalizeRun(run, status, summary, errMsg), nil
}

// ListRuns returns persisted and active self-dev runs for wsID (newest first).
func (m *Manager) ListRuns(wsID string) []Run {
	id := normalizeWorkspaceID(wsID)
	m.mu.Lock()
	m.ensureLoadedLocked(id)
	stored := m.runs[id]
	out := make([]Run, 0, len(stored))
	for _, r := range stored {
		out = append(out, cloneRun(r))
	}
	m.mu.Unlock()
	return out
}

// GetRun returns a specific run by ID for wsID.
func (m *Manager) GetRun(wsID, runID string) (Run, bool) {
	id := normalizeWorkspaceID(wsID)
	targetRunID := strings.TrimSpace(runID)
	if targetRunID == "" {
		return Run{}, false
	}

	m.mu.Lock()
	m.ensureLoadedLocked(id)
	if entry := m.activeRuns[id]; entry != nil && entry.run != nil && entry.run.ID == targetRunID {
		cp := cloneRun(*entry.run)
		m.mu.Unlock()
		return cp, true
	}
	for _, r := range m.runs[id] {
		if r.ID == targetRunID {
			cp := cloneRun(r)
			m.mu.Unlock()
			return cp, true
		}
	}
	m.mu.Unlock()
	return Run{}, false
}

// CancelRun cancels an active run matching wsID (and runID when non-empty).
func (m *Manager) CancelRun(wsID, runID string) (Run, bool) {
	id := normalizeWorkspaceID(wsID)
	targetRunID := strings.TrimSpace(runID)

	m.mu.Lock()
	entry := m.activeRuns[id]
	if entry == nil || entry.run == nil {
		m.mu.Unlock()
		return Run{}, false
	}
	if targetRunID != "" && entry.run.ID != targetRunID {
		m.mu.Unlock()
		return Run{}, false
	}
	entry.canceled = true
	entry.run.Status = StatusCanceled
	if entry.run.Summary == "" {
		entry.run.Summary = "Lauf wird abgebrochen..."
	}
	cancel := entry.cancel
	m.upsertRunLocked(id, *entry.run)
	_ = m.persistWorkspaceLocked(id)
	snap := cloneRun(*entry.run)
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	m.publishSelfDevEvent(snap, "run_canceling", "Self-Dev Lauf wird abgebrochen", nil)
	return snap, true
}

// CancelWorkspace cancels any active self-dev run in wsID.
func (m *Manager) CancelWorkspace(wsID string) {
	_, _ = m.CancelRun(wsID, "")
}

// Wait blocks until all background self-dev goroutines launched via Start* have exited.
func (m *Manager) Wait() {
	m.wg.Wait()
}

func (m *Manager) beginRun(
	wsID, repoPath, kind string,
	cancel context.CancelFunc,
	initFn func(*Run),
) (*Run, Run, error) {
	m.mu.Lock()
	m.ensureLoadedLocked(wsID)
	if existing := m.activeRuns[wsID]; existing != nil {
		m.mu.Unlock()
		return nil, Run{}, ErrRunAlreadyActive
	}

	run := &Run{
		ID:             newSelfDevRunID(),
		WorkspaceID:    wsID,
		RepoPath:       strings.TrimSpace(repoPath),
		Kind:           kind,
		Status:         StatusRunning,
		Steps:          []StepResult{},
		BrowserResults: []BrowserSummary{},
		StartedAt:      time.Now().UTC(),
	}
	if initFn != nil {
		initFn(run)
	}

	m.activeRuns[wsID] = &activeRunEntry{
		run:    run,
		cancel: cancel,
	}
	m.upsertRunLocked(wsID, *run)
	_ = m.persistWorkspaceLocked(wsID)
	snap := cloneRun(*run)
	m.mu.Unlock()

	m.publishSelfDevEvent(snap, "run_started", fmt.Sprintf("Self-Dev %s gestartet", kind), nil)
	return run, snap, nil
}

func (m *Manager) updateRun(run *Run, mutate func(*Run), eventKind, eventMsg string) Run {
	m.mu.Lock()
	if mutate != nil {
		mutate(run)
	}
	m.upsertRunLocked(run.WorkspaceID, *run)
	_ = m.persistWorkspaceLocked(run.WorkspaceID)
	snap := cloneRun(*run)
	m.mu.Unlock()

	if eventKind != "" {
		m.publishSelfDevEvent(snap, eventKind, eventMsg, nil)
	}
	return snap
}

func (m *Manager) finalizeRun(run *Run, status, summary, errMsg string) Run {
	now := time.Now().UTC()

	m.mu.Lock()
	if entry := m.activeRuns[run.WorkspaceID]; entry != nil && entry.run == run {
		if entry.canceled && status != StatusPassed && status != StatusReadyToPromote {
			status = StatusCanceled
		}
		delete(m.activeRuns, run.WorkspaceID)
	}
	run.Status = status
	run.Summary = strings.TrimSpace(summary)
	run.Error = strings.TrimSpace(errMsg)
	run.FinishedAt = &now
	run.DurationSec = math.Round(now.Sub(run.StartedAt).Seconds()*100) / 100
	m.upsertRunLocked(run.WorkspaceID, *run)
	_ = m.persistWorkspaceLocked(run.WorkspaceID)
	snap := cloneRun(*run)
	m.mu.Unlock()

	msg := snap.Summary
	if msg == "" {
		msg = fmt.Sprintf("Self-Dev %s beendet (%s)", snap.Kind, snap.Status)
	}
	m.publishSelfDevEvent(snap, "run_finished", msg, nil)
	return snap
}

func (m *Manager) upsertRunLocked(wsID string, run Run) {
	cp := cloneRun(run)
	existing := m.runs[wsID]
	for i := range existing {
		if existing[i].ID == cp.ID {
			existing[i] = cp
			m.runs[wsID] = existing
			return
		}
	}
	updated := make([]Run, 0, min(len(existing)+1, maxPersistedRuns))
	updated = append(updated, cp)
	for _, item := range existing {
		if len(updated) >= maxPersistedRuns {
			break
		}
		updated = append(updated, item)
	}
	m.runs[wsID] = updated
}

func (m *Manager) ensureLoadedLocked(wsID string) {
	if m.loaded[wsID] {
		return
	}
	m.loaded[wsID] = true
	if m.dataDir == "" {
		m.runs[wsID] = []Run{}
		return
	}

	raw, err := os.ReadFile(m.runsFilePath(wsID))
	if err != nil {
		m.runs[wsID] = []Run{}
		return
	}

	var loaded []Run
	if err := json.Unmarshal(raw, &loaded); err != nil || loaded == nil {
		m.runs[wsID] = []Run{}
		return
	}

	// Normalize any stale RUNNING entries from an interrupted previous process.
	mutated := false
	now := time.Now().UTC()
	for i := range loaded {
		if loaded[i].Steps == nil {
			loaded[i].Steps = []StepResult{}
		}
		if loaded[i].BrowserResults == nil {
			loaded[i].BrowserResults = []BrowserSummary{}
		}
		if loaded[i].Status == StatusRunning {
			loaded[i].Status = StatusFailed
			if loaded[i].Error == "" {
				loaded[i].Error = "Prozess wurde während der Ausführung beendet"
			}
			if loaded[i].FinishedAt == nil {
				t := now
				loaded[i].FinishedAt = &t
			}
			mutated = true
		}
	}
	if len(loaded) > maxPersistedRuns {
		loaded = loaded[:maxPersistedRuns]
		mutated = true
	}
	m.runs[wsID] = loaded
	if mutated {
		_ = m.persistWorkspaceLocked(wsID)
	}
}

func (m *Manager) persistWorkspaceLocked(wsID string) error {
	if m.dataDir == "" {
		return nil
	}
	dir := filepath.Join(m.dataDir, "selfdev")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	runs := m.runs[wsID]
	if runs == nil {
		runs = []Run{}
	}
	payload, err := json.MarshalIndent(runs, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic0600(dir, ".selfdev-*.tmp", m.runsFilePath(wsID), payload)
}

func (m *Manager) runsFilePath(wsID string) string {
	return filepath.Join(m.dataDir, "selfdev", sanitizeFileID(wsID)+".json")
}

func writeFileAtomic0600(dir, pattern, target string, payload []byte) error {
	tmpFile, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(payload); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return err
	}
	if err := tmpFile.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, target); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func normalizeWorkspaceID(wsID string) string {
	trimmed := strings.TrimSpace(wsID)
	if trimmed == "" {
		return defaultLocalWSID
	}
	return trimmed
}

func sanitizeFileID(id string) string {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return defaultLocalWSID
	}
	var sb strings.Builder
	sb.Grow(len(trimmed))
	for _, r := range trimmed {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	out := strings.Trim(sb.String(), "_")
	if out == "" {
		return defaultLocalWSID
	}
	return out
}

func newSelfDevRunID() string {
	var buf [6]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("sd-%d", time.Now().UnixNano())
	}
	return "sd-" + hex.EncodeToString(buf[:])
}
