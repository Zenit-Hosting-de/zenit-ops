package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

const (
	maxLiveOutputTailLines = 40
	liveMonitorInterval    = 5 * time.Second
	liveGitCacheActiveTTL  = 2500 * time.Millisecond
	liveGitCacheFrozenTTL  = 30 * time.Second
	maxLiveGitCacheEntries = 256
)

type liveGitCacheEntry struct {
	files     []LiveFileChange
	commits   []string
	fetchedAt time.Time
}

type liveGitInFlight struct {
	done    chan struct{}
	files   []LiveFileChange
	commits []string
}

var (
	liveGitCacheMu       sync.Mutex
	liveGitCache         = make(map[string]liveGitCacheEntry)
	liveGitInFlightCalls = make(map[string]*liveGitInFlight)
)

func cloneLiveGitResult(files []LiveFileChange, commits []string) ([]LiveFileChange, []string) {
	var fCopy []LiveFileChange
	if len(files) > 0 {
		fCopy = make([]LiveFileChange, len(files))
		copy(fCopy, files)
	}
	var cCopy []string
	if len(commits) > 0 {
		cCopy = make([]string, len(commits))
		copy(cCopy, commits)
	}
	return fCopy, cCopy
}

// probeLiveWorktreeGitCached coalesces concurrent git probes for the same (dir, baseBranch)
// and serves cached results within ttl so UI polling and background monitors share work.
func probeLiveWorktreeGitCached(dir, baseBranch string, ttl time.Duration) ([]LiveFileChange, []string) {
	cleanDir := filepath.Clean(strings.TrimSpace(dir))
	cleanBase := strings.TrimSpace(baseBranch)
	key := cleanDir + "\x00" + cleanBase
	now := time.Now()

	liveGitCacheMu.Lock()
	if ttl > 0 {
		if entry, ok := liveGitCache[key]; ok && now.Sub(entry.fetchedAt) < ttl {
			liveGitCacheMu.Unlock()
			return cloneLiveGitResult(entry.files, entry.commits)
		}
	}
	if call, ok := liveGitInFlightCalls[key]; ok {
		liveGitCacheMu.Unlock()
		<-call.done
		return cloneLiveGitResult(call.files, call.commits)
	}
	call := &liveGitInFlight{done: make(chan struct{})}
	liveGitInFlightCalls[key] = call
	liveGitCacheMu.Unlock()

	files, commits := probeLiveWorktreeGit(cleanDir, cleanBase)

	liveGitCacheMu.Lock()
	call.files, call.commits = cloneLiveGitResult(files, commits)
	close(call.done)
	delete(liveGitInFlightCalls, key)
	if len(liveGitCache) >= maxLiveGitCacheEntries {
		// Evict oldest entry to keep cache bounded.
		var oldestKey string
		var oldestTime time.Time
		for k, v := range liveGitCache {
			if oldestKey == "" || v.fetchedAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.fetchedAt
			}
		}
		if oldestKey != "" {
			delete(liveGitCache, oldestKey)
		}
	}
	liveGitCache[key] = liveGitCacheEntry{
		files:     call.files,
		commits:   call.commits,
		fetchedAt: time.Now(),
	}
	liveGitCacheMu.Unlock()

	return cloneLiveGitResult(files, commits)
}

func appendLayerOutputTailLocked(rt *runRuntime, layerID, msg string) {
	trimmed := strings.TrimSpace(msg)
	if trimmed == "" {
		return
	}
	if rt.outputTail == nil {
		rt.outputTail = make(map[string][]string)
	}
	trimmed = truncateRunes(trimmed, 320, "…")
	if existing := rt.outputTail[layerID]; len(existing) > 0 && existing[len(existing)-1] == trimmed {
		return
	}
	tail := append(rt.outputTail[layerID], trimmed)
	if len(tail) > maxLiveOutputTailLines {
		tail = tail[len(tail)-maxLiveOutputTailLines:]
	}
	rt.outputTail[layerID] = tail
}

// GetWorkspaceRun returns a thread-safe snapshot of a single pipeline run scoped to wsID.
func (e *Engine) GetWorkspaceRun(wsID, runID string) (*PipelineRun, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	rt, ok := e.runs[runID]
	if !ok || rt == nil || rt.run == nil || rt.run.WorkspaceID != wsID {
		return nil, errors.New("pipeline run not found")
	}
	return snapshotRunLocked(rt), nil
}

// ReadRunArtifacts reads persisted blackboard JSON files (plan.json, synthesis.json, artifacts/*.json)
// from <dataDir>/pipelines/runs/<runId>/ for a run belonging to wsID.
func (e *Engine) ReadRunArtifacts(wsID, runID string) (map[string]any, error) {
	e.mu.RLock()
	rt, ok := e.runs[runID]
	if !ok || rt == nil || rt.run == nil || rt.run.WorkspaceID != wsID {
		e.mu.RUnlock()
		return nil, errors.New("pipeline run not found")
	}
	dataDir := ""
	if e.store != nil {
		dataDir = e.store.DataDir()
	}
	e.mu.RUnlock()

	artifacts := make(map[string]any)
	out := map[string]any{
		"runId":       runID,
		"workspaceId": wsID,
		"artifacts":   artifacts,
	}
	if strings.TrimSpace(dataDir) == "" {
		return out, nil
	}

	safeRunID := sanitizeFileToken(runID)
	if safeRunID == "" {
		return out, nil
	}
	runDir := filepath.Join(dataDir, "pipelines", "runs", safeRunID)

	if raw, err := os.ReadFile(filepath.Join(runDir, "plan.json")); err == nil {
		var plan any
		if json.Unmarshal(raw, &plan) == nil {
			out["plan"] = plan
		}
	}
	if raw, err := os.ReadFile(filepath.Join(runDir, "synthesis.json")); err == nil {
		var synthesis any
		if json.Unmarshal(raw, &synthesis) == nil {
			out["synthesis"] = synthesis
		}
	}

	artDir := filepath.Join(runDir, "artifacts")
	if entries, err := os.ReadDir(artDir); err == nil {
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			name := entry.Name()
			if !strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".tmp") {
				continue
			}
			raw, readErr := os.ReadFile(filepath.Join(artDir, name))
			if readErr != nil {
				continue
			}
			var decoded any
			if json.Unmarshal(raw, &decoded) != nil {
				continue
			}
			key := strings.TrimSuffix(name, ".json")
			artifacts[key] = decoded
		}
	}

	return out, nil
}

// GetLiveSnapshot returns a rich live observability snapshot for a pipeline run,
// combining in-memory telemetry, parallel live worktree git status/commits, output tail,
// and recent non-metric EventBus events scoped to runID.
func (e *Engine) GetLiveSnapshot(workspaceID, runID string) (*PipelineLiveSnapshot, error) {
	e.mu.RLock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.RUnlock()
		return nil, errors.New("pipeline run not found")
	}

	now := time.Now().UTC()
	cs := SummarizeRunModels(rt.run)
	runCostUSD := rt.runCostUSD
	if runCostUSD <= 0 {
		runCostUSD = rt.run.RunCostUSD
	}
	if runCostUSD <= 0 {
		for _, le := range rt.run.Layers {
			if le != nil && le.CostUSD > 0 {
				runCostUSD += le.CostUSD
			}
		}
	}
	snap := &PipelineLiveSnapshot{
		RunID:        rt.run.ID,
		WorkspaceID:  rt.run.WorkspaceID,
		Status:       rt.run.Status,
		RunCostUSD:   runCostUSD,
		TotalTokens:  computeRunTotalTokensLocked(rt.run),
		DurationSec:  computeRunDurationSec(rt.run, now),
		CostSummary:  &cs,
		HubView:      buildSteuererHubViewLocked(rt),
		UpdatedAt:    now,
		Layers:       make([]LiveLayerSnapshot, 0, len(rt.run.LayerOrder)),
		RecentEvents: []bus.Event{},
	}

	type probeTarget struct {
		idx        int
		workDir    string
		baseBranch string
		active     bool
	}
	var probes []probeTarget

	for _, id := range rt.run.LayerOrder {
		le := rt.run.Layers[id]
		if le == nil {
			continue
		}
		elapsed := le.RuntimeSec
		if !le.StartedAt.IsZero() && le.FinishedAt.IsZero() && (le.Status == StateRunning || le.Status == StateHookRunning || le.Status == StatePlanning) {
			elapsed = now.Sub(le.StartedAt).Seconds()
		}
		var idleSec float64
		if !le.LastActivityAt.IsZero() && (le.Status == StateRunning || le.Status == StateHookRunning) {
			idleSec = now.Sub(le.LastActivityAt).Seconds()
			if idleSec < 0 {
				idleSec = 0
			}
		} else if !le.StartedAt.IsZero() && le.FinishedAt.IsZero() && le.Status == StateRunning {
			idleSec = now.Sub(le.StartedAt).Seconds()
		}

		tailCopy := append([]string(nil), rt.outputTail[id]...)
		if tailCopy == nil {
			tailCopy = []string{}
		}

		dir := strings.TrimSpace(le.WorkDir)
		if dir == "" {
			dir = strings.TrimSpace(le.RepoPath)
		}

		idx := len(snap.Layers)
		snap.Layers = append(snap.Layers, LiveLayerSnapshot{
			LayerID:         le.LayerID,
			LayerName:       le.LayerName,
			Status:          le.Status,
			Provider:        le.Provider,
			Model:           le.Model,
			Effort:          le.Effort,
			Branch:          le.Branch,
			WorkDir:         dir,
			ElapsedSec:      elapsed,
			IdleSec:         idleSec,
			TimeoutSec:      le.TimeoutSec,
			EventCount:      le.EventCount,
			ToolCallCount:   le.ToolCallCount,
			LastActivityAt:  le.LastActivityAt,
			LastActivityMsg: le.LastActivityMsg,
			InputTokens:     le.InputTokens,
			OutputTokens:    le.OutputTokens,
			CacheTokens:     le.CacheTokens,
			TotalTokens:     le.TotalTokens,
			CostUSD:         le.CostUSD,
			CurrentPhase:    le.CurrentPhase,
			HookRuntimeSec:  le.HookRuntimeSec,
			ChangedFiles:    []LiveFileChange{},
			RecentCommits:   []string{},
			OutputTail:      tailCopy,
		})

		if dir != "" && !isLayerWorktreeCleaned(rt.run, le) && le.Status != StateSkipped && !isReadOnlyOrchestrator(le.Role, le.Access) && (le.Status != StateIdle || le.UsingWorktree) {
			probes = append(probes, probeTarget{
				idx:        idx,
				workDir:    dir,
				baseBranch: strings.TrimSpace(le.BaseBranch),
				active:     le.Status == StateRunning || le.Status == StateHookRunning,
			})
		}
	}
	runHistoryCopy := append([]TransitionRecord(nil), rt.run.History...)
	e.mu.RUnlock()

	// Probe live git status + recent commits in parallel outside engine lock
	if len(probes) > 0 {
		var wg sync.WaitGroup
		wg.Add(len(probes))
		for _, pt := range probes {
			pt := pt
			go func() {
				defer wg.Done()
				ttl := liveGitCacheFrozenTTL
				if pt.active {
					ttl = liveGitCacheActiveTTL
				}
				files, commits := probeLiveWorktreeGitCached(pt.workDir, pt.baseBranch, ttl)
				if len(files) > 0 {
					snap.Layers[pt.idx].ChangedFiles = files
				}
				if len(commits) > 0 {
					snap.Layers[pt.idx].RecentCommits = commits
				}
			}()
		}
		wg.Wait()
	}

	// Collect recent EventBus events scoped to this pipeline run (excluding 5s metric heartbeats).
	// Cap at 500 so live polling stays strictly in-memory without triggering JSONL disk reads.
	if e.bus != nil {
		hist := e.bus.History(workspaceID, 500)
		filtered := make([]bus.Event, 0, 80)
		for _, ev := range hist {
			if ev.Type == bus.EventMetric {
				continue
			}
			if eventMatchesPipelineRun(ev, runID) {
				filtered = append(filtered, ev)
			}
		}
		if len(filtered) > 150 {
			filtered = filtered[len(filtered)-150:]
		}
		snap.RecentEvents = filtered
	}

	// Fallback for historical runs whose EventBus JSONL entries were rotated out or cleared:
	// synthesize timeline events from persisted run transition history so the stream is never empty.
	if len(snap.RecentEvents) == 0 && len(runHistoryCopy) > 0 {
		fallback := make([]bus.Event, 0, len(runHistoryCopy))
		for i, tr := range runHistoryCopy {
			evType := bus.EventTask
			switch tr.State {
			case StateFailed, StateFailedHook, StateAborted:
				evType = bus.EventError
			case StateDone:
				evType = bus.EventHandoff
			}
			ts := tr.Timestamp
			if ts.IsZero() {
				ts = now
			}
			fallback = append(fallback, bus.Event{
				ID:          fmt.Sprintf("hist-%s-%d", runID, i),
				WorkspaceID: workspaceID,
				AgentName:   "pipeline:" + tr.LayerID,
				RunID:       runID,
				Type:        evType,
				Message:     tr.Message,
				Data: map[string]any{
					"pipelineRunId": runID,
					"layerId":       tr.LayerID,
					"state":         tr.State,
					"fromHistory":   true,
				},
				Timestamp: ts,
			})
		}
		if len(fallback) > 150 {
			fallback = fallback[len(fallback)-150:]
		}
		snap.RecentEvents = fallback
	}

	return snap, nil
}

func eventMatchesPipelineRun(ev bus.Event, runID string) bool {
	if ev.RunID == runID {
		return true
	}
	if ev.Data != nil {
		if id, ok := ev.Data["pipelineRunId"].(string); ok && id == runID {
			return true
		}
		if runObj, ok := ev.Data["pipelineRun"].(*PipelineRun); ok && runObj != nil && runObj.ID == runID {
			return true
		}
		if runMap, ok := ev.Data["pipelineRun"].(map[string]any); ok {
			if id, ok := runMap["id"].(string); ok && id == runID {
				return true
			}
		}
	}
	return false
}

func probeLiveWorktreeGit(dir, baseBranch string) ([]LiveFileChange, []string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	// Use --no-optional-locks + GIT_OPTIONAL_LOCKS=0 so background polling NEVER creates
	// .git/index.lock and never races with an agent executing `git add` / `git commit`.
	statusCmd := gitCmd(ctx, dir, "--no-optional-locks", "status", "--porcelain=v1", "-uall")
	statusCmd.Env = append(statusCmd.Env, "GIT_OPTIONAL_LOCKS=0")
	statusOut, err := statusCmd.Output()
	if err != nil {
		return nil, nil
	}

	var files []LiveFileChange
	seen := make(map[string]bool)
	for _, rawLine := range strings.Split(string(statusOut), "\n") {
		if len(rawLine) < 4 {
			continue
		}
		code := strings.TrimSpace(rawLine[:2])
		if code == "" {
			code = "M"
		}
		path := strings.TrimSpace(rawLine[3:])
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		files = append(files, LiveFileChange{
			Status: code,
			Path:   path,
		})
		if len(files) >= 200 {
			break
		}
	}

	cleanBase := strings.TrimSpace(baseBranch)
	validBase := cleanBase != "" && !strings.HasPrefix(cleanBase, "-") && !strings.ContainsAny(cleanBase, " \t\r\n\x00")

	if validBase && len(files) < 200 {
		diffCmd := gitCmd(ctx, dir, "--no-optional-locks", "diff", "--name-status", cleanBase+"...HEAD", "--")
		diffCmd.Env = append(diffCmd.Env, "GIT_OPTIONAL_LOCKS=0")
		if diffOut, err := diffCmd.Output(); err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(diffOut)), "\n") {
				fields := strings.Split(line, "\t")
				if len(fields) < 2 {
					continue
				}
				code := strings.TrimSpace(fields[0])
				if code == "" {
					code = "M"
				}
				path := strings.TrimSpace(fields[len(fields)-1])
				if path == "" || seen[path] {
					continue
				}
				seen[path] = true
				files = append(files, LiveFileChange{
					Status: code,
					Path:   path,
				})
				if len(files) >= 200 {
					break
				}
			}
		}
	}

	var commits []string
	var logCmdArgs []string
	if validBase {
		logCmdArgs = []string{"--no-optional-locks", "log", "-n", "5", "--oneline", cleanBase + "..HEAD", "--"}
	} else {
		logCmdArgs = []string{"--no-optional-locks", "log", "-n", "5", "--oneline"}
	}
	logCmd := gitCmd(ctx, dir, logCmdArgs...)
	logCmd.Env = append(logCmd.Env, "GIT_OPTIONAL_LOCKS=0")
	if out, err := logCmd.Output(); err == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			line = strings.TrimSpace(line)
			if line != "" {
				commits = append(commits, line)
			}
		}
	}
	return files, commits
}

// startLayerLiveMonitor polls worktree git state every few seconds while a layer agent
// is running so the UI receives live modified-file updates and heartbeats even when a
// provider CLI buffers stdout during long coding/testing steps.
func (e *Engine) startLayerLiveMonitor(
	ctx context.Context,
	rt *runRuntime,
	layerID, providerID, spanID, execDir string,
	watchdog *providers.IdleWatchdog,
) func() {
	done := make(chan struct{})
	var stopOnce sync.Once
	stop := func() {
		stopOnce.Do(func() {
			close(done)
		})
	}

	go func() {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[pipeline] panic recovered in live monitor for layer %s: %v\n%s", layerID, rec, string(debug.Stack()))
			}
		}()
		ticker := time.NewTicker(liveMonitorInterval)
		defer ticker.Stop()

		e.mu.RLock()
		baseBranch := ""
		if le := rt.run.Layers[layerID]; le != nil {
			baseBranch = strings.TrimSpace(le.BaseBranch)
		}
		e.mu.RUnlock()

		const idleHeartbeatInterval = 30 * time.Second
		lastFileSig := ""
		lastCommitSig := ""
		lastEvCount := -1
		lastToolCalls := -1
		lastTotalTokens := int64(-1)
		lastHeartbeatAt := time.Now().UTC()
		if execDir != "" {
			initFiles, initCommits := probeLiveWorktreeGitCached(execDir, baseBranch, liveGitCacheActiveTTL)
			if len(initFiles) > 0 {
				lastFileSig = formatLiveFileSignature(initFiles)
			}
			if len(initCommits) > 0 {
				lastCommitSig = strings.Join(initCommits, "|")
			}
		}

		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				return
			case <-ticker.C:
				var files []LiveFileChange
				var commits []string
				if execDir != "" {
					files, commits = probeLiveWorktreeGitCached(execDir, baseBranch, liveGitCacheActiveTTL)
				}
				sig := formatLiveFileSignature(files)
				commitSig := strings.Join(commits, "|")
				filesChanged := sig != lastFileSig
				commitsChanged := commitSig != lastCommitSig && len(commits) > 0
				if filesChanged {
					lastFileSig = sig
					watchdog.Touch()
				}
				if commitsChanged {
					lastCommitSig = commitSig
					watchdog.Touch()
				}

				filePaths := make([]string, 0, len(files))
				for _, f := range files {
					filePaths = append(filePaths, fmt.Sprintf("[%s] %s", f.Status, f.Path))
				}

				now := time.Now().UTC()
				e.mu.Lock()
				le := rt.run.Layers[layerID]
				if le == nil || le.Status != StateRunning {
					e.mu.Unlock()
					return
				}
				le.LiveChangedFiles = filePaths
				le.RuntimeSec = now.Sub(le.StartedAt).Seconds()
				rt.run.RunCostUSD = rt.runCostUSD
				if wdAct := watchdog.LastActivity(); !wdAct.IsZero() && wdAct.After(le.LastActivityAt) {
					le.LastActivityAt = wdAct
				}
				if filesChanged || commitsChanged {
					le.LastActivityAt = now
					if commitsChanged && !filesChanged {
						le.LastActivityMsg = fmt.Sprintf("Neuer Commit im Worktree: %s", truncateRunes(commits[0], 120, "…"))
					} else {
						le.LastActivityMsg = fmt.Sprintf("Worktree aktualisiert (%d Datei(en))", len(files))
					}
				}
				wsID := rt.workspace.ID
				runID := rt.run.ID
				subagent := le.AgentProfile
				elapsedSec := le.RuntimeSec
				toolCalls := le.ToolCallCount
				evCount := le.EventCount
				runCost := rt.runCostUSD
				layerCost := le.CostUSD
				layerTokens := le.TotalTokens
				totalTokens := computeRunTotalTokensLocked(rt.run)
				rt.run.TotalTokens = totalTokens
				lastActMsg := le.LastActivityMsg
				lastActAt := le.LastActivityAt
				e.mu.Unlock()

				if filesChanged || commitsChanged {
					preview := filePaths
					if len(preview) > 6 {
						preview = preview[:6]
					}
					msg := fmt.Sprintf("Live Worktree-Änderungen (%d): %s", len(files), strings.Join(preview, ", "))
					if len(files) == 0 && commitsChanged {
						msg = fmt.Sprintf("Live Worktree-Commit: %s", truncateRunes(commits[0], 140, "…"))
					} else if len(files) > 6 {
						msg += fmt.Sprintf(" (+%d weitere)", len(files)-6)
					}
					e.bus.Publish(bus.Event{
						WorkspaceID: wsID,
						Provider:    providerID,
						AgentName:   "pipeline:" + layerID,
						RunID:       runID,
						SpanID:      spanID,
						Subagent:    subagent,
						Type:        bus.EventTask,
						Message:     msg,
						Data: map[string]any{
							"pipelineRunId":   runID,
							"layerId":         layerID,
							"liveFiles":       true,
							"changedFiles":    files,
							"recentCommits":   commits,
							"elapsedSec":      elapsedSec,
							"eventCount":      evCount,
							"toolCallCount":   toolCalls,
							"runCostUsd":      runCost,
							"layerCostUsd":    layerCost,
							"layerTokens":     layerTokens,
							"totalTokens":     totalTokens,
							"lastActivityAt":  lastActAt,
							"lastActivityMsg": lastActMsg,
						},
					})
					lastEvCount = evCount
					lastToolCalls = toolCalls
					lastTotalTokens = totalTokens
					lastHeartbeatAt = now
				} else if evCount != lastEvCount || toolCalls != lastToolCalls || totalTokens != lastTotalTokens || now.Sub(lastHeartbeatAt) >= idleHeartbeatInterval {
					e.bus.Publish(bus.Event{
						WorkspaceID: wsID,
						Provider:    providerID,
						AgentName:   "pipeline:" + layerID,
						RunID:       runID,
						SpanID:      spanID,
						Subagent:    subagent,
						Type:        bus.EventMetric,
						Message:     fmt.Sprintf("Live-Heartbeat (%s): %.0fs aktiv · %d Events · %d Tools · %d Dateien", layerID, elapsedSec, evCount, toolCalls, len(files)),
						Data: map[string]any{
							"pipelineRunId":   runID,
							"layerId":         layerID,
							"liveHeartbeat":   true,
							"elapsedSec":      elapsedSec,
							"changedCount":    len(files),
							"eventCount":      evCount,
							"toolCallCount":   toolCalls,
							"runCostUsd":      runCost,
							"layerCostUsd":    layerCost,
							"layerTokens":     layerTokens,
							"totalTokens":     totalTokens,
							"lastActivityMsg": lastActMsg,
						},
					})
					lastEvCount = evCount
					lastToolCalls = toolCalls
					lastTotalTokens = totalTokens
					lastHeartbeatAt = now
				}
			}
		}
	}()

	return stop
}

func formatLiveFileSignature(files []LiveFileChange) string {
	if len(files) == 0 {
		return ""
	}
	var b strings.Builder
	for _, f := range files {
		b.WriteString(f.Status)
		b.WriteByte(':')
		b.WriteString(f.Path)
		b.WriteByte('|')
	}
	return b.String()
}
