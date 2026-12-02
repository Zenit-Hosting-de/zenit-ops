package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

const (
	maxLiveOutputTailLines = 40
	liveMonitorInterval    = 5 * time.Second
)

func appendLayerOutputTailLocked(rt *runRuntime, layerID, msg string) {
	trimmed := strings.TrimSpace(msg)
	if trimmed == "" {
		return
	}
	if rt.outputTail == nil {
		rt.outputTail = make(map[string][]string)
	}
	trimmed = truncateRunes(trimmed, 320, "…")
	tail := append(rt.outputTail[layerID], trimmed)
	if len(tail) > maxLiveOutputTailLines {
		tail = tail[len(tail)-maxLiveOutputTailLines:]
	}
	rt.outputTail[layerID] = tail
}

// GetLiveSnapshot returns a rich live observability snapshot for a pipeline run,
// combining in-memory telemetry, live worktree git status/commits, output tail,
// and recent EventBus events scoped to runID.
func (e *Engine) GetLiveSnapshot(workspaceID, runID string) (*PipelineLiveSnapshot, error) {
	e.mu.RLock()
	rt, ok := e.runs[runID]
	if !ok || rt.run.WorkspaceID != workspaceID {
		e.mu.RUnlock()
		return nil, errors.New("pipeline run not found")
	}

	now := time.Now().UTC()
	snap := &PipelineLiveSnapshot{
		RunID:        rt.run.ID,
		WorkspaceID:  rt.run.WorkspaceID,
		Status:       rt.run.Status,
		RunCostUSD:   rt.runCostUSD,
		UpdatedAt:    now,
		Layers:       make([]LiveLayerSnapshot, 0, len(rt.run.LayerOrder)),
		RecentEvents: []bus.Event{},
	}

	type probeTarget struct {
		idx     int
		workDir string
		active  bool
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
			ChangedFiles:    []LiveFileChange{},
			RecentCommits:   []string{},
			OutputTail:      tailCopy,
		})

		if dir != "" && (le.Status != StateIdle || le.UsingWorktree) {
			probes = append(probes, probeTarget{
				idx:     idx,
				workDir: dir,
				active:  le.Status == StateRunning || le.Status == StateHookRunning,
			})
		}
	}
	e.mu.RUnlock()

	// Probe live git status + recent commits outside engine lock
	for _, pt := range probes {
		files, commits := probeLiveWorktreeGit(pt.workDir)
		if len(files) > 0 {
			snap.Layers[pt.idx].ChangedFiles = files
		}
		if len(commits) > 0 {
			snap.Layers[pt.idx].RecentCommits = commits
		}
	}

	// Collect recent EventBus events scoped to this pipeline run
	if e.bus != nil {
		hist := e.bus.History(workspaceID, 300)
		filtered := make([]bus.Event, 0, 80)
		for _, ev := range hist {
			if eventMatchesPipelineRun(ev, runID) {
				filtered = append(filtered, ev)
			}
		}
		if len(filtered) > 150 {
			filtered = filtered[len(filtered)-150:]
		}
		snap.RecentEvents = filtered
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

func probeLiveWorktreeGit(dir string) ([]LiveFileChange, []string) {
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
	for _, rawLine := range strings.Split(string(statusOut), "\n") {
		if len(rawLine) < 4 {
			continue
		}
		code := strings.TrimSpace(rawLine[:2])
		if code == "" {
			code = "M"
		}
		path := strings.TrimSpace(rawLine[3:])
		if path == "" {
			continue
		}
		files = append(files, LiveFileChange{
			Status: code,
			Path:   path,
		})
		if len(files) >= 60 {
			break
		}
	}

	var commits []string
	logCmd := gitCmd(ctx, dir, "--no-optional-locks", "log", "-n", "5", "--oneline")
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
			_ = recover()
		}()
		ticker := time.NewTicker(liveMonitorInterval)
		defer ticker.Stop()

		const idleHeartbeatInterval = 30 * time.Second
		lastFileSig := ""
		lastCommitSig := ""
		lastEvCount := -1
		lastToolCalls := -1
		lastHeartbeatAt := time.Now().UTC()
		if execDir != "" {
			initFiles, initCommits := probeLiveWorktreeGit(execDir)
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
					files, commits = probeLiveWorktreeGit(execDir)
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
							"lastActivityAt":  lastActAt,
							"lastActivityMsg": lastActMsg,
						},
					})
					lastEvCount = evCount
					lastToolCalls = toolCalls
					lastHeartbeatAt = now
				} else if evCount != lastEvCount || toolCalls != lastToolCalls || now.Sub(lastHeartbeatAt) >= idleHeartbeatInterval {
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
							"lastActivityMsg": lastActMsg,
						},
					})
					lastEvCount = evCount
					lastToolCalls = toolCalls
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
