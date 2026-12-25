package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	maxPersistedRunsPerWorkspace = 50
	pipelineCrashAbortNote       = "Prozess vor Neustart beendet"
)

var persistFileMu sync.Mutex

type persistedWorkspaceRuns struct {
	WorkspaceID string         `json:"workspaceId"`
	UpdatedAt   time.Time      `json:"updatedAt"`
	Runs        []*PipelineRun `json:"runs"`
}

// SaveWorkspaceRunsLocked collects all pipeline runs for workspaceID, sorts them newest-first
// (keeping up to 50 runs), and writes them atomically to <dataDir>/pipelines/<workspaceId>.json.
// Caller must hold e.mu (either Lock or RLock).
func (e *Engine) SaveWorkspaceRunsLocked(workspaceID string) {
	if e == nil || e.store == nil {
		return
	}
	safeID, ok := sanitizePipelineWorkspaceID(workspaceID)
	if !ok {
		return
	}

	runs := make([]*PipelineRun, 0)
	for _, rt := range e.runs {
		if rt == nil || rt.run == nil {
			continue
		}
		if rt.run.WorkspaceID == workspaceID {
			snap := snapshotRunLocked(rt)
			copyRuntimeFieldsToSnapshot(rt, snap)
			runs = append(runs, snap)
		}
	}

	sort.Slice(runs, func(i, j int) bool {
		if !runs[i].CreatedAt.Equal(runs[j].CreatedAt) {
			return runs[i].CreatedAt.After(runs[j].CreatedAt)
		}
		return runs[i].ID > runs[j].ID
	})
	if len(runs) > maxPersistedRunsPerWorkspace {
		runs = runs[:maxPersistedRunsPerWorkspace]
	}

	payload := persistedWorkspaceRuns{
		WorkspaceID: workspaceID,
		UpdatedAt:   time.Now().UTC(),
		Runs:        runs,
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return
	}

	dir := filepath.Join(e.store.DataDir(), "pipelines")
	targetPath := filepath.Join(dir, safeID+".json")

	persistFileMu.Lock()
	defer persistFileMu.Unlock()

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	tmpFile, err := os.CreateTemp(dir, safeID+".*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return
	}
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return
	}
	if err := tmpFile.Close(); err != nil {
		return
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return
	}
	cleanupTmp = false
}

// persistRunLocked is an internal convenience helper for saving the workspace runs
// associated with rt while holding e.mu.
func (e *Engine) persistRunLocked(rt *runRuntime) {
	if rt == nil || rt.run == nil {
		return
	}
	e.SaveWorkspaceRunsLocked(rt.run.WorkspaceID)
}

// PersistWorkspaceRuns is a thread-safe wrapper that snapshots and persists all runs
// for workspaceID to disk.
func (e *Engine) PersistWorkspaceRuns(workspaceID string) {
	if e == nil {
		return
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	e.SaveWorkspaceRunsLocked(workspaceID)
}

// LoadPersistedRuns scans <dataDir>/pipelines/*.json on startup and restores historical
// PipelineRun snapshots into the engine. Any stale RUNNING runs left over from a prior
// crash/restart are cleanly marked ABORTED with note "Prozess vor Neustart beendet".
func (e *Engine) LoadPersistedRuns() error {
	if e == nil || e.store == nil {
		return nil
	}
	dir := filepath.Join(e.store.DataDir(), "pipelines")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read pipelines dir: %w", err)
	}

	healedWorkspaces := make(map[string]bool)
	var loadErrs []string

	e.mu.Lock()
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".tmp") {
			continue
		}

		fullPath := filepath.Join(dir, name)
		raw, err := os.ReadFile(fullPath)
		if err != nil {
			loadErrs = append(loadErrs, fmt.Sprintf("%s: %v", name, err))
			continue
		}

		runs, fileWSID, err := decodePersistedRuns(raw)
		if err != nil {
			loadErrs = append(loadErrs, fmt.Sprintf("%s: %v", name, err))
			continue
		}

		for _, run := range runs {
			if run == nil || strings.TrimSpace(run.ID) == "" {
				continue
			}
			if run.WorkspaceID == "" {
				run.WorkspaceID = fileWSID
			}
			if run.WorkspaceID == "" {
				run.WorkspaceID = strings.TrimSuffix(name, ".json")
			}

			normalizeLoadedRun(run)
			if healStaleDeployResults(run) {
				healedWorkspaces[run.WorkspaceID] = true
			}
			if healStaleRunningRun(run) {
				healedWorkspaces[run.WorkspaceID] = true
			}

			if _, exists := e.runs[run.ID]; exists {
				continue
			}

			rt := e.buildRestoredRuntime(run)
			e.runs[run.ID] = rt
		}
	}

	e.pruneInMemoryRunsLocked()

	for wsID := range healedWorkspaces {
		e.SaveWorkspaceRunsLocked(wsID)
	}
	e.mu.Unlock()

	if len(loadErrs) > 0 {
		return fmt.Errorf("some pipeline persistence files could not be loaded: %s", strings.Join(loadErrs, "; "))
	}
	return nil
}

func decodePersistedRuns(raw []byte) ([]*PipelineRun, string, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil, "", nil
	}
	if strings.HasPrefix(trimmed, "[") {
		var runs []*PipelineRun
		if err := json.Unmarshal(raw, &runs); err != nil {
			return nil, "", err
		}
		return runs, "", nil
	}
	var doc persistedWorkspaceRuns
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, "", err
	}
	return doc.Runs, doc.WorkspaceID, nil
}

func normalizeLoadedRun(run *PipelineRun) {
	if run.LayerOrder == nil {
		run.LayerOrder = []string{}
	}
	if run.Layers == nil {
		run.Layers = map[string]*LayerExecution{}
	}
	if run.ActiveLayers == nil {
		run.ActiveLayers = []string{}
	}
	if run.HumanAnswers == nil {
		run.HumanAnswers = []HumanAnswerRecord{}
	}
	if run.History == nil {
		run.History = []TransitionRecord{}
	}
	if run.PendingApproval != nil && len(run.PendingApprovals) == 0 {
		ap := *run.PendingApproval
		run.PendingApprovals = map[string]*PendingApproval{
			ap.TargetLayer: &ap,
		}
	} else if run.PendingApproval == nil && len(run.PendingApprovals) > 0 {
		run.PendingApproval = pickPrimaryApproval(run.LayerOrder, run.PendingApprovals)
	}
	if run.BlockedLayer != "" && len(run.BlockedLayers) == 0 {
		run.BlockedLayers = map[string]string{
			run.BlockedLayer: run.BlockedReason,
		}
	} else if run.BlockedLayer == "" && len(run.BlockedLayers) > 0 {
		run.BlockedLayer, run.BlockedReason = pickPrimaryBlocked(run.LayerOrder, run.BlockedLayers)
	}
}

// healStaleRunningRun converts any run still marked RUNNING (or having active in-flight layers)
// from before a daemon restart into ABORTED so the UI never displays ghost running pipelines.
// healStaleDeployResults marks deploys that were still in progress when the process died as failed.
func healStaleDeployResults(run *PipelineRun) bool {
	healed := false
	for i := range run.DeployResults {
		if res := &run.DeployResults[i]; res.Status == "running" {
			res.Status = "failed"
			res.Phase = "done"
			res.Error = "Deploy durch Neustart unterbrochen — Zustand auf dem Zielsystem bitte prüfen"
			res.FinishedAt = time.Now().UTC()
			healed = true
		}
	}
	return healed
}

func healStaleRunningRun(run *PipelineRun) bool {
	hasInFlightLayer := false
	for _, le := range run.Layers {
		if le == nil {
			continue
		}
		if isInFlightLayerState(le.Status) {
			hasInFlightLayer = true
			break
		}
	}

	if run.Status != RunRunning && !hasInFlightLayer {
		return false
	}

	now := time.Now().UTC()
	run.Status = RunAborted
	run.AbortReason = pipelineCrashAbortNote
	run.PendingApproval = nil
	run.PendingApprovals = nil
	run.ActiveLayers = []string{}
	run.UpdatedAt = now
	if run.FinishedAt.IsZero() {
		run.FinishedAt = now
	}

	recordedTransition := false
	for _, id := range run.LayerOrder {
		le := run.Layers[id]
		if le == nil {
			continue
		}
		if isInFlightLayerState(le.Status) {
			le.Status = StateAborted
			if le.FinishedAt.IsZero() {
				le.FinishedAt = now
			}
			if le.LastError == "" {
				le.LastError = pipelineCrashAbortNote
			}
			run.History = append(run.History, TransitionRecord{
				Timestamp: now,
				LayerID:   id,
				State:     StateAborted,
				Message:   pipelineCrashAbortNote,
			})
			recordedTransition = true
		}
	}
	// Also handle any layers present in the map that weren't listed in LayerOrder
	for id, le := range run.Layers {
		if le == nil {
			continue
		}
		if isInFlightLayerState(le.Status) {
			le.Status = StateAborted
			if le.FinishedAt.IsZero() {
				le.FinishedAt = now
			}
			if le.LastError == "" {
				le.LastError = pipelineCrashAbortNote
			}
			run.History = append(run.History, TransitionRecord{
				Timestamp: now,
				LayerID:   id,
				State:     StateAborted,
				Message:   pipelineCrashAbortNote,
			})
			recordedTransition = true
		}
	}

	if !recordedTransition {
		run.History = append(run.History, TransitionRecord{
			Timestamp: now,
			LayerID:   run.StartLayer,
			State:     StateAborted,
			Message:   pipelineCrashAbortNote,
		})
	}
	return true
}

func isInFlightLayerState(st LayerState) bool {
	return st == StatePlanning || st == StateRunning || st == StateQueued || st == StateHookRunning || st == StateWaitingUpstream
}

func (e *Engine) buildRestoredRuntime(run *PipelineRun) *runRuntime {
	ws, ok := e.store.GetWorkspace(run.WorkspaceID)
	if !ok {
		ws = config.Workspace{ID: run.WorkspaceID}
	}
	layerConfigs := make(map[string]config.LayerConfig, len(ws.Layers))
	for _, l := range ws.Layers {
		layerConfigs[l.ID] = l
	}

	ctx, cancel := context.WithCancel(context.Background())
	// Historical terminal runs need no active context; interactive resume paths
	// (RespondBlocked/Retry/Approve) recreate a fresh context if ctx.Err() != nil.
	if run.Status == RunDone || run.Status == RunFailed || run.Status == RunAborted {
		cancel()
	}

	resumeStack := append([]resumeFrame(nil), run.ResumeStack...)
	if resumeStack == nil {
		resumeStack = []resumeFrame{}
	}
	visitCount := make(map[string]int, len(run.VisitCount))
	for k, v := range run.VisitCount {
		visitCount[k] = v
	}
	pendingContext := clonePendingContextMap(run.PendingContext)
	if pendingContext == nil {
		pendingContext = make(map[string]layerInputContext)
	}
	pendingInputs := make(map[string][]UpstreamArtifact, len(run.PendingInputs))
	for k, v := range run.PendingInputs {
		pendingInputs[k] = append([]UpstreamArtifact(nil), v...)
	}
	pendingUpstreamQueue := clonePendingUpstreamQueue(run.PendingUpstreamQueue)
	if pendingUpstreamQueue == nil {
		pendingUpstreamQueue = make(map[string][]queuedUpstreamRequest)
	}
	hubParseWarning := ""
	if run.HubView != nil {
		hubParseWarning = strings.TrimSpace(run.HubView.ParseWarning)
	}
	expectedParents := make(map[string][]string, len(run.ExpectedParents))
	for k, v := range run.ExpectedParents {
		expectedParents[k] = append([]string(nil), v...)
	}
	completedParents := make(map[string]map[string]bool, len(run.CompletedParents))
	for k, list := range run.CompletedParents {
		m := make(map[string]bool, len(list))
		for _, p := range list {
			m[p] = true
		}
		completedParents[k] = m
	}

	return &runRuntime{
		run:                  cloneRun(run),
		workspace:            ws,
		layerConfigs:         layerConfigs,
		resumeStack:          resumeStack,
		visitCount:           visitCount,
		activeCount:          0,
		runCostUSD:           run.RunCostUSD,
		cancel:               cancel,
		ctx:                  ctx,
		pendingContext:       pendingContext,
		pendingInputs:        pendingInputs,
		pendingUpstreamQueue: pendingUpstreamQueue,
		expectedParents:      expectedParents,
		completedParents:     completedParents,
		hubParseWarning:      hubParseWarning,
		layerOverrides:       make(map[string]layerRetryOverride),
	}
}

func copyRuntimeFieldsToSnapshot(rt *runRuntime, dst *PipelineRun) {
	if rt == nil || dst == nil {
		return
	}
	if rt.runCostUSD > 0 || dst.RunCostUSD == 0 {
		dst.RunCostUSD = rt.runCostUSD
	}
	dst.ResumeStack = append([]resumeFrame(nil), rt.resumeStack...)
	if len(rt.visitCount) > 0 {
		vc := make(map[string]int, len(rt.visitCount))
		for k, v := range rt.visitCount {
			vc[k] = v
		}
		dst.VisitCount = vc
	}
	if len(rt.pendingContext) > 0 {
		dst.PendingContext = clonePendingContextMap(rt.pendingContext)
	} else {
		dst.PendingContext = nil
	}
	if len(rt.pendingInputs) > 0 {
		pi := make(map[string][]UpstreamArtifact, len(rt.pendingInputs))
		for k, v := range rt.pendingInputs {
			pi[k] = append([]UpstreamArtifact(nil), v...)
		}
		dst.PendingInputs = pi
	} else {
		dst.PendingInputs = nil
	}
	if len(rt.pendingUpstreamQueue) > 0 {
		dst.PendingUpstreamQueue = clonePendingUpstreamQueue(rt.pendingUpstreamQueue)
	} else {
		dst.PendingUpstreamQueue = nil
	}
	if len(rt.expectedParents) > 0 {
		ep := make(map[string][]string, len(rt.expectedParents))
		for k, v := range rt.expectedParents {
			ep[k] = append([]string(nil), v...)
		}
		dst.ExpectedParents = ep
	}
	if len(rt.completedParents) > 0 {
		cp := make(map[string][]string, len(rt.completedParents))
		for k, set := range rt.completedParents {
			list := make([]string, 0, len(set))
			for p := range set {
				list = append(list, p)
			}
			sort.Strings(list)
			cp[k] = list
		}
		dst.CompletedParents = cp
	}
}

func sanitizePipelineWorkspaceID(workspaceID string) (string, bool) {
	id := strings.TrimSpace(workspaceID)
	if id == "" {
		return "", false
	}
	base := filepath.Base(id)
	if base != id || base == "." || base == ".." || strings.ContainsAny(base, `/\`) {
		return "", false
	}
	return base, true
}
