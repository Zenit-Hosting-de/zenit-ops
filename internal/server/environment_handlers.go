package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/environments"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/k8s"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

func (s *Server) requireEnvironmentWorkspace(w http.ResponseWriter, r *http.Request) (config.Workspace, bool) {
	if s.deps.Environments == nil {
		writeErr(w, http.StatusServiceUnavailable, "environments store not configured")
		return config.Workspace{}, false
	}
	if s.deps.Store == nil {
		writeErr(w, http.StatusServiceUnavailable, "workspace store not configured")
		return config.Workspace{}, false
	}
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return config.Workspace{}, false
	}
	return ws, true
}

func (s *Server) handleListEnvironments(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	raw := s.deps.Environments.List(ws.ID)
	redacted := make([]environments.Environment, 0, len(raw))
	for _, env := range raw {
		redacted = append(redacted, env.Redacted())
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"environments": redacted,
	})
}

func (s *Server) handleCreateEnvironment(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	var body environments.Environment
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	created, err := s.deps.Environments.Create(ws.ID, body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created.Redacted())
}

func (s *Server) handleCreateEnvironmentPreset(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	var body struct {
		ProjectName   string `json:"projectName"`
		ProdNamespace string `json:"prodNamespace"`
		DevNamespace  string `json:"devNamespace"`
		ProdURL       string `json:"prodUrl"`
		DevURL        string `json:"devUrl"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	projectName := strings.TrimSpace(body.ProjectName)
	if projectName == "" {
		projectName = strings.TrimSpace(ws.Name)
	}
	prodNS := strings.TrimSpace(body.ProdNamespace)
	if prodNS == "" {
		prodNS = "prod"
	}
	devNS := strings.TrimSpace(body.DevNamespace)
	if devNS == "" {
		devNS = "dev"
	}

	presets := environments.BuildProdDevPreset(ws.ID, projectName, prodNS, devNS, body.ProdURL, body.DevURL)
	existing := s.deps.Environments.List(ws.ID)
	existingSlugs := make(map[string]bool, len(existing))
	for _, e := range existing {
		existingSlugs[strings.ToLower(strings.TrimSpace(e.Slug))] = true
	}

	createdRedacted := make([]environments.Environment, 0, len(presets))
	for _, candidate := range presets {
		slugKey := strings.ToLower(strings.TrimSpace(candidate.Slug))
		if existingSlugs[slugKey] {
			continue
		}
		created, err := s.deps.Environments.Create(ws.ID, candidate)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		existingSlugs[strings.ToLower(strings.TrimSpace(created.Slug))] = true
		createdRedacted = append(createdRedacted, created.Redacted())
	}

	writeJSON(w, http.StatusCreated, map[string]any{
		"environments": createdRedacted,
	})
}

func (s *Server) handleUpdateEnvironment(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	var body environments.Environment
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	updated, err := s.deps.Environments.Update(ws.ID, envID, body)
	if err != nil {
		if errors.Is(err, environments.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated.Redacted())
}

func (s *Server) handleDeleteEnvironment(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	if err := s.deps.Environments.Delete(ws.ID, envID); err != nil {
		if errors.Is(err, environments.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": envID,
	})
}

func (s *Server) handleEnvironmentK8s(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	env, found := s.deps.Environments.Get(ws.ID, envID)
	if !found {
		writeErr(w, http.StatusNotFound, "environment not found")
		return
	}

	pods := []k8s.PodInfo{}
	deployments := []k8s.DeploymentInfo{}
	services := []k8s.ServiceInfo{}
	ingresses := []k8s.IngressInfo{}
	var errParts []string

	k8sSvc := s.k8sForSSHHost(env.Database.SSHHostID)
	if k8sSvc == nil {
		errParts = append(errParts, "kubernetes service not configured")
	} else {
		pList, err := k8sSvc.Pods(r.Context(), env.KubeContext, env.KubeNamespace)
		if err != nil {
			errParts = append(errParts, err.Error())
		} else if pList != nil {
			pods = pList
		}

		if op, ok := k8sSvc.(k8sWorkloadLister); ok {
			wl, err := op.ListWorkloads(r.Context(), env.KubeNamespace)
			if err != nil {
				errParts = append(errParts, err.Error())
			} else {
				if wl.Deployments != nil {
					deployments = wl.Deployments
				}
				if wl.Services != nil {
					services = wl.Services
				}
				if wl.Ingresses != nil {
					ingresses = wl.Ingresses
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"namespace":   env.KubeNamespace,
		"kubeContext": env.KubeContext,
		"pods":        pods,
		"deployments": deployments,
		"services":    services,
		"ingresses":   ingresses,
		"error":       strings.Join(errParts, "; "),
	})
}

func mapKnowledgeCategoryToMemoryType(category string) memory.EntryType {
	switch strings.ToLower(strings.TrimSpace(category)) {
	case "incident":
		return memory.TypeGotcha
	case "testing":
		return memory.TypeConvention
	case "architecture":
		return memory.TypeADR
	default:
		return memory.TypeInfra
	}
}

func (s *Server) handleAddEnvironmentKnowledge(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	env, found := s.deps.Environments.Get(ws.ID, envID)
	if !found {
		writeErr(w, http.StatusNotFound, "environment not found")
		return
	}

	var body struct {
		Category string   `json:"category"`
		Title    string   `json:"title"`
		Content  string   `json:"content"`
		Tags     []string `json:"tags"`
		Source   string   `json:"source"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	added, err := s.deps.Environments.AddKnowledge(ws.ID, env.ID, environments.KnowledgeEntry{
		Category: body.Category,
		Title:    body.Title,
		Content:  body.Content,
		Tags:     body.Tags,
		Source:   body.Source,
	})
	if err != nil {
		if errors.Is(err, environments.ErrNotFound) {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	// Best-effort sync to workspace Long-Term Memory (LTM).
	if s.deps.Memory != nil {
		tags := []string{"env:" + env.Slug, added.Category}
		seen := map[string]bool{
			"env:" + env.Slug: true,
			added.Category:    true,
		}
		for _, t := range added.Tags {
			t = strings.TrimSpace(t)
			if t != "" && !seen[t] {
				seen[t] = true
				tags = append(tags, t)
			}
		}
		_, _ = s.deps.Memory.Create(ws.ID, memory.Entry{
			Type:    mapKnowledgeCategoryToMemoryType(added.Category),
			Title:   fmt.Sprintf("[%s] %s", env.Slug, added.Title),
			Content: added.Content,
			Tags:    tags,
			Source:  "env:" + env.Slug,
		})
		if strings.TrimSpace(ws.Path) != "" {
			_ = s.deps.Memory.SyncToMarkdown(ws.ID, ws.Path)
		}
	}

	updated, _ := s.deps.Environments.Get(ws.ID, env.ID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"entry":       added,
		"environment": updated.Redacted(),
	})
}

func (s *Server) handleDeleteEnvironmentKnowledge(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	entryID := strings.TrimSpace(r.PathValue("entryId"))
	if err := s.deps.Environments.DeleteKnowledge(ws.ID, envID, entryID); err != nil {
		if errors.Is(err, environments.ErrNotFound) || strings.Contains(strings.ToLower(err.Error()), "not found") {
			writeErr(w, http.StatusNotFound, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": entryID,
	})
}

func (s *Server) handleEnvironmentDBTest(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	env, found := s.deps.Environments.Get(ws.ID, envID)
	if !found {
		writeErr(w, http.StatusNotFound, "environment not found")
		return
	}
	res := environments.TestPostgresConnection(r.Context(), env, s.deps.SSH)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleEnvironmentDBTables(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	env, found := s.deps.Environments.Get(ws.ID, envID)
	if !found {
		writeErr(w, http.StatusNotFound, "environment not found")
		return
	}
	tables, res := environments.ListPostgresTables(r.Context(), env, s.deps.SSH)
	if tables == nil {
		tables = []environments.DBTableInfo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"tables":     tables,
		"accessPath": res.AccessPath,
		"error":      res.Error,
	})
}

func (s *Server) handleEnvironmentDBQuery(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	env, found := s.deps.Environments.Get(ws.ID, envID)
	if !found {
		writeErr(w, http.StatusNotFound, "environment not found")
		return
	}

	var body struct {
		Query   string `json:"query"`
		MaxRows int    `json:"maxRows"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	query := strings.TrimSpace(body.Query)
	if query == "" {
		writeJSON(w, http.StatusBadRequest, environments.DBQueryResult{
			OK:    false,
			Error: "query is required",
		})
		return
	}

	readOnly := env.Database.ReadOnly || env.Kind == environments.KindProd
	if err := environments.ValidateSQLSafety(query, readOnly); err != nil {
		writeJSON(w, http.StatusBadRequest, environments.DBQueryResult{
			OK:    false,
			Error: err.Error(),
		})
		return
	}

	res := environments.RunPostgresQuery(r.Context(), env, s.deps.SSH, query, body.MaxRows)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleEnvironmentBrowserTest(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requireEnvironmentWorkspace(w, r)
	if !ok {
		return
	}
	envID := strings.TrimSpace(r.PathValue("envId"))
	env, found := s.deps.Environments.Get(ws.ID, envID)
	if !found {
		writeErr(w, http.StatusNotFound, "environment not found")
		return
	}

	var body struct {
		Mode         string `json:"mode"`
		URL          string `json:"url"`
		CredentialID string `json:"credentialId"`
		Instructions string `json:"instructions"`
		Provider     string `json:"provider"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	targetURL := strings.TrimSpace(body.URL)
	if targetURL == "" {
		targetURL = strings.TrimSpace(env.BaseURL)
	}
	if targetURL == "" {
		writeErr(w, http.StatusBadRequest, "url is required (set body.url or environment baseUrl)")
		return
	}

	mode := strings.ToLower(strings.TrimSpace(body.Mode))
	if mode == "" {
		mode = "ai_qa"
	}

	switch mode {
	case "audit":
		if s.deps.Browser == nil {
			writeErr(w, http.StatusServiceUnavailable, "browser service not configured")
			return
		}
		if err := s.validateSSRFTargetURL(r, targetURL); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if !s.deps.Browser.Status().Available {
			writeErr(w, http.StatusServiceUnavailable, "no Chrome/Chromium/Edge browser binary available")
			return
		}
		report, err := s.deps.Browser.AuditPage(r.Context(), targetURL)
		if err != nil {
			if isBrowserUnavailableErr(err) {
				writeErr(w, http.StatusServiceUnavailable, err.Error())
				return
			}
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"mode":        "audit",
			"status":      "completed",
			"auditReport": report,
			"message":     fmt.Sprintf("Browser-Audit für %s abgeschlossen (Score: %d/100, Grade %s).", targetURL, report.OverallScore, report.Grade),
		})

	case "ai_qa":
		if s.deps.Runner == nil {
			writeErr(w, http.StatusServiceUnavailable, "runner not configured")
			return
		}

		var selectedCred *environments.Credential
		credID := strings.TrimSpace(body.CredentialID)
		if credID != "" {
			for i := range env.Credentials {
				if env.Credentials[i].ID == credID {
					c := env.Credentials[i].Redacted()
					selectedCred = &c
					break
				}
			}
		}

		var prompt strings.Builder
		prompt.WriteString("Du bist ein autonomer Browser-QA-Agent in Zenit Ops.\n")
		fmt.Fprintf(&prompt, "Workspace: %s (%s)\n", ws.Name, ws.ID)
		fmt.Fprintf(&prompt, "Ziel-URL: %s\n\n", targetURL)
		prompt.WriteString(environments.BuildAgentContextBlock(env, false))
		prompt.WriteString("\n")

		if selectedCred != nil {
			prompt.WriteString("## Ausgewählte Test-Credentials (Passwort maskiert)\n")
			fmt.Fprintf(&prompt, "- **Label:** %s", selectedCred.Label)
			if selectedCred.Role != "" {
				fmt.Fprintf(&prompt, " (Role: %s)", selectedCred.Role)
			}
			prompt.WriteString("\n")
			if selectedCred.Username != "" {
				fmt.Fprintf(&prompt, "- **Username:** `%s`\n", selectedCred.Username)
			}
			if selectedCred.LoginURL != "" {
				fmt.Fprintf(&prompt, "- **Login URL:** %s\n", selectedCred.LoginURL)
			}
			if selectedCred.Context != "" {
				fmt.Fprintf(&prompt, "- **Hinweis:** %s\n", selectedCred.Context)
			}
			fmt.Fprintf(&prompt, "- **Credential-Referenz:** Environment `%s` (ID `%s`, Passwort im lokalen Environment-Store hinterlegt — niemals im Klartext loggen).\n\n", env.Slug, selectedCred.ID)
		}

		if instr := strings.TrimSpace(body.Instructions); instr != "" {
			prompt.WriteString("## Test-Anweisungen\n")
			prompt.WriteString(instr)
			prompt.WriteString("\n\n")
		}

		prompt.WriteString("## Ablauf & Wissens-Persistenz\n")
		prompt.WriteString("1. Navigiere zur Ziel-URL, prüfe Rendering, Konsolen- & Netzwerkfehler, zentrale Flows und ggf. Login/Auth.\n")
		prompt.WriteString("2. Wenn du neue Besonderheiten, Auth-Eigenheiten, bekannte Fehler oder wichtige Selektoren/Routen entdeckst, speichere sie über das MCP-Tool `zenit_env_knowledge` ")
		fmt.Fprintf(&prompt, "(workspaceId: `%s`, environment: `%s`, source: `browser`).\n", ws.ID, env.Slug)
		prompt.WriteString("3. Fasse Befunde, Reproduktionsschritte und Empfehlungen strukturiert zusammen.\n")

		prov := strings.TrimSpace(body.Provider)
		if prov == "" {
			prov = ws.DefaultProvider
		}
		if prov == "" {
			prov = s.deps.Store.Snapshot().DefaultProvider
		}

		job, err := s.deps.Runner.EnqueueWithOptions(ws, runner.EnqueueOptions{
			Provider:    prov,
			Mode:        "env_browser_qa",
			Prompt:      prompt.String(),
			AgentName:   "master->browser-qa",
			TaskSummary: fmt.Sprintf("Env Browser-QA (%s): %s", env.Slug, targetURL),
		})
		if err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}

		writeJSON(w, http.StatusAccepted, map[string]any{
			"mode":    "ai_qa",
			"status":  "queued",
			"jobId":   job.ID,
			"message": fmt.Sprintf("AI Browser-QA Job %s für %s (%s) gestartet.", job.ID, env.Name, targetURL),
		})

	default:
		writeErr(w, http.StatusBadRequest, fmt.Sprintf("unsupported browser test mode %q (expected 'audit' or 'ai_qa')", mode))
	}
}
