package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/dockerops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

var (
	dockerClientFactoryMu sync.RWMutex
	dockerClientFactory   = func() *dockerops.Client { return dockerops.NewClient() }
)

func getDockerClient() *dockerops.Client {
	dockerClientFactoryMu.RLock()
	fn := dockerClientFactory
	dockerClientFactoryMu.RUnlock()
	if fn == nil {
		return dockerops.NewClient()
	}
	return fn()
}

// --- Dev-Stack Process Supervisor & Local Docker Quick-Ops ---

func (s *Server) devstackManager() *devstack.Manager {
	return s.deps.DevStack
}

func isDevStackNotFound(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "not found")
}

func (s *Server) handleListServices(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr := s.devstackManager()
	if mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "devstack manager not configured")
		return
	}

	writeJSON(w, http.StatusOK, mgr.Snapshot(ws))
}

func (s *Server) handleCreateService(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr := s.devstackManager()
	if mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "devstack manager not configured")
		return
	}

	var req devstack.CreateServiceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	// Pass through all ServiceSpec fields including Wave-1 supervision options.
	rt, err := mgr.SaveCustomService(ws, devstack.CreateServiceRequest{
		ID:            req.ID,
		Name:          req.Name,
		Category:      req.Category,
		Command:       req.Command,
		WorkingDir:    req.WorkingDir,
		Port:          req.Port,
		HealthURL:     req.HealthURL,
		Env:           req.Env,
		RestartPolicy: req.RestartPolicy,
		MaxRestarts:   req.MaxRestarts,
		DependsOn:     req.DependsOn,
		Disabled:      req.Disabled,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"service": rt,
	})
}

func (s *Server) handleDeleteService(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr := s.devstackManager()
	if mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "devstack manager not configured")
		return
	}

	serviceID := strings.TrimSpace(r.PathValue("serviceId"))
	if err := mgr.DeleteCustomService(ws, serviceID); err != nil {
		if isDevStackNotFound(err) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": serviceID,
	})
}

func (s *Server) handleStartAllServices(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr := s.devstackManager()
	if mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "devstack manager not configured")
		return
	}

	writeJSON(w, http.StatusOK, mgr.StartAll(ws))
}

func (s *Server) handleStopAllServices(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr := s.devstackManager()
	if mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "devstack manager not configured")
		return
	}

	writeJSON(w, http.StatusOK, mgr.StopAll(ws))
}

func (s *Server) handleStartService(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr := s.devstackManager()
	if mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "devstack manager not configured")
		return
	}

	serviceID := strings.TrimSpace(r.PathValue("serviceId"))
	rt, err := mgr.Start(ws, serviceID)
	if err != nil {
		if isDevStackNotFound(err) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"service": rt,
	})
}

func (s *Server) handleStopService(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr := s.devstackManager()
	if mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "devstack manager not configured")
		return
	}

	serviceID := strings.TrimSpace(r.PathValue("serviceId"))
	rt, err := mgr.Stop(ws.ID, serviceID)
	if err != nil {
		if isDevStackNotFound(err) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"service": rt,
	})
}

func (s *Server) handleRestartService(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr := s.devstackManager()
	if mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "devstack manager not configured")
		return
	}

	serviceID := strings.TrimSpace(r.PathValue("serviceId"))
	rt, err := mgr.Restart(ws, serviceID)
	if err != nil {
		if isDevStackNotFound(err) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"service": rt,
	})
}

func (s *Server) handleGetServiceLogs(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr := s.devstackManager()
	if mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "devstack manager not configured")
		return
	}

	serviceID := strings.TrimSpace(r.PathValue("serviceId"))
	limit := 200
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	if limit > 2000 {
		limit = 2000
	}

	lines := mgr.Logs(ws.ID, serviceID, limit)
	if lines == nil {
		lines = []devstack.LogLine{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"serviceId": serviceID,
		"lines":     lines,
	})
}

func (s *Server) handleAIDebugService(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	mgr := s.devstackManager()
	if mgr == nil {
		writeErr(w, http.StatusServiceUnavailable, "devstack manager not configured")
		return
	}

	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner not configured")
		return
	}

	serviceID := strings.TrimSpace(r.PathValue("serviceId"))
	if serviceID == "" {
		writeErr(w, http.StatusBadRequest, "serviceId is required")
		return
	}

	var body struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Effort   string `json:"effort"`
		Note     string `json:"note"`
		Focus    string `json:"focus"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	note := strings.TrimSpace(body.Note)
	if note == "" {
		note = strings.TrimSpace(body.Focus)
	}

	snap := mgr.Snapshot(ws)
	var target *devstack.ServiceRuntime
	for i := range snap.Services {
		if snap.Services[i].Spec.ID == serviceID {
			target = &snap.Services[i]
			break
		}
	}
	if target == nil {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("service %q not found", serviceID))
		return
	}

	errLogs := mgr.RecentErrorLogs(ws.ID, serviceID, 80)
	if len(errLogs) == 0 {
		errLogs = mgr.Logs(ws.ID, serviceID, 80)
	}

	prompt := buildServiceDebugPrompt(ws, *target, errLogs, note)

	prov := strings.TrimSpace(body.Provider)
	if prov == "" {
		prov = strings.TrimSpace(ws.DefaultProvider)
	}
	if prov == "" {
		prov = strings.TrimSpace(s.deps.Store.Snapshot().DefaultProvider)
	}
	model := strings.TrimSpace(body.Model)
	effort := strings.TrimSpace(body.Effort)
	if prov == "antigravity" && model == "" {
		model = "gemini-4-neon"
		if effort == "" {
			effort = "high"
		}
	}

	job, err := s.deps.Runner.EnqueueWithOptions(ws, runner.EnqueueOptions{
		Provider:    prov,
		Model:       model,
		Effort:      effort,
		Mode:        "ci_debug",
		Prompt:      prompt,
		AgentName:   "service-debugger",
		TaskSummary: "Service-Debug: " + target.Spec.Name,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func buildServiceDebugPrompt(ws config.Workspace, rt devstack.ServiceRuntime, logs []devstack.LogLine, note string) string {
	var b strings.Builder
	b.WriteString("Du bist der autonome Service-Debugger für den lokalen Dev-Stack von Zenit Ops.\n\n")
	b.WriteString("## Betroffener Service\n")
	fmt.Fprintf(&b, "- Workspace: %s (%s)\n", ws.Name, ws.Path)
	fmt.Fprintf(&b, "- Service: %s (ID: %s, Kategorie: %s)\n", rt.Spec.Name, rt.Spec.ID, rt.Spec.Category)
	fmt.Fprintf(&b, "- Befehl: `%s`\n", rt.Spec.Command)
	fmt.Fprintf(&b, "- Arbeitsverzeichnis: `%s`\n", rt.Spec.WorkingDir)
	if rt.Spec.Port > 0 {
		fmt.Fprintf(&b, "- Port: %d (InUse: %t, Konflikt: %t)\n", rt.Spec.Port, rt.PortInUse, rt.PortConflict)
	}
	if rt.Spec.HealthURL != "" {
		fmt.Fprintf(&b, "- Health-URL: %s (HealthOK: %t)\n", rt.Spec.HealthURL, rt.HealthOK)
	}
	fmt.Fprintf(&b, "- Status: %s (Exit-Code: %d, Fehler: %d, Warnungen: %d)\n", rt.Status, rt.ExitCode, rt.ErrorCount, rt.WarnCount)
	if strings.TrimSpace(rt.LastError) != "" {
		fmt.Fprintf(&b, "- Letzter Fehler: %s\n", strings.TrimSpace(rt.LastError))
	}
	if strings.TrimSpace(note) != "" {
		fmt.Fprintf(&b, "\n## Zusatzhinweis\n%s\n", strings.TrimSpace(note))
	}

	b.WriteString("\n## Aktuelle Fehler- & Service-Logs\n```text\n")
	if len(logs) == 0 {
		b.WriteString("(Keine aktuellen Logzeilen vorhanden — reproduziere das Problem direkt über den Service-Befehl.)\n")
	} else {
		written := 0
		for _, line := range logs {
			entry := fmt.Sprintf("[%s] [%s/%s] %s\n",
				line.Timestamp.UTC().Format("15:04:05"),
				line.Stream,
				line.Level,
				line.Text,
			)
			if written+len(entry) > maxPromptLogsBytes {
				b.WriteString("... (Logs gekürzt)\n")
				break
			}
			b.WriteString(entry)
			written += len(entry)
		}
	}
	b.WriteString("```\n\n")

	b.WriteString("## Auftrag & Leitplanken\n")
	b.WriteString("1. Prüfe zuerst `.zenit-graph/GRAPH_REPORT.md` (falls vorhanden), um relevante Dateien, Abhängigkeiten und Architektur-Kontext schnell zu lokalisieren.\n")
	b.WriteString("2. Bearbeite oder lösche NIEMALS geschützte Pfade (`.git/`, `.env`, `.access_token`, private Schlüssel).\n")
	b.WriteString("3. Analysiere die echte Grundursache (Root Cause) des Service-Fehlers — keine oberflächlichen Workarounds.\n")
	b.WriteString("4. Behebe die Ursache sauber im Code bzw. in der Projektkonfiguration.\n")
	b.WriteString("5. Verifiziere den Fix mit einem passenden Build/Test oder einem kontrollierten Start-/Health-Check des Services und fasse Ursache, Änderung und Verifikation knapp auf Deutsch zusammen.\n")

	return b.String()
}

// --- Local Docker Quick-Ops ---

func (s *Server) handleDockerOverview(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	client := getDockerClient()
	overview := client.Overview(r.Context(), ws)
	writeJSON(w, http.StatusOK, overview)
}

func (s *Server) handleDockerContainerAction(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.deps.Store.GetWorkspace(r.PathValue("id")); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	containerID := strings.TrimSpace(r.PathValue("containerId"))
	action := strings.TrimSpace(r.PathValue("action"))

	client := getDockerClient()
	if strings.EqualFold(action, "rm") {
		var body struct {
			Force bool `json:"force"`
		}
		if err := decodeOptionalJSON(r, &body); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid json payload")
			return
		}
		force := body.Force || parseDevOpsBoolQuery(r.URL.Query().Get("force"))
		res, err := client.RemoveContainer(r.Context(), containerID, force)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"error":  err.Error(),
				"result": res,
			})
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	}

	res, err := client.ContainerAction(r.Context(), containerID, action)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  err.Error(),
			"result": res,
		})
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDockerContainerExec(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.deps.Store.GetWorkspace(r.PathValue("id")); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	containerID := strings.TrimSpace(r.PathValue("containerId"))
	if containerID == "" {
		writeErr(w, http.StatusBadRequest, "containerId is required")
		return
	}

	var body struct {
		Command []string `json:"command"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if len(body.Command) == 0 {
		writeErr(w, http.StatusBadRequest, "command is required")
		return
	}

	client := getDockerClient()
	res, err := client.ExecContainer(r.Context(), containerID, body.Command)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  err.Error(),
			"result": res,
		})
		return
	}

	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleDockerContainerInspect(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.deps.Store.GetWorkspace(r.PathValue("id")); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	containerID := strings.TrimSpace(r.PathValue("containerId"))
	if containerID == "" {
		writeErr(w, http.StatusBadRequest, "containerId is required")
		return
	}

	client := getDockerClient()
	info, err := client.InspectContainer(r.Context(), containerID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleDockerContainerStats(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.deps.Store.GetWorkspace(r.PathValue("id")); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	containerID := strings.TrimSpace(r.PathValue("containerId"))
	if containerID == "" {
		writeErr(w, http.StatusBadRequest, "containerId is required")
		return
	}

	client := getDockerClient()
	stats, err := client.ContainerStats(r.Context(), containerID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, stats)
}

func (s *Server) handleDockerContainerLogs(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.deps.Store.GetWorkspace(r.PathValue("id")); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	containerID := strings.TrimSpace(r.PathValue("containerId"))
	tail := 120
	if raw := strings.TrimSpace(r.URL.Query().Get("tail")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			tail = parsed
		}
	}

	client := getDockerClient()
	logs, err := client.ContainerLogs(r.Context(), containerID, tail)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"containerId": containerID,
		"logs":        logs,
	})
}

func (s *Server) handleDockerComposeAction(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		FilePath string `json:"filePath"`
		Action   string `json:"action"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	filePath := strings.TrimSpace(body.FilePath)
	action := strings.ToLower(strings.TrimSpace(body.Action))
	if filePath == "" || action == "" {
		writeErr(w, http.StatusBadRequest, "filePath and action are required")
		return
	}

	client := getDockerClient()
	res, err := client.ComposeAction(r.Context(), ws, filePath, action)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error":  err.Error(),
			"result": res,
		})
		return
	}

	writeJSON(w, http.StatusOK, res)
}
