package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

// handleListTasks handles GET /api/workspaces/{id}/tasks.
func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.deps.Store.GetWorkspace(id); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Tasks == nil {
		writeErr(w, http.StatusServiceUnavailable, "task store not configured")
		return
	}
	list := s.deps.Tasks.List(id)
	writeJSON(w, http.StatusOK, map[string]any{"tasks": list})
}

// handleCreateTask handles POST /api/workspaces/{id}/tasks.
func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Tasks == nil {
		writeErr(w, http.StatusServiceUnavailable, "task store not configured")
		return
	}

	var body struct {
		Title         string         `json:"title"`
		Description   string         `json:"description"`
		Status        tasks.Status   `json:"status"`
		Priority      tasks.Priority `json:"priority"`
		Category      string         `json:"category"`
		Source        string         `json:"source"`
		AutoTriage    bool           `json:"autoTriage"`
		TargetLayer   string         `json:"targetLayer"`
		Tags          []string       `json:"tags"`
		GitHubIssue   int            `json:"githubIssue"`
		PipelineRunID string         `json:"pipelineRunId"`
		JobID         string         `json:"jobId"`
		SubagentRunID string         `json:"subagentRunId"`
		Branch        string         `json:"branch"`
		WorktreePath  string         `json:"worktreePath"`
		ForgeIssueURL string         `json:"forgeIssueUrl"`
		ForgeProvider string         `json:"forgeProvider"`
		PRURLs        []string       `json:"prUrls"`
		GoalID        string         `json:"goalId"`
		DependsOn     []string       `json:"dependsOn"`
		ReleaseTag    string         `json:"releaseTag"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	created, err := s.deps.Tasks.Create(ws.ID, tasks.Task{
		Title:         body.Title,
		Description:   body.Description,
		Status:        body.Status,
		Priority:      body.Priority,
		Category:      body.Category,
		Source:        body.Source,
		AutoTriage:    body.AutoTriage,
		TargetLayer:   body.TargetLayer,
		Tags:          body.Tags,
		GitHubIssue:   body.GitHubIssue,
		PipelineRunID: body.PipelineRunID,
		JobID:         body.JobID,
		SubagentRunID: body.SubagentRunID,
		Branch:        body.Branch,
		WorktreePath:  body.WorktreePath,
		ForgeIssueURL: body.ForgeIssueURL,
		ForgeProvider: body.ForgeProvider,
		PRURLs:        body.PRURLs,
		GoalID:        body.GoalID,
		DependsOn:     body.DependsOn,
		ReleaseTag:    body.ReleaseTag,
	})
	if err != nil {
		if errors.Is(err, tasks.ErrInvalidTask) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	if s.deps.Autopilot != nil {
		s.deps.Autopilot.NotifyWorkspace(ws.ID)
	}

	if s.deps.Bus != nil {
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    "zenit-ops",
			AgentName:   "tasks",
			Type:        bus.EventTask,
			Message:     fmt.Sprintf("Task erstellt: %s [%s]", created.Title, created.Priority),
			Data:        map[string]any{"task": created},
		})
	}

	if created.AutoTriage {
		if triaging, triageErr := s.startTaskTriageAsync(ws, created, "", "", ""); triageErr == nil {
			created = triaging
		}
	}

	writeJSON(w, http.StatusCreated, created)
}

// handleUpdateTask handles PUT /api/workspaces/{id}/tasks/{taskId}.
func (s *Server) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	taskID := r.PathValue("taskId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Tasks == nil {
		writeErr(w, http.StatusServiceUnavailable, "task store not configured")
		return
	}

	var patch tasks.TaskPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	prevTask, _ := s.deps.Tasks.Get(ws.ID, taskID)

	updated, err := s.deps.Tasks.Update(ws.ID, taskID, patch)
	if err != nil {
		if errors.Is(err, tasks.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		if errors.Is(err, tasks.ErrInvalidTask) {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	// If the task was manually marked as done, automatically abort any still-active linked pipeline
	// so it does not keep burning CPU/tokens as an orphan run.
	if updated.Status == tasks.StatusDone && s.deps.Pipeline != nil {
		runID := strings.TrimSpace(updated.PipelineRunID)
		if runID == "" {
			runID = strings.TrimSpace(prevTask.PipelineRunID)
		}
		if runID != "" {
			if run, runErr := s.deps.Pipeline.GetWorkspaceRun(ws.ID, runID); runErr == nil && run != nil {
				switch run.Status {
				case pipeline.RunRunning, pipeline.RunBlocked, pipeline.RunAwaitingApproval:
					if _, abortErr := s.deps.Pipeline.Abort(ws.ID, runID); abortErr == nil {
						// Re-assert StatusDone in case a synchronous RunAborted lifecycle callback
						// mutated the linked task status during Abort.
						doneStatus := tasks.StatusDone
						prevErr := updated.LastError
						if restored, restoreErr := s.deps.Tasks.Update(ws.ID, updated.ID, tasks.TaskPatch{
							Status:    &doneStatus,
							LastError: &prevErr,
						}); restoreErr == nil {
							updated = restored
						}
						if s.deps.Bus != nil {
							s.deps.Bus.Publish(bus.Event{
								WorkspaceID: ws.ID,
								Provider:    "zenit-ops",
								AgentName:   "tasks",
								RunID:       runID,
								Type:        bus.EventTask,
								Message:     fmt.Sprintf("Laufende Pipeline %s automatisch abgebrochen (Task %q manuell als erledigt markiert)", runID, updated.Title),
								Data: map[string]any{
									"taskId": updated.ID,
									"runId":  runID,
									"reason": "Task manuell als erledigt markiert",
								},
							})
						}
					}
				}
			}
		}
	}

	if updated.Status == tasks.StatusDone && s.deps.Autopilot != nil {
		s.deps.Autopilot.NotifyWorkspace(ws.ID)
	}

	writeJSON(w, http.StatusOK, updated)
}

// handleDeleteTask handles DELETE /api/workspaces/{id}/tasks/{taskId}.
func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	taskID := r.PathValue("taskId")
	if _, ok := s.deps.Store.GetWorkspace(id); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Tasks == nil {
		writeErr(w, http.StatusServiceUnavailable, "task store not configured")
		return
	}

	if err := s.deps.Tasks.Delete(id, taskID); err != nil {
		if errors.Is(err, tasks.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"deleted": taskID})
}

// handleLaunchTask handles POST /api/workspaces/{id}/tasks/{taskId}/launch.
func (s *Server) handleLaunchTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	taskID := r.PathValue("taskId")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Tasks == nil {
		writeErr(w, http.StatusServiceUnavailable, "task store not configured")
		return
	}

	task, ok := s.deps.Tasks.Get(ws.ID, taskID)
	if !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}

	var body struct {
		Mode         string `json:"mode"`
		LayerID      string `json:"layerId"`
		UseWorktrees *bool  `json:"useWorktrees,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	mode := strings.ToLower(strings.TrimSpace(body.Mode))
	if mode == "" {
		mode = "agent"
	}
	if mode != "pipeline" && mode != "agent" {
		writeErr(w, http.StatusBadRequest, "mode must be 'pipeline' or 'agent'")
		return
	}

	taskLaunchMu.Lock()
	defer taskLaunchMu.Unlock()
	if runID, active := s.activeTaskPipelineRun(ws.ID, task.ID); active {
		writeErr(w, http.StatusConflict, "task already has an active run: "+runID)
		return
	}

	prompt := buildTaskTicketPrompt(task)
	inProgress := tasks.StatusInProgress

	if mode == "pipeline" && len(ws.Layers) > 0 {
		if s.deps.Pipeline == nil {
			writeErr(w, http.StatusServiceUnavailable, "pipeline engine not configured")
			return
		}
		startLayer := selectTaskPipelineLayer(ws, body.LayerID, task.TargetLayer)
		run, err := s.pipelineStarter(r)(ws, pipeline.StartRequest{
			StartLayer:   startLayer,
			Ticket:       prompt,
			AutoRetry:    true,
			UseWorktrees: body.UseWorktrees,
		})
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}

		runID := run.ID
		empty := ""
		updated, err := s.deps.Tasks.Update(ws.ID, task.ID, tasks.TaskPatch{
			Status:        &inProgress,
			PipelineRunID: &runID,
			LastError:     &empty,
		})
		if err != nil {
			task.Status = inProgress
			task.PipelineRunID = runID
			updated = task
		}

		if s.deps.Bus != nil {
			s.deps.Bus.Publish(bus.Event{
				WorkspaceID: ws.ID,
				Provider:    "zenit-ops",
				AgentName:   "tasks",
				Type:        bus.EventTask,
				Message:     fmt.Sprintf("Task via Pipeline (%s) gestartet: %s", startLayer, updated.Title),
				Data:        map[string]any{"task": updated, "runId": run.ID, "startLayer": startLayer},
			})
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"task": updated,
			"run":  run,
		})
		return
	}

	pipelineFallback := mode == "pipeline" && len(ws.Layers) == 0

	// Single-agent execution (targeted at a specific layer if matched, else root workspace).
	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner not configured")
		return
	}

	scopedWS := ws
	prov := ws.DefaultProvider
	agentName := "master"
	matchedLayerID := ""

	targetLayerID := strings.TrimSpace(body.LayerID)
	if targetLayerID == "" {
		targetLayerID = strings.TrimSpace(task.TargetLayer)
	}
	if targetLayerID != "" {
		if layer, found := findLayer(ws, targetLayerID); found {
			scopedWS.Path = resolveWorkspaceLayerPath(ws.Path, layer.Path)
			if strings.TrimSpace(layer.Provider) != "" {
				prov = layer.Provider
			}
			agentName = "agent:" + layer.ID
			matchedLayerID = layer.ID
		}
	}

	job, err := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    prov,
		Mode:        "task",
		Prompt:      prompt,
		AgentName:   agentName,
		LayerID:     matchedLayerID,
		TaskSummary: task.Title,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	jobID := job.ID
	updated, err := s.deps.Tasks.Update(ws.ID, task.ID, tasks.TaskPatch{
		Status: &inProgress,
		JobID:  &jobID,
	})
	if err != nil {
		task.Status = inProgress
		task.JobID = jobID
		updated = task
	}

	if s.deps.Bus != nil {
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    job.Provider,
			AgentName:   agentName,
			Type:        bus.EventTask,
			Message:     fmt.Sprintf("Task an Agent (%s) übergeben: %s", agentName, updated.Title),
			Data:        map[string]any{"task": updated, "jobId": job.ID},
		})
	}
	resp := map[string]any{
		"task": updated,
		"job":  job,
	}
	if pipelineFallback {
		resp["fallbackMode"] = "agent"
		resp["notice"] = "Workspace hat keine konfigurierten Pipeline-Layer — Task wurde automatisch im Single-Agent-Modus gestartet."
	}
	writeJSON(w, http.StatusAccepted, resp)
}

// taskLaunchMu serializes check-then-start of task runs so two concurrent launches cannot both pass the check.
var taskLaunchMu sync.Mutex

// activeTaskPipelineRun returns the task's linked pipeline run or agent job while it still runs: a second
// launch would orphan it, and marking the task done would then abort only the newer run.
func (s *Server) activeTaskPipelineRun(wsID, taskID string) (string, bool) {
	if s.deps.Tasks == nil {
		return "", false
	}
	t, ok := s.deps.Tasks.Get(wsID, taskID)
	if !ok {
		return "", false
	}
	if s.deps.Runner != nil && strings.TrimSpace(t.JobID) != "" {
		if job, found := s.deps.Runner.GetJob(t.JobID); found && (job.Status == runner.JobQueued || job.Status == runner.JobRunning) {
			return t.JobID, true
		}
	}
	if s.deps.Pipeline == nil || strings.TrimSpace(t.PipelineRunID) == "" {
		return "", false
	}
	run, err := s.deps.Pipeline.GetWorkspaceRun(wsID, t.PipelineRunID)
	if err != nil || run == nil {
		return "", false
	}
	switch run.Status {
	case pipeline.RunRunning, pipeline.RunBlocked, pipeline.RunAwaitingApproval:
		return t.PipelineRunID, true
	}
	return "", false
}

func buildTaskTicketPrompt(task tasks.Task) string {
	var sb strings.Builder
	if task.GitHubIssue > 0 {
		fmt.Fprintf(&sb, "Task (#%d): %s\n", task.GitHubIssue, task.Title)
		fmt.Fprintf(&sb, "GitHub Issue: #%d\n", task.GitHubIssue)
	} else {
		fmt.Fprintf(&sb, "Task: %s\n", task.Title)
	}
	if task.Priority != "" {
		fmt.Fprintf(&sb, "Priority: %s\n", task.Priority)
	}
	if strings.TrimSpace(task.TargetLayer) != "" {
		fmt.Fprintf(&sb, "Target Layer: %s\n", strings.TrimSpace(task.TargetLayer))
	}
	if strings.TrimSpace(task.Branch) != "" {
		fmt.Fprintf(&sb, "Branch: %s\n", strings.TrimSpace(task.Branch))
	}
	if strings.TrimSpace(task.ForgeIssueURL) != "" {
		if strings.TrimSpace(task.ForgeProvider) != "" {
			fmt.Fprintf(&sb, "Forge Issue (%s): %s\n", strings.TrimSpace(task.ForgeProvider), strings.TrimSpace(task.ForgeIssueURL))
		} else {
			fmt.Fprintf(&sb, "Forge Issue: %s\n", strings.TrimSpace(task.ForgeIssueURL))
		}
	}
	if len(task.Tags) > 0 {
		fmt.Fprintf(&sb, "Tags: %s\n", strings.Join(task.Tags, ", "))
	}
	if desc := strings.TrimSpace(task.Description); desc != "" {
		sb.WriteString("\nDescription:\n")
		sb.WriteString(desc)
		sb.WriteString("\n")
	}
	return strings.TrimSpace(sb.String())
}

func selectTaskPipelineLayer(ws config.Workspace, explicitLayerID, taskTargetLayer string) string {
	if id := strings.TrimSpace(explicitLayerID); id != "" {
		return id
	}
	if id := strings.TrimSpace(taskTargetLayer); id != "" {
		if _, found := findLayer(ws, id); found {
			return id
		}
	}
	for _, l := range ws.Layers {
		if strings.EqualFold(strings.TrimSpace(l.Role), "orchestrator") || strings.EqualFold(strings.TrimSpace(l.ID), "steuerer") {
			return l.ID
		}
	}
	for _, l := range ws.Layers {
		if strings.EqualFold(strings.TrimSpace(l.Role), "backend") || strings.EqualFold(strings.TrimSpace(l.ID), "backend") {
			return l.ID
		}
	}
	if len(ws.Layers) > 0 {
		return ws.Layers[0].ID
	}
	return ""
}
