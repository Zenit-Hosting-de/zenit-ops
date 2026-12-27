package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

func (s *Server) handleWorkspaceForgePipelines(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceForgeTarget(w, r)
	if !ok {
		return
	}
	limit := parseForgeIntQuery(r.URL.Query().Get("limit"), 15, 100)

	pipelines, err := target.client.ListPipelines(r.Context(), target.detected.FullPath, limit)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if pipelines == nil {
		pipelines = []gitforge.CIPipeline{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"repo":      target.detected,
		"pipelines": pipelines,
	})
}

func (s *Server) handleWorkspaceForgePipelineLogs(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceForgeTarget(w, r)
	if !ok {
		return
	}
	pid := strings.TrimSpace(r.PathValue("pipelineId"))
	if pid == "" {
		writeErr(w, http.StatusBadRequest, "pipelineId is required")
		return
	}

	logText, err := target.client.GetPipelineFailedLog(r.Context(), target.detected.FullPath, pid)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"repo":       target.detected,
		"pipelineId": pid,
		"log":        logText,
	})
}

func (s *Server) handleWorkspaceForgePipelineRetry(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	pid := strings.TrimSpace(r.PathValue("pipelineId"))
	if pid == "" {
		writeErr(w, http.StatusBadRequest, "pipelineId is required")
		return
	}
	var body struct {
		LayerID    string `json:"layerId"`
		InstanceID string `json:"instanceId"`
		Repo       string `json:"repo"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	if err := target.client.RetryPipeline(r.Context(), target.detected.FullPath, pid); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"retried": true,
	})
}

func (s *Server) handleWorkspaceForgeJobLog(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	jobID := strings.TrimSpace(r.PathValue("jobId"))
	if jobID == "" {
		writeErr(w, http.StatusBadRequest, "jobId is required")
		return
	}
	target, ok := s.resolveWorkspaceForgeTarget(w, r)
	if !ok {
		return
	}

	jobLog, err := target.client.GetPipelineJobLog(r.Context(), target.detected.FullPath, jobID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Repo gitforge.DetectedForgeRepo `json:"repo"`
		gitforge.CIJobLog
	}{
		Repo:     target.detected,
		CIJobLog: jobLog,
	})
}

func (s *Server) handleWorkspaceForgeCancelPipeline(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	pid := strings.TrimSpace(r.PathValue("pipelineId"))
	if pid == "" {
		writeErr(w, http.StatusBadRequest, "pipelineId is required")
		return
	}
	var body struct {
		LayerID    string `json:"layerId"`
		InstanceID string `json:"instanceId"`
		Repo       string `json:"repo"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	if err := target.client.CancelPipeline(r.Context(), target.detected.FullPath, pid); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"canceled":   true,
		"pipelineId": pid,
		"repo":       target.detected,
	})
}

func (s *Server) handleWorkspaceForgeDebugPipeline(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner service not available")
		return
	}
	pid := strings.TrimSpace(r.PathValue("pipelineId"))
	if pid == "" {
		writeErr(w, http.StatusBadRequest, "pipelineId is required")
		return
	}

	var body struct {
		LayerID    string `json:"layerId"`
		InstanceID string `json:"instanceId"`
		Repo       string `json:"repo"`
		Provider   string `json:"provider"`
		Model      string `json:"model"`
		Effort     string `json:"effort"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	failedLog, logErr := target.client.GetPipelineFailedLog(r.Context(), target.detected.FullPath, pid)
	if logErr != nil {
		if strings.TrimSpace(failedLog) == "" {
			failedLog = fmt.Sprintf("(Fehler-Log konnte nicht direkt abgerufen werden: %s)", logErr.Error())
		}
	} else if strings.TrimSpace(failedLog) == "" {
		failedLog = "(Keine fehlgeschlagenen Job-Logs für diese Pipeline vorhanden.)"
	}
	logExcerpt := trimTailUTF8(strings.TrimSpace(failedLog), maxPromptLogsBytes)

	providerLabel := "Git Forge CI"
	switch target.detected.Provider {
	case gitforge.ProviderGitHub:
		providerLabel = "GitHub Actions"
	case gitforge.ProviderGitLab:
		providerLabel = "GitLab CI"
	}

	targetLabel := target.ws.Name
	if target.layer != nil {
		targetLabel = fmt.Sprintf("%s / %s", target.ws.Name, target.layer.Name)
	}

	prompt := fmt.Sprintf(`%s CI-Fehler analysieren & beheben

Metadaten:
- Provider: %s (%s)
- Instanz: %s (%s)
- Repository: %s
- Pipeline / Run-ID: %s
- Workspace: %s (%s)

Fehlgeschlagenes CI-Log:
`+"```"+`
%s
`+"```"+`

Aufgabe:
1. Analysiere die genaue Ursache des fehlgeschlagenen CI-Laufs (Build-, Lint-, Typ-, Konfigurations- oder Testfehler).
2. Behebe das Problem sauber im Code bzw. in der CI/Pipeline-Konfiguration.
3. Führe die betroffenen Build-/Test-/Lint-Schritte lokal aus, um den Fix zu verifizieren.
4. Fasse Ursache, geänderte Dateien und Testergebnis kurz zusammen.`,
		providerLabel,
		providerLabel,
		fallbackDash(string(target.detected.Provider)),
		fallbackDash(target.detected.InstanceName),
		fallbackDash(target.detected.BaseURL),
		target.detected.FullPath,
		pid,
		targetLabel,
		target.repoPath,
		logExcerpt,
	)

	scopedWS := target.ws
	scopedWS.Path = target.repoPath

	prov := strings.TrimSpace(body.Provider)
	if prov == "" && target.layer != nil && strings.TrimSpace(target.layer.Provider) != "" {
		prov = strings.TrimSpace(target.layer.Provider)
	}
	if prov == "" {
		prov = target.ws.DefaultProvider
	}

	agentName := "ci-fix"
	layerID := ""
	if target.layer != nil {
		layerID = target.layer.ID
		agentName = "ci-fix:" + target.layer.ID
	}

	job, err := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    prov,
		Model:       strings.TrimSpace(body.Model),
		Effort:      strings.TrimSpace(body.Effort),
		Mode:        "ci_debug",
		Prompt:      prompt,
		AgentName:   agentName,
		LayerID:     layerID,
		TaskSummary: fmt.Sprintf("CI-Debug %s #%s (%s)", target.detected.FullPath, pid, target.detected.Provider),
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":        job,
		"pipelineId": pid,
		"repo":       target.detected,
		"runtime":    s.deps.Runner.State(target.ws.ID),
	})
}

func (s *Server) handleWorkspaceForgeReleases(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceForgeTarget(w, r)
	if !ok {
		return
	}
	limit := parseForgeIntQuery(r.URL.Query().Get("limit"), 15, 100)

	rels, err := target.client.ListReleases(r.Context(), target.detected.FullPath, limit)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if rels == nil {
		rels = []gitforge.Release{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"repo":     target.detected,
		"releases": rels,
	})
}

func (s *Server) handleWorkspaceForgeCreateRelease(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var body struct {
		LayerID    string `json:"layerId"`
		InstanceID string `json:"instanceId"`
		Repo       string `json:"repo"`
		TagName    string `json:"tagName"`
		TargetRef  string `json:"targetRef"`
		Name       string `json:"name"`
		Body       string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(body.TagName) == "" {
		writeErr(w, http.StatusBadRequest, "tagName is required")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	rel, err := target.client.CreateRelease(r.Context(), target.detected.FullPath, gitforge.CreateReleaseRequest{
		TagName:    strings.TrimSpace(body.TagName),
		TargetRef:  strings.TrimSpace(body.TargetRef),
		Name:       strings.TrimSpace(body.Name),
		Body:       body.Body,
		Draft:      body.Draft,
		Prerelease: body.Prerelease,
	})
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"release": rel,
		"repo":    target.detected,
	})
}
