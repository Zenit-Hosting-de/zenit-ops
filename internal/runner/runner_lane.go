package runner

import (
	"context"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func makeLaneKey(workspaceID, workDir string) string {
	trimmed := strings.TrimSpace(workDir)
	if trimmed == "" {
		return workspaceID
	}
	clean := filepath.Clean(trimmed)
	if clean == "" || clean == "." {
		return workspaceID
	}
	if resolved, err := filepath.EvalSymlinks(clean); err == nil {
		clean = filepath.Clean(resolved)
		if clean == "" || clean == "." {
			return workspaceID
		}
	}
	return workspaceID + "::" + clean
}

func (r *Runner) getLane(workspaceID, workDir string) *workspaceLane {
	key := makeLaneKey(workspaceID, workDir)
	r.mu.Lock()
	defer r.mu.Unlock()
	lane, ok := r.lanes[key]
	if !ok {
		lane = &workspaceLane{
			workspaceID: workspaceID,
			workDir:     filepath.Clean(strings.TrimSpace(workDir)),
			queue:       []*Job{},
		}
		r.lanes[key] = lane
	}
	return lane
}

func (r *Runner) workspaceLanes(workspaceID string) []*workspaceLane {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []*workspaceLane
	for _, l := range r.lanes {
		if l.workspaceID == workspaceID {
			out = append(out, l)
		}
	}
	return out
}

func (r *Runner) processLane(workspaceID string, lane *workspaceLane) {
	defer r.laneWG.Done()
	for {
		lane.mu.Lock()
		if len(lane.queue) == 0 {
			lane.workerBusy = false
			lane.active = nil
			lane.activeCancel = nil
			lane.mu.Unlock()
			return
		}
		job := lane.queue[0]
		lane.queue = lane.queue[1:]

		// Re-check budget before starting queued job
		allowed, budgetSt := r.guardian.AllowRun(job.Provider)
		if !allowed {
			job.Status = JobFailed
			job.Error = budgetSt.Reason
			job.FinishedAt = time.Now().UTC()
			failedSnap := *job
			lane.blocked = true
			lane.blockReason = budgetSt.Reason
			lane.mu.Unlock()

			r.RecordJobHistory(failedSnap)
			r.notifyJobLifecycle(failedSnap)
			r.bus.Publish(bus.Event{
				WorkspaceID:  workspaceID,
				Provider:     job.Provider,
				AgentName:    "budget-guardian",
				RunID:        job.RunID,
				SpanID:       job.SpanID,
				ParentSpanID: job.ParentSpanID,
				Subagent:     job.Subagent,
				Type:         bus.EventError,
				Message:      budgetSt.Reason,
				Data:         map[string]any{"jobId": job.ID},
			})
			r.updateTrackedJob(failedSnap, true)
			continue
		}

		ctx, cancel := context.WithCancel(context.Background())
		job.Status = JobRunning
		job.StartedAt = time.Now().UTC()
		lane.active = job
		lane.activeCancel = cancel
		jobSnap := *job
		lane.mu.Unlock()

		r.updateTrackedJob(jobSnap, false)
		execRes := r.executeJob(ctx, jobSnap)
		cancel()

		lane.mu.Lock()
		job.Status = execRes.status
		job.Error = execRes.errMsg
		job.Output = execRes.output
		job.FinishedAt = execRes.finishedAt
		if !job.StartedAt.IsZero() && !execRes.finishedAt.IsZero() {
			if d := execRes.finishedAt.Sub(job.StartedAt).Seconds(); d >= 0 {
				job.DurationSec = d
			}
		}
		job.TotalTokens = execRes.totalTokens
		job.CostUSD = execRes.costUSD
		finishedSnap := *job
		lane.active = nil
		lane.activeCancel = nil
		lane.mu.Unlock()

		r.RecordJobHistory(finishedSnap)
		r.notifyJobLifecycle(finishedSnap)
		r.updateTrackedJob(finishedSnap, true)
	}
}

// StopWorkspace immediately kills all active process groups for workspaceID across its directory lanes.
// If clearQueue is true, queued jobs in all lanes of workspaceID are also canceled.
func (r *Runner) StopWorkspace(workspaceID string, clearQueue bool) (stoppedActive bool, clearedCount int) {
	lanes := r.workspaceLanes(workspaceID)
	var canceledQueued []Job
	for _, lane := range lanes {
		lane.mu.Lock()
		if lane.activeCancel != nil {
			lane.activeCancel()
			stoppedActive = true
		}
		if clearQueue && len(lane.queue) > 0 {
			clearedCount += len(lane.queue)
			now := time.Now().UTC()
			for _, q := range lane.queue {
				q.Status = JobCanceled
				if q.Error == "" {
					q.Error = "canceled while queued"
				}
				q.FinishedAt = now
				canceledQueued = append(canceledQueued, *q)
			}
			lane.queue = []*Job{}
		}
		lane.mu.Unlock()
	}
	for _, cp := range canceledQueued {
		r.updateTrackedJob(cp, true)
		r.RecordJobHistory(cp)
		r.notifyJobLifecycle(cp)
	}
	return stoppedActive, clearedCount
}

// CancelQueuedJob removes a specific queued job before it starts running.
func (r *Runner) CancelQueuedJob(workspaceID, jobID string) bool {
	lanes := r.workspaceLanes(workspaceID)
	for _, lane := range lanes {
		lane.mu.Lock()
		for i, j := range lane.queue {
			if j.ID == jobID {
				j.Status = JobCanceled
				if j.Error == "" {
					j.Error = "canceled while queued"
				}
				j.FinishedAt = time.Now().UTC()
				cp := *j
				lane.queue = append(lane.queue[:i], lane.queue[i+1:]...)
				lane.mu.Unlock()
				r.updateTrackedJob(cp, true)
				r.RecordJobHistory(cp)
				r.notifyJobLifecycle(cp)
				return true
			}
		}
		lane.mu.Unlock()
	}
	return false
}

// CancelJob cancels either a currently running job or a queued job matching jobID in workspaceID.
func (r *Runner) CancelJob(workspaceID, jobID string) bool {
	if r.CancelQueuedJob(workspaceID, jobID) {
		return true
	}
	lanes := r.workspaceLanes(workspaceID)
	for _, lane := range lanes {
		lane.mu.Lock()
		if lane.active != nil && lane.active.ID == jobID && lane.activeCancel != nil {
			lane.activeCancel()
			lane.mu.Unlock()
			return true
		}
		lane.mu.Unlock()
	}
	return false
}

// State returns the aggregated live status, active job(s), and queue of a single workspace
// across all of its directory/worktree lanes.
func (r *Runner) State(workspaceID string) WorkspaceRuntimeState {
	lanes := r.workspaceLanes(workspaceID)
	st := WorkspaceRuntimeState{
		WorkspaceID: workspaceID,
		Status:      StatusIdle,
		ActiveJobs:  []*Job{},
		Queue:       []*Job{},
	}
	for _, lane := range lanes {
		lane.mu.Lock()
		if lane.active != nil {
			cp := *lane.active
			st.ActiveJobs = append(st.ActiveJobs, &cp)
			if st.ActiveJob == nil {
				st.ActiveJob = &cp
			}
			st.Status = StatusRunning
		} else if lane.blocked && st.Status == StatusIdle {
			st.Status = StatusBlocked
			st.BlockReason = lane.blockReason
		}
		for _, q := range lane.queue {
			cp := *q
			st.Queue = append(st.Queue, &cp)
		}
		lane.mu.Unlock()
	}
	sort.Slice(st.ActiveJobs, func(i, j int) bool {
		return st.ActiveJobs[i].CreatedAt.Before(st.ActiveJobs[j].CreatedAt)
	})
	sort.Slice(st.Queue, func(i, j int) bool {
		return st.Queue[i].CreatedAt.Before(st.Queue[j].CreatedAt)
	})
	if len(st.ActiveJobs) > 0 {
		st.ActiveJob = st.ActiveJobs[0]
	}
	return st
}

// AllStates returns the runtime status for all provided workspace IDs.
func (r *Runner) AllStates(workspaceIDs []string) map[string]WorkspaceRuntimeState {
	out := make(map[string]WorkspaceRuntimeState, len(workspaceIDs))
	for _, id := range workspaceIDs {
		out[id] = r.State(id)
	}
	return out
}

// SystemMetrics returns live process & host telemetry including active runs and total queue depth.
func (r *Runner) SystemMetrics() telemetry.SystemMetrics {
	r.mu.Lock()
	lanes := make([]*workspaceLane, 0, len(r.lanes))
	for _, l := range r.lanes {
		lanes = append(lanes, l)
	}
	r.mu.Unlock()

	var active []telemetry.ActiveRunMetric
	totalQueue := 0
	for _, l := range lanes {
		l.mu.Lock()
		totalQueue += len(l.queue)
		if l.active != nil {
			active = append(active, telemetry.ActiveRunMetric{
				WorkspaceID: l.active.WorkspaceID,
				JobID:       l.active.ID,
				Provider:    l.active.Provider,
				AgentName:   l.active.AgentName,
				Mode:        l.active.Mode,
				RuntimeSec:  time.Since(l.active.StartedAt).Seconds(),
			})
		}
		l.mu.Unlock()
	}
	return r.collector.Collect(active, totalQueue)
}
