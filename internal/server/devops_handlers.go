package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
)

const (
	maxPromptLogsBytes   = 12 * 1024
	maxPromptEventsBytes = 4 * 1024
)

func (s *Server) handleK8sPodLogs(w http.ResponseWriter, r *http.Request) {
	ctxName := strings.TrimSpace(r.URL.Query().Get("context"))
	ns := strings.TrimSpace(r.URL.Query().Get("namespace"))
	pod := strings.TrimSpace(r.URL.Query().Get("pod"))
	if pod == "" {
		writeErr(w, http.StatusBadRequest, "pod parameter is required")
		return
	}

	tail := 150
	if rawTail := strings.TrimSpace(r.URL.Query().Get("tail")); rawTail != "" {
		if parsed, err := strconv.Atoi(rawTail); err == nil {
			tail = parsed
		}
	}

	logs, err := s.deps.Kubernetes.PodLogs(r.Context(), ctxName, ns, pod, tail)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	events, evErr := s.deps.Kubernetes.PodEvents(r.Context(), ctxName, ns, pod)
	if evErr != nil {
		events = fmt.Sprintf("(Pod-Events konnten nicht geladen werden: %s)", evErr.Error())
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"context":   ctxName,
		"namespace": ns,
		"pod":       pod,
		"logs":      logs,
		"events":    events,
	})
}

func (s *Server) handleK8sDebugPod(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Context     string `json:"context"`
		Namespace   string `json:"namespace"`
		Pod         string `json:"pod"`
		WorkspaceID string `json:"workspaceId"`
		LayerID     string `json:"layerId"`
		Tail        int    `json:"tail"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	pod := strings.TrimSpace(body.Pod)
	wsID := strings.TrimSpace(body.WorkspaceID)
	if pod == "" {
		writeErr(w, http.StatusBadRequest, "pod is required")
		return
	}
	if wsID == "" {
		writeErr(w, http.StatusBadRequest, "workspaceId is required")
		return
	}

	ws, ok := s.deps.Store.GetWorkspace(wsID)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	scopedWS := ws
	prov := ws.DefaultProvider
	agentName := "k8s-debug"
	targetLabel := ws.Name

	if layerID := strings.TrimSpace(body.LayerID); layerID != "" {
		layer, found := findLayer(ws, layerID)
		if !found {
			writeErr(w, http.StatusNotFound, "layer not found")
			return
		}
		scopedWS.Path = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		if strings.TrimSpace(layer.Provider) != "" {
			prov = layer.Provider
		}
		agentName = "k8s-debug:" + layer.ID
		targetLabel = fmt.Sprintf("%s / %s", ws.Name, layer.Name)
	}

	ctxName := strings.TrimSpace(body.Context)
	ns := strings.TrimSpace(body.Namespace)
	tail := body.Tail
	if tail <= 0 {
		tail = 150
	}

	// Best-effort diagnostics fetch so debugging can proceed even if one kubectl call fails.
	logs, logErr := s.deps.Kubernetes.PodLogs(r.Context(), ctxName, ns, pod, tail)
	if logErr != nil {
		logs = fmt.Sprintf("(Logs nicht abrufbar: %s)", logErr.Error())
	} else if strings.TrimSpace(logs) == "" {
		logs = "(keine Log-Ausgabe vorhanden)"
	}

	events, evErr := s.deps.Kubernetes.PodEvents(r.Context(), ctxName, ns, pod)
	if evErr != nil {
		events = fmt.Sprintf("(Events nicht abrufbar: %s)", evErr.Error())
	} else if strings.TrimSpace(events) == "" {
		events = "(keine Events vorhanden)"
	}

	logsExcerpt := trimTailUTF8(strings.TrimSpace(logs), maxPromptLogsBytes)
	eventsExcerpt := trimTailUTF8(strings.TrimSpace(events), maxPromptEventsBytes)

	prompt := fmt.Sprintf(`Kubernetes Pod-Fehleranalyse & Debugging

Pod-Metadaten:
- Cluster-Kontext: %s
- Namespace: %s
- Pod: %s
- Ziel-Repository: %s (%s)

Kubernetes-Events:
`+"```"+`
%s
`+"```"+`

Aktuelle Pod-Logs (letzte %d Zeilen):
`+"```"+`
%s
`+"```"+`

Aufgabe:
1. Analysiere die Root-Cause anhand der Pod-Events und Logs (CrashLoopBackOff, OOM, Konfigurations-/Env-Fehler, Exception/Stacktrace, Readiness/Liveness-Probe etc.).
2. Lokalisiere die betroffenen Stellen im Codebase-Repository.
3. Entwickle und implementiere einen sauberen Fix (oder dokumentiere notwendige Cluster-/Konfigurationsänderungen, falls kein Code-Problem vorliegt).
4. Führe relevante lokale Tests bzw. Build-Checks zur Verifizierung aus und fasse Ursache + Lösung knapp zusammen.`,
		fallbackDash(ctxName),
		fallbackDash(ns),
		pod,
		targetLabel,
		scopedWS.Path,
		eventsExcerpt,
		tail,
		logsExcerpt,
	)

	job, err := s.deps.Runner.Enqueue(scopedWS, prov, "k8s_debug", prompt, agentName)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleListGitHubIssues(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	limit := 20
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}

	issues, err := gitops.ListGitHubIssues(r.Context(), ws.Path, limit)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"issues": []gitops.GitHubIssue{},
			"error":  err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"issues": issues,
	})
}

func (s *Server) handleListGitHubRuns(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	limit := 15
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 {
			limit = n
		}
	}

	runs, err := gitops.ListGitHubRuns(r.Context(), ws.Path, limit)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"runs":  []gitops.GitHubRun{},
			"error": err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"runs": runs,
	})
}

func (s *Server) handleDebugGitHubRun(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	runID := strings.TrimSpace(r.PathValue("runId"))
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if runID == "" {
		writeErr(w, http.StatusBadRequest, "runId is required")
		return
	}

	var body struct {
		LayerID     string `json:"layerId"`
		UsePipeline bool   `json:"usePipeline"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	logRepoPath := ws.Path
	layerID := strings.TrimSpace(body.LayerID)
	if layerID != "" {
		if layer, found := findLayer(ws, layerID); found {
			logRepoPath = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		}
	}

	failedLog, logErr := gitops.FailedRunLog(r.Context(), logRepoPath, runID)
	if logErr != nil {
		// Fallback to workspace root if a layer path failed to locate the GitHub run.
		if logRepoPath != ws.Path {
			if rootLog, rootErr := gitops.FailedRunLog(r.Context(), ws.Path, runID); rootErr == nil {
				failedLog = rootLog
				logErr = nil
			}
		}
	}
	if logErr != nil {
		if strings.TrimSpace(failedLog) == "" {
			failedLog = fmt.Sprintf("(Fehler-Log konnte nicht direkt abgerufen werden: %s)", logErr.Error())
		}
	} else if strings.TrimSpace(failedLog) == "" {
		failedLog = "(Keine fehlgeschlagenen Step-Logs für diesen Run vorhanden.)"
	}

	prompt := fmt.Sprintf(`GitHub Actions CI-Fehler analysieren & beheben

Metadaten:
- Workspace: %s
- GitHub Actions Run-ID: %s

Fehlgeschlagenes CI-Log:
`+"```"+`
%s
`+"```"+`

Aufgabe:
1. Analysiere die genaue Ursache des fehlgeschlagenen CI-Runs (Build-, Lint-, Typ- oder Testfehler).
2. Behebe das Problem sauber im Code bzw. in der Workflow-Konfiguration.
3. Führe die betroffenen Build-/Test-/Lint-Schritte lokal aus, um den Fix zu verifizieren.
4. Fasse Ursache, geänderte Dateien und Testergebnis kurz zusammen.`,
		ws.Name,
		runID,
		failedLog,
	)

	if body.UsePipeline && len(ws.Layers) > 0 && s.deps.Pipeline != nil {
		startLayer := layerID
		if startLayer == "" {
			startLayer = ws.Layers[0].ID
		}
		run, err := s.deps.Pipeline.StartRun(ws, pipeline.StartRequest{
			StartLayer: startLayer,
			Ticket:     prompt,
			AutoRetry:  true,
		})
		if err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"run": run,
		})
		return
	}

	scopedWS := ws
	prov := ws.DefaultProvider
	agentName := "ci-fix"
	if layerID != "" {
		layer, found := findLayer(ws, layerID)
		if !found {
			writeErr(w, http.StatusNotFound, "layer not found")
			return
		}
		scopedWS.Path = resolveWorkspaceLayerPath(ws.Path, layer.Path)
		if strings.TrimSpace(layer.Provider) != "" {
			prov = layer.Provider
		}
		agentName = "ci-fix:" + layer.ID
	}

	job, err := s.deps.Runner.Enqueue(scopedWS, prov, "ci_debug", prompt, agentName)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func fallbackDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "—"
	}
	return v
}

func trimTailUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	start := len(s) - maxBytes
	for start < len(s) && !utf8.RuneStart(s[start]) {
		start++
	}
	return "... [gekürzt]\n" + s[start:]
}
