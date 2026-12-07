package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/autopilot"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

const defaultTaskTriageTimeout = 3 * time.Minute

// handleAssistTask handles POST /api/workspaces/{id}/tasks/assist.
// It returns a deterministic, zero-LLM structured ticket draft based on raw input,
// workspace layers, and any existing CodeGraph artifacts.
func (s *Server) handleAssistTask(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Input        string `json:"input"`
		RawInput     string `json:"rawInput"`
		Prompt       string `json:"prompt"`
		CategoryHint string `json:"categoryHint"`
		Category     string `json:"category"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	rawInput := strings.TrimSpace(body.Input)
	if rawInput == "" {
		rawInput = strings.TrimSpace(body.RawInput)
	}
	if rawInput == "" {
		rawInput = strings.TrimSpace(body.Prompt)
	}
	if rawInput == "" {
		writeErr(w, http.StatusBadRequest, "input is required")
		return
	}

	categoryHint := strings.TrimSpace(body.CategoryHint)
	if categoryHint == "" {
		categoryHint = strings.TrimSpace(body.Category)
	}

	draft := tasks.BuildTaskAssistDraft(ws, rawInput, categoryHint)
	writeJSON(w, http.StatusOK, map[string]any{"draft": draft})
}

// handleTriageTask handles POST /api/workspaces/{id}/tasks/{taskId}/triage.
// It marks the task triageStatus="running" immediately and executes read-only AI triage
// (with deterministic CodeGraph fallback if no AI provider is available) asynchronously.
func (s *Server) handleTriageTask(w http.ResponseWriter, r *http.Request) {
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
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Effort   string `json:"effort"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	updated, err := s.startTaskTriageAsync(ws, task, body.Provider, body.Model, body.Effort)
	if err != nil {
		if errors.Is(err, tasks.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		if errors.Is(err, errTriageInFlight) {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{"task": updated})
}

// handleFixTask handles POST /api/workspaces/{id}/tasks/{taskId}/fix.
// It launches a pipeline run with the task + triage context prompt, inheriting
// Autopilot workspace defaults unless overridden in the request body.
func (s *Server) handleFixTask(w http.ResponseWriter, r *http.Request) {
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
	if s.deps.Pipeline == nil {
		writeErr(w, http.StatusServiceUnavailable, "pipeline engine not configured")
		return
	}
	task, ok := s.deps.Tasks.Get(ws.ID, taskID)
	if !ok {
		writeErr(w, http.StatusNotFound, "task not found")
		return
	}

	var body struct {
		LayerID               string   `json:"layerId"`
		StartLayer            string   `json:"startLayer"`
		UseWorktrees          *bool    `json:"useWorktrees,omitempty"`
		AutoPlan              *bool    `json:"autoPlan,omitempty"`
		EnableVerifier        *bool    `json:"enableVerifier,omitempty"`
		MaxVerifierFixLoops   *int     `json:"maxVerifierFixLoops,omitempty"`
		AutoCreatePRs         *bool    `json:"autoCreatePRs,omitempty"`
		AutoPRDraft           *bool    `json:"autoPRDraft,omitempty"`
		AutoMergeToDevelop    *bool    `json:"autoMergeToDevelop,omitempty"`
		AutoMergeTargetBranch string   `json:"autoMergeTargetBranch,omitempty"`
		ProtectedBranches     []string `json:"protectedBranches,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	apCfg := autopilot.DefaultWorkspaceConfig()
	if s.deps.Autopilot != nil {
		apCfg = s.deps.Autopilot.GetConfig(ws.ID)
	}

	useWorktrees := apCfg.UseWorktrees
	if body.UseWorktrees != nil {
		useWorktrees = *body.UseWorktrees
	}
	autoPlan := apCfg.AutoPlan
	if body.AutoPlan != nil {
		autoPlan = *body.AutoPlan
	}
	enableVerifier := apCfg.EnableVerifier
	if body.EnableVerifier != nil {
		enableVerifier = *body.EnableVerifier
	}
	maxFixLoops := apCfg.MaxVerifierFixLoops
	if body.MaxVerifierFixLoops != nil {
		maxFixLoops = *body.MaxVerifierFixLoops
	}
	autoCreatePRs := apCfg.AutoCreatePRs
	if body.AutoCreatePRs != nil {
		autoCreatePRs = *body.AutoCreatePRs
	}
	autoPRDraft := apCfg.AutoPRDraft
	if body.AutoPRDraft != nil {
		autoPRDraft = *body.AutoPRDraft
	}
	autoMergeToDevelop := apCfg.AutoMergeToDevelop
	if body.AutoMergeToDevelop != nil {
		autoMergeToDevelop = *body.AutoMergeToDevelop
	}
	autoMergeTargetBranch := strings.TrimSpace(apCfg.AutoMergeTargetBranch)
	if trimmed := strings.TrimSpace(body.AutoMergeTargetBranch); trimmed != "" {
		autoMergeTargetBranch = trimmed
	}
	protectedBranches := append([]string(nil), apCfg.ProtectedBranches...)
	if len(body.ProtectedBranches) > 0 {
		protectedBranches = append([]string(nil), body.ProtectedBranches...)
	}

	explicitLayer := strings.TrimSpace(body.StartLayer)
	if explicitLayer == "" {
		explicitLayer = strings.TrimSpace(body.LayerID)
	}
	targetLayer := strings.TrimSpace(task.TargetLayer)
	if targetLayer == "" {
		targetLayer = strings.TrimSpace(apCfg.DefaultStartLayer)
	}
	startLayer := selectTaskPipelineLayer(ws, explicitLayer, targetLayer)

	taskLaunchMu.Lock()
	defer taskLaunchMu.Unlock()
	if runID, active := s.activeTaskPipelineRun(ws.ID, task.ID); active {
		writeErr(w, http.StatusConflict, "task already has an active run: "+runID)
		return
	}

	prompt := tasks.BuildFixTicketPrompt(task)
	run, err := s.pipelineStarter(r)(ws, pipeline.StartRequest{
		StartLayer:            startLayer,
		Ticket:                prompt,
		AutoRetry:             true,
		UseWorktrees:          &useWorktrees,
		AutoPlan:              autoPlan,
		EnableVerifier:        enableVerifier,
		MaxVerifierFixLoops:   maxFixLoops,
		AutoCreatePRs:         autoCreatePRs,
		AutoPRDraft:           autoPRDraft,
		AutoMergeToDevelop:    autoMergeToDevelop,
		AutoMergeTargetBranch: autoMergeTargetBranch,
		ProtectedBranches:     protectedBranches,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	inProgress := tasks.StatusInProgress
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
			RunID:       run.ID,
			Type:        bus.EventTask,
			Message:     fmt.Sprintf("1-Klick-Fix via Pipeline (%s) gestartet: %s", startLayer, updated.Title),
			Data:        map[string]any{"task": updated, "runId": run.ID, "startLayer": startLayer},
		})
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"task": updated,
		"run":  run,
	})
}

// errTriageInFlight is returned when a triage for the task is still running.
var errTriageInFlight = errors.New("triage for this task is already running")

// triageToken owns a triageInFlight key; done is set once its run has persisted the result.
type triageToken struct{ done atomic.Bool }

func (s *Server) startTaskTriageAsync(ws config.Workspace, task tasks.Task, providerID, model, effort string) (tasks.Task, error) {
	key, tok := ws.ID+"/"+task.ID, &triageToken{}
	if old, busy := s.triageInFlight.LoadOrStore(key, tok); busy {
		// Take over only from a run that already persisted its result; the task status lags a run that is just starting.
		if ot, _ := old.(*triageToken); ot == nil || !ot.done.Load() || !s.triageInFlight.CompareAndSwap(key, old, tok) {
			return tasks.Task{}, errTriageInFlight
		}
	}
	runningStatus := tasks.TriageStatusRunning
	emptyErr := ""
	updated, err := s.deps.Tasks.Update(ws.ID, task.ID, tasks.TaskPatch{
		TriageStatus: &runningStatus,
		TriageError:  &emptyErr,
	})
	if err != nil {
		s.triageInFlight.CompareAndDelete(key, tok)
		return tasks.Task{}, err
	}

	if s.deps.Bus != nil {
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    "zenit-ops",
			AgentName:   "triage",
			Type:        bus.EventTask,
			Message:     fmt.Sprintf("KI-Triage gestartet: %s", updated.Title),
			Data:        map[string]any{"task": updated, "triageStatus": tasks.TriageStatusRunning},
		})
	}

	go func() {
		defer s.triageInFlight.CompareAndDelete(key, tok)
		s.runTaskTriage(ws, updated, providerID, model, effort)
		tok.done.Store(true)
	}()
	return updated, nil
}

func (s *Server) runTaskTriage(ws config.Workspace, task tasks.Task, providerID, model, effort string) {
	defer func() {
		if rec := recover(); rec != nil {
			s.persistTaskTriageFailure(ws.ID, task.ID, task.Title, fmt.Sprintf("Triage panic: %v", rec))
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), defaultTaskTriageTimeout)
	defer cancel()

	targetDir := strings.TrimSpace(ws.Path)
	if layerID := strings.TrimSpace(task.TargetLayer); layerID != "" {
		if layer, found := findLayer(ws, layerID); found {
			targetDir = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		}
	}

	focusFiles := s.collectTriageFocusFiles(targetDir, task)
	prov, resolvedModel, resolvedEffort := s.resolveAvailableTriageProvider(ctx, ws, task, providerID, model, effort)

	var result tasks.TriageResult
	usedFallback := false
	providerLabel := "codegraph"

	if prov != nil {
		providerLabel = prov.ID()
		prompt := tasks.BuildTriagePrompt(ws, task, focusFiles)

		var outMu sync.Mutex
		var outBuf strings.Builder
		runErr := prov.Run(ctx, providers.RunRequest{
			WorkspaceID:   ws.ID,
			WorkspacePath: targetDir,
			Prompt:        prompt,
			AgentName:     "triage",
			Mode:          "verifier",
			Model:         resolvedModel,
			Effort:        resolvedEffort,
			ReadOnly:      true,
		}, func(line providers.ParsedLine) {
			msg := strings.TrimSpace(line.Message)
			if msg == "" {
				return
			}
			outMu.Lock()
			if outBuf.Len() > 0 {
				outBuf.WriteByte('\n')
			}
			outBuf.WriteString(msg)
			outMu.Unlock()
		})
		if runErr != nil {
			s.persistTaskTriageFailure(ws.ID, task.ID, task.Title, runErr.Error())
			return
		}

		outMu.Lock()
		rawOut := outBuf.String()
		outMu.Unlock()

		result = tasks.ParseTriageOutput(rawOut)
		if len(result.AffectedFiles) == 0 && len(focusFiles) > 0 {
			result.AffectedFiles = append([]string(nil), focusFiles...)
		}
		if strings.TrimSpace(result.Summary) == "" && strings.TrimSpace(result.RootCause) == "" && strings.TrimSpace(result.FixPlan) == "" {
			result.Summary = "KI-Triage abgeschlossen, aber keine strukturierte Ausgabe empfangen."
		}
	} else {
		usedFallback = true
		result = s.buildCodeGraphFallbackTriage(targetDir, task, focusFiles)
	}

	doneStatus := tasks.TriageStatusDone
	emptyErr := ""
	now := time.Now().UTC()
	files := result.AffectedFiles
	updated, err := s.deps.Tasks.Update(ws.ID, task.ID, tasks.TaskPatch{
		TriageStatus:        &doneStatus,
		TriageSummary:       &result.Summary,
		TriageRootCause:     &result.RootCause,
		TriageFixPlan:       &result.FixPlan,
		TriageAffectedFiles: &files,
		TriageUpdatedAt:     &now,
		TriageError:         &emptyErr,
	})
	if err != nil {
		return
	}

	if s.deps.Bus != nil {
		msg := fmt.Sprintf("KI-Triage abgeschlossen: %s", updated.Title)
		if usedFallback {
			msg = fmt.Sprintf("CodeGraph-Triage abgeschlossen (kein KI-Provider verfügbar): %s", updated.Title)
		}
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: ws.ID,
			Provider:    providerLabel,
			AgentName:   "triage",
			Type:        bus.EventTask,
			Message:     msg,
			Data: map[string]any{
				"task":         updated,
				"triageStatus": tasks.TriageStatusDone,
				"fallback":     usedFallback,
			},
		})
	}
}

func (s *Server) persistTaskTriageFailure(wsID, taskID, title, errMsg string) {
	if s.deps.Tasks == nil {
		return
	}
	failedStatus := tasks.TriageStatusFailed
	now := time.Now().UTC()
	trimmedErr := strings.TrimSpace(errMsg)
	updated, err := s.deps.Tasks.Update(wsID, taskID, tasks.TaskPatch{
		TriageStatus:    &failedStatus,
		TriageError:     &trimmedErr,
		TriageUpdatedAt: &now,
	})
	if err != nil {
		return
	}
	if s.deps.Bus != nil {
		s.deps.Bus.Publish(bus.Event{
			WorkspaceID: wsID,
			Provider:    "zenit-ops",
			AgentName:   "triage",
			Type:        bus.EventTask,
			Message:     fmt.Sprintf("KI-Triage fehlgeschlagen (%s): %s", title, trimmedErr),
			Data: map[string]any{
				"task":         updated,
				"triageStatus": tasks.TriageStatusFailed,
				"error":        trimmedErr,
			},
		})
	}
}

func (s *Server) resolveAvailableTriageProvider(ctx context.Context, ws config.Workspace, task tasks.Task, requestedProvider, model, effort string) (providers.AgentProvider, string, string) {
	if s.deps.Registry == nil {
		return nil, "", ""
	}

	preferred := strings.TrimSpace(requestedProvider)
	if preferred == "" && strings.TrimSpace(task.TargetLayer) != "" {
		if layer, found := findLayer(ws, task.TargetLayer); found && strings.TrimSpace(layer.Provider) != "" {
			preferred = strings.TrimSpace(layer.Provider)
		}
	}
	provID, resolvedModel, resolvedEffort := s.resolveAgentProviderDefaults(ws, preferred, model, effort)

	isProviderReady := func(p providers.AgentProvider) bool {
		if p == nil {
			return false
		}
		for _, st := range s.deps.Registry.Statuses() {
			if st.ID == p.ID() && st.Found {
				return true
			}
		}
		probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		return p.Discover(probeCtx).Found
	}

	if provID != "" {
		if p, ok := s.deps.Registry.Get(provID); ok && isProviderReady(p) {
			return p, resolvedModel, resolvedEffort
		}
	}

	// Fallback to any already-discovered available provider.
	for _, st := range s.deps.Registry.Statuses() {
		if !st.Found {
			continue
		}
		if p, ok := s.deps.Registry.Get(st.ID); ok {
			_, m, e := s.resolveAgentProviderDefaults(ws, st.ID, model, effort)
			return p, m, e
		}
	}
	return nil, "", ""
}

func (s *Server) collectTriageFocusFiles(targetDir string, task tasks.Task) []string {
	if targetDir == "" || config.IsProtectedPath(targetDir) {
		return nil
	}
	info, err := os.Stat(targetDir)
	if err != nil || !info.IsDir() {
		return nil
	}

	var g *codegraph.CodeGraphSummary
	var idx *codegraph.GraphIndex
	if s.deps.GraphEngine != nil {
		g, idx, _ = s.deps.GraphEngine.GetIndexed(targetDir)
	}
	if g == nil {
		return nil
	}
	query := strings.TrimSpace(task.Title + "\n" + task.Description)
	plan := codegraph.PlanTaskFromGraph(g, idx, targetDir, query, nil, 6)
	files := make([]string, 0, len(plan.Steps))
	seen := make(map[string]struct{}, len(plan.Steps))
	for _, st := range plan.Steps {
		f := strings.TrimSpace(st.File)
		if f == "" {
			continue
		}
		if _, exists := seen[f]; exists {
			continue
		}
		seen[f] = struct{}{}
		files = append(files, f)
	}
	return files
}

func (s *Server) buildCodeGraphFallbackTriage(targetDir string, task tasks.Task, focusFiles []string) tasks.TriageResult {
	var g *codegraph.CodeGraphSummary
	var idx *codegraph.GraphIndex

	if targetDir != "" && !config.IsProtectedPath(targetDir) {
		if info, err := os.Stat(targetDir); err == nil && info.IsDir() {
			if s.deps.GraphEngine != nil {
				g, idx, _ = s.deps.GraphEngine.GetIndexed(targetDir)
			}
			if g == nil {
				g, _ = codegraph.LoadOrBuild(targetDir)
			}
		}
	}

	if g == nil || len(g.Nodes) == 0 {
		return tasks.TriageResult{
			Summary:       fmt.Sprintf("Statische CodeGraph-Fallback-Analyse für %q (kein KI-Provider verfügbar, kein CodeGraph-Knoten im Zielverzeichnis gefunden).", task.Title),
			RootCause:     "Kein KI-Provider konfiguriert/verfügbar; manuelle Prüfung anhand der Ticket-Beschreibung erforderlich.",
			FixPlan:       "1. Ticket-Beschreibung und Logs prüfen.\n2. Betroffene Stellen im Repository identifizieren.\n3. Fix implementieren und Tests ausführen.",
			AffectedFiles: focusFiles,
		}
	}

	query := strings.TrimSpace(task.Title + "\n" + task.Description)
	plan := codegraph.PlanTaskFromGraph(g, idx, targetDir, query, focusFiles, 8)

	files := make([]string, 0, len(plan.Steps)+len(plan.AffectedTests))
	seen := make(map[string]struct{})
	addFile := func(f string) {
		f = strings.TrimSpace(f)
		if f == "" {
			return
		}
		if _, ok := seen[f]; ok {
			return
		}
		seen[f] = struct{}{}
		files = append(files, f)
	}
	for _, st := range plan.Steps {
		addFile(st.File)
	}
	for _, tf := range plan.AffectedTests {
		addFile(tf)
	}
	for _, ff := range focusFiles {
		addFile(ff)
	}

	summary := strings.TrimSpace(plan.Summary)
	if summary == "" {
		summary = fmt.Sprintf("CodeGraph-Fallback-Analyse abgeschlossen (Risiko: %s, %d geschätzte Dateien).", plan.RiskLevel, plan.EstimatedFiles)
	}

	var rcParts []string
	rcParts = append(rcParts, fmt.Sprintf("Statische CodeGraph-Analyse (kein KI-Provider verfügbar) — Risiko: %s (Score %d).", plan.RiskLevel, plan.RiskScore))
	if len(plan.AffectedRoutes) > 0 {
		rcParts = append(rcParts, "Betroffene Routen: "+strings.Join(plan.AffectedRoutes, ", ")+".")
	}
	if len(plan.Steps) > 0 && strings.TrimSpace(plan.Steps[0].Reason) != "" {
		rcParts = append(rcParts, "Primärer Treffer: "+plan.Steps[0].File+" ("+plan.Steps[0].Reason+").")
	}

	var fixLines []string
	for i, st := range plan.Steps {
		action := strings.TrimSpace(st.Action)
		if action == "" {
			action = "Prüfen & anpassen"
		}
		fixLines = append(fixLines, fmt.Sprintf("%d. %s: %s (%s)", i+1, st.File, action, st.Reason))
	}
	if len(plan.RecommendedCmds) > 0 {
		fixLines = append(fixLines, "Verifikation: "+strings.Join(plan.RecommendedCmds, " && "))
	}
	if len(fixLines) == 0 {
		fixLines = append(fixLines, "1. Relevante Dateien im CodeGraph prüfen und gezielten Fix inkl. Tests umsetzen.")
	}

	return tasks.TriageResult{
		Summary:       summary,
		RootCause:     strings.Join(rcParts, " "),
		FixPlan:       strings.Join(fixLines, "\n"),
		AffectedFiles: files,
	}
}
