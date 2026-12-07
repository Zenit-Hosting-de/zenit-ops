package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
)

const forgeToolCategory = "GitHub & GitLab"

// flexibleString decodes either a JSON string or a JSON number (e.g. pipelineId: 101 or "101").
type flexibleString string

func (f *flexibleString) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*f = ""
		return nil
	}
	var s string
	if err := json.Unmarshal(trimmed, &s); err == nil {
		*f = flexibleString(s)
		return nil
	}
	var num json.Number
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&num); err == nil {
		*f = flexibleString(num.String())
		return nil
	}
	return fmt.Errorf("erwartet String oder Zahl, erhalten: %s", string(trimmed))
}

func forgeTools() []toolDefinition {
	return []toolDefinition{
		{
			Info: ToolInfo{
				Name:        "zenit_forge_instances",
				Category:    forgeToolCategory,
				Description: "Listet alle konfigurierten GitHub-, GitHub-Enterprise-, GitLab- und selbstgehosteten GitLab-Instanzen (mit maskierten Tokens) auf, erkennt automatisch den Git-Forge des aktuellen Workspaces und kann optional einen Live-Verbindungstest ausführen.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler Repository- oder Workspace-Pfad für die automatische Forge-Erkennung (Standard: aktiver Workspace).",
					},
					"testInstanceId": map[string]any{
						"type":        "string",
						"description": "Optionale Instanz-ID, für die zusätzlich ein Live-Verbindungs- und Authentifizierungstest ausgeführt wird.",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_forge_issues",
				Category:    forgeToolCategory,
				Description: "Listet, erstellt, kommentiert oder ändert den Status (open/closed) von GitHub Issues oder GitLab Issues (inkl. GitHub Enterprise und selbstgehostetem GitLab).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "Auszuführende Aktion: list, create, comment oder state.",
						"enum":        []string{"list", "create", "comment", "state"},
					},
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Repository-Pfad für automatische Forge-Erkennung (Standard: aktiver Workspace).",
					},
					"instanceId": map[string]any{
						"type":        "string",
						"description": "Optionale Instanz-ID aus zenit_forge_instances (überschreibt die automatische Erkennung).",
					},
					"repo": map[string]any{
						"type":        "string",
						"description": "Optionaler Repository-Pfad auf dem Forge (z. B. 'owner/repo' oder 'group/subgroup/repo').",
					},
					"state": map[string]any{
						"type":        "string",
						"description": "Status-Filter für action='list' (open, closed, all) oder Ziel-Status für action='state' (open, closed).",
						"enum":        []string{"open", "closed", "all"},
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Optionale maximale Anzahl zurückgegebener Issues bei action='list'.",
					},
					"title": map[string]any{
						"type":        "string",
						"description": "Titel des neuen Issues (erforderlich für action='create').",
					},
					"body": map[string]any{
						"type":        "string",
						"description": "Beschreibung des Issues (action='create') oder Kommentartext (erforderlich für action='comment').",
					},
					"labels": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optionale Labels für action='create'.",
					},
					"number": map[string]any{
						"type":        "integer",
						"description": "Issue-Nummer / GitLab-IID (erforderlich für action='comment' und action='state').",
					},
				},
				"required": []string{"action"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_forge_prs",
				Category:    forgeToolCategory,
				Description: "Listet, inspiziert (detail/files/comments), reviewt, erstellt, mergt oder kommentiert GitHub Pull Requests oder GitLab Merge Requests (inkl. selbstgehosteter Instanzen).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "Auszuführende Aktion: list, detail, files, comments, review, create, merge oder comment.",
						"enum":        []string{"list", "detail", "files", "comments", "review", "create", "merge", "comment"},
					},
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Repository-Pfad für automatische Forge-Erkennung (Standard: aktiver Workspace).",
					},
					"instanceId": map[string]any{
						"type":        "string",
						"description": "Optionale Instanz-ID aus zenit_forge_instances.",
					},
					"repo": map[string]any{
						"type":        "string",
						"description": "Optionaler Repository-Pfad auf dem Forge (z. B. 'owner/repo' oder 'group/subgroup/repo').",
					},
					"state": map[string]any{
						"type":        "string",
						"description": "Optionaler Status-Filter für action='list': open, closed, merged oder all (Standard: open).",
						"enum":        []string{"open", "closed", "merged", "all"},
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Optionale maximale Anzahl zurückgegebener Pull/Merge Requests bei action='list'.",
					},
					"title": map[string]any{
						"type":        "string",
						"description": "Titel des Pull/Merge Requests (erforderlich für action='create').",
					},
					"body": map[string]any{
						"type":        "string",
						"description": "Beschreibung (action='create'), Review-Kommentar (action='review') oder Kommentartext (erforderlich für action='comment').",
					},
					"sourceBranch": map[string]any{
						"type":        "string",
						"description": "Quell-Branch / Head-Branch (erforderlich für action='create').",
					},
					"targetBranch": map[string]any{
						"type":        "string",
						"description": "Optionaler Ziel-Branch / Base-Branch für action='create' (Standard: Default-Branch des Repos).",
					},
					"draft": map[string]any{
						"type":        "boolean",
						"description": "Optional: true erstellt den Pull/Merge Request als Entwurf (Draft).",
					},
					"number": map[string]any{
						"type":        "integer",
						"description": "PR-Nummer / MR-IID (erforderlich für detail, files, comments, review, merge, comment).",
					},
					"method": map[string]any{
						"type":        "string",
						"description": "Optionale Merge-Methode für action='merge': merge, squash oder rebase.",
						"enum":        []string{"merge", "squash", "rebase"},
					},
					"event": map[string]any{
						"type":        "string",
						"description": "Review-Entscheidung für action='review': APPROVE, REQUEST_CHANGES oder COMMENT.",
						"enum":        []string{"APPROVE", "REQUEST_CHANGES", "COMMENT"},
					},
					"comments": map[string]any{
						"type":        "array",
						"description": "Optionale Inline-Kommentare für action='review' ({path, line, side, body}).",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"path": map[string]any{"type": "string"},
								"line": map[string]any{"type": "integer"},
								"side": map[string]any{"type": "string", "enum": []string{"LEFT", "RIGHT"}},
								"body": map[string]any{"type": "string"},
							},
							"required": []string{"path", "line", "body"},
						},
					},
				},
				"required": []string{"action"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_forge_pipelines",
				Category:    forgeToolCategory,
				Description: "Listet GitHub Actions Workflow-Runs oder GitLab CI Pipelines, ruft Fehler-/Job-Logs ab, startet Pipelines neu oder bricht laufende Pipelines ab.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "Auszuführende Aktion: list, logs, job_log, retry oder cancel.",
						"enum":        []string{"list", "logs", "job_log", "retry", "cancel"},
					},
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Repository-Pfad für automatische Forge-Erkennung (Standard: aktiver Workspace).",
					},
					"instanceId": map[string]any{
						"type":        "string",
						"description": "Optionale Instanz-ID aus zenit_forge_instances.",
					},
					"repo": map[string]any{
						"type":        "string",
						"description": "Optionaler Repository-Pfad auf dem Forge (z. B. 'owner/repo' oder 'group/subgroup/repo').",
					},
					"pipelineId": map[string]any{
						"type":        "string",
						"description": "ID des Workflow-Runs oder der GitLab-Pipeline (erforderlich für action='logs', 'retry' und 'cancel').",
					},
					"jobId": map[string]any{
						"type":        "string",
						"description": "ID eines einzelnen CI-Jobs (erforderlich für action='job_log').",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Optionale maximale Anzahl zurückgegebener Pipelines bei action='list'.",
					},
				},
				"required": []string{"action"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_forge_releases",
				Category:    forgeToolCategory,
				Description: "Listet bestehende GitHub Releases oder GitLab Releases oder erstellt ein neues Release inkl. Tag und Release-Notes.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "Auszuführende Aktion: list oder create.",
						"enum":        []string{"list", "create"},
					},
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Repository-Pfad für automatische Forge-Erkennung (Standard: aktiver Workspace).",
					},
					"instanceId": map[string]any{
						"type":        "string",
						"description": "Optionale Instanz-ID aus zenit_forge_instances.",
					},
					"repo": map[string]any{
						"type":        "string",
						"description": "Optionaler Repository-Pfad auf dem Forge (z. B. 'owner/repo' oder 'group/subgroup/repo').",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Optionale maximale Anzahl zurückgegebener Releases bei action='list'.",
					},
					"tagName": map[string]any{
						"type":        "string",
						"description": "Git-Tag-Name des neuen Releases, z. B. 'v1.4.0' (erforderlich für action='create').",
					},
					"targetRef": map[string]any{
						"type":        "string",
						"description": "Optionaler Ziel-Branch oder Commit-SHA für action='create'.",
					},
					"name": map[string]any{
						"type":        "string",
						"description": "Optionaler Titel des Releases für action='create' (Standard: tagName).",
					},
					"body": map[string]any{
						"type":        "string",
						"description": "Optionale Release-Notes / Beschreibung für action='create'.",
					},
					"draft": map[string]any{
						"type":        "boolean",
						"description": "Optional: true legt das Release als Entwurf (Draft) an.",
					},
					"prerelease": map[string]any{
						"type":        "boolean",
						"description": "Optional: true markiert das Release als Vorabversion (Pre-Release).",
					},
				},
				"required": []string{"action"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_forge_repos",
				Category:    forgeToolCategory,
				Description: "Durchsucht und listet Remote-Repositories auf einer konfigurierten GitHub-, GitHub-Enterprise-, GitLab- oder selbstgehosteten GitLab-Instanz.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"instanceId": map[string]any{
						"type":        "string",
						"description": "ID der konfigurierten Git-Forge-Instanz (über zenit_forge_instances ermittelbar).",
					},
					"search": map[string]any{
						"type":        "string",
						"description": "Optionaler Suchbegriff zur Filterung der Repositories.",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Optionale maximale Anzahl zurückgegebener Repositories.",
					},
				},
				"required": []string{"instanceId"},
			},
		},
	}
}

func (s *Server) callForgeTool(ctx context.Context, name string, rawArgs json.RawMessage) (callToolResult, bool) {
	switch name {
	case "zenit_forge_instances":
		return s.toolForgeInstances(ctx, rawArgs), true
	case "zenit_forge_issues":
		return s.toolForgeIssues(ctx, rawArgs), true
	case "zenit_forge_prs":
		return s.toolForgePRs(ctx, rawArgs), true
	case "zenit_forge_pipelines":
		return s.toolForgePipelines(ctx, rawArgs), true
	case "zenit_forge_releases":
		return s.toolForgeReleases(ctx, rawArgs), true
	case "zenit_forge_repos":
		return s.toolForgeRepos(ctx, rawArgs), true
	default:
		return callToolResult{}, false
	}
}

func (s *Server) newForgeService() (*gitforge.Service, error) {
	svc, err := gitforge.NewService(s.dataDir)
	if err != nil {
		return nil, fmt.Errorf("Git-Forge-Service konnte nicht initialisiert werden: %w", err)
	}
	return svc, nil
}

func (s *Server) allowedWorkspaceRoots() []string {
	var rawRoots []string
	if ws := strings.TrimSpace(s.workspacePath); ws != "" {
		rawRoots = append(rawRoots, ws)
	}
	if dataDir := strings.TrimSpace(s.dataDir); dataDir != "" {
		cfgPath := filepath.Join(dataDir, "config.json")
		if _, err := os.Stat(cfgPath); err == nil {
			if cfgStore, err := config.NewStore(dataDir); err == nil {
				for _, ws := range cfgStore.ListWorkspaces() {
					if strings.TrimSpace(ws.Path) != "" {
						rawRoots = append(rawRoots, ws.Path)
					}
					for _, layer := range ws.Layers {
						if lp := strings.TrimSpace(config.ResolveLayerPath(ws.Path, layer.Path)); lp != "" {
							rawRoots = append(rawRoots, lp)
						}
					}
				}
			}
		}
	}

	seen := make(map[string]bool, len(rawRoots))
	roots := make([]string, 0, len(rawRoots))
	for _, r := range rawRoots {
		cleanAbs, resolved, err := canonicalizePathForContainment(r, "")
		if err != nil {
			continue
		}
		if isProtectedPath(cleanAbs) || isProtectedPath(resolved) {
			continue
		}
		if !seen[resolved] {
			seen[resolved] = true
			roots = append(roots, resolved)
		}
	}
	return roots
}

func canonicalizePathForContainment(rawPath, baseDir string) (cleanAbs string, resolved string, err error) {
	trimmed := strings.TrimSpace(rawPath)
	if trimmed == "" {
		return "", "", fmt.Errorf("Pfad darf nicht leer sein")
	}
	if strings.ContainsRune(trimmed, '\x00') {
		return "", "", fmt.Errorf("Pfad enthält ungültige NUL-Bytes")
	}

	expanded := config.ExpandHomePath(trimmed)
	if !filepath.IsAbs(expanded) && strings.TrimSpace(baseDir) != "" {
		expanded = filepath.Join(config.ExpandHomePath(baseDir), expanded)
	}
	absPath, absErr := filepath.Abs(expanded)
	if absErr != nil {
		return "", "", fmt.Errorf("ungültiger Pfad %q: %w", rawPath, absErr)
	}
	cleanAbs = filepath.Clean(absPath)

	// Walk up to the deepest existing ancestor so symlinks are always resolved
	// even when targeting a not-yet-created directory (e.g. git_clone / git_init).
	resolved, evalErr := resolveSymlinksAllowMissing(cleanAbs)
	if evalErr != nil {
		return cleanAbs, cleanAbs, nil
	}
	return cleanAbs, filepath.Clean(resolved), nil
}

func resolveSymlinksAllowMissing(absClean string) (string, error) {
	cur := absClean
	var tail []string
	for {
		if realPath, err := filepath.EvalSymlinks(cur); err == nil {
			if len(tail) == 0 {
				return realPath, nil
			}
			parts := make([]string, 0, 1+len(tail))
			parts = append(parts, realPath)
			for i := len(tail) - 1; i >= 0; i-- {
				parts = append(parts, tail[i])
			}
			return filepath.Join(parts...), nil
		} else if !os.IsNotExist(err) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return absClean, nil
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func isPathWithinAnyRoot(target string, roots []string) bool {
	cleanTarget := filepath.Clean(target)
	for _, root := range roots {
		cleanRoot := filepath.Clean(root)
		rel, err := filepath.Rel(cleanRoot, cleanTarget)
		if err != nil {
			continue
		}
		if rel == "." {
			return true
		}
		if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel) {
			return true
		}
	}
	return false
}

func (s *Server) resolveConfinedPath(rawPath string) (string, error) {
	roots := s.allowedWorkspaceRoots()
	if len(roots) == 0 {
		return "", fmt.Errorf("Kein zulässiger Workspace-Root konfiguriert — Pfadzugriff verweigert")
	}
	cleanAbs, resolved, err := canonicalizePathForContainment(rawPath, s.workspacePath)
	if err != nil {
		return "", err
	}
	if isProtectedPath(cleanAbs) || isProtectedPath(resolved) {
		return "", fmt.Errorf("Geschützter Pfad darf nicht verwendet werden: %s", cleanAbs)
	}
	if !isPathWithinAnyRoot(resolved, roots) {
		return "", fmt.Errorf("Pfad liegt außerhalb der erlaubten Workspace-Grenzen: %s", cleanAbs)
	}
	return resolved, nil
}

func (s *Server) resolveForgeRepoPath(explicitPath string, allowEmpty bool) (string, error) {
	if p := strings.TrimSpace(explicitPath); p != "" {
		return s.resolveConfinedPath(p)
	}
	if ws := strings.TrimSpace(s.workspacePath); ws != "" {
		cleanAbs, resolved, err := canonicalizePathForContainment(ws, "")
		if err != nil {
			if allowEmpty {
				return "", nil
			}
			return "", err
		}
		if isProtectedPath(cleanAbs) || isProtectedPath(resolved) {
			if allowEmpty {
				return "", nil
			}
			return "", fmt.Errorf("Geschützter Workspace-Pfad darf nicht verwendet werden: %s", cleanAbs)
		}
		return resolved, nil
	}
	return "", nil
}

func (s *Server) resolveForgeClient(ctx context.Context, svc *gitforge.Service, explicitPath, instanceID, repoOverride string) (gitforge.Client, gitforge.DetectedForgeRepo, error) {
	instID := strings.TrimSpace(instanceID)
	repoPath, err := s.resolveForgeRepoPath(explicitPath, instID != "")
	if err != nil {
		return nil, gitforge.DetectedForgeRepo{}, err
	}

	client, detected, err := svc.ResolveClient(ensureContext(ctx), repoPath, instID, strings.TrimSpace(repoOverride))
	if err != nil {
		return nil, detected, err
	}
	if strings.TrimSpace(detected.FullPath) == "" {
		return nil, detected, fmt.Errorf("Repository-Pfad ('repo', z. B. 'owner/repo') konnte nicht ermittelt werden — bitte Parameter 'repo' angeben oder einen Git-Workspace-Pfad nutzen")
	}
	return client, detected, nil
}

func (s *Server) toolForgeInstances(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Path           string `json:"path"`
		TestInstanceID string `json:"testInstanceId"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_forge_instances: %v", err))
	}

	svc, err := s.newForgeService()
	if err != nil {
		return toolError(err.Error())
	}

	runCtx := ensureContext(ctx)
	var connTest *gitforge.ConnectionTestResult
	if testID := strings.TrimSpace(args.TestInstanceID); testID != "" {
		res, testErr := svc.TestInstance(runCtx, testID)
		if testErr != nil {
			return toolError(fmt.Sprintf("Verbindungstest für Instanz %q fehlgeschlagen: %v", testID, testErr))
		}
		connTest = &res
	}

	instances := svc.Store().List()
	if instances == nil {
		instances = []gitforge.InstanceConfig{}
	}

	payload := map[string]any{
		"count":     len(instances),
		"instances": instances,
	}
	if connTest != nil {
		payload["connectionTest"] = connTest
	}

	repoPath, pathErr := s.resolveForgeRepoPath(args.Path, true)
	if pathErr != nil {
		return toolError(pathErr.Error())
	}
	if repoPath != "" {
		detected := svc.DetectRepo(runCtx, repoPath)
		payload["detected"] = detected

		if strings.TrimSpace(args.Path) == "" {
			ws := s.resolveWorkspaceConfig()
			if len(ws.Layers) > 0 {
				payload["workspaceRepos"] = svc.DetectWorkspace(runCtx, ws)
			}
		}
	}

	return toolSuccessJSON(payload)
}

func (s *Server) toolForgeIssues(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Action     string   `json:"action"`
		Path       string   `json:"path"`
		InstanceID string   `json:"instanceId"`
		Repo       string   `json:"repo"`
		State      string   `json:"state"`
		Limit      int      `json:"limit"`
		Title      string   `json:"title"`
		Body       string   `json:"body"`
		Labels     []string `json:"labels"`
		Number     int      `json:"number"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_forge_issues: %v", err))
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "list"
	}

	svc, err := s.newForgeService()
	if err != nil {
		return toolError(err.Error())
	}
	runCtx := ensureContext(ctx)
	client, detected, err := s.resolveForgeClient(runCtx, svc, args.Path, args.InstanceID, args.Repo)
	if err != nil {
		return toolError(fmt.Sprintf("Git-Forge-Client konnte nicht aufgelöst werden: %v", err))
	}

	switch action {
	case "list":
		issues, err := client.ListIssues(runCtx, detected.FullPath, strings.TrimSpace(args.State), args.Limit)
		if err != nil {
			return toolError(fmt.Sprintf("Issues konnten nicht geladen werden: %v", err))
		}
		if issues == nil {
			issues = []gitforge.Issue{}
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"count":      len(issues),
			"issues":     issues,
		})

	case "create":
		title := strings.TrimSpace(args.Title)
		if title == "" {
			return toolError("Parameter 'title' ist für action='create' erforderlich.")
		}
		issue, err := client.CreateIssue(runCtx, detected.FullPath, gitforge.CreateIssueRequest{
			Title:  title,
			Body:   args.Body,
			Labels: args.Labels,
		})
		if err != nil {
			return toolError(fmt.Sprintf("Issue konnte nicht erstellt werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"issue":      issue,
		})

	case "comment":
		if args.Number <= 0 {
			return toolError("Parameter 'number' (> 0) ist für action='comment' erforderlich.")
		}
		if strings.TrimSpace(args.Body) == "" {
			return toolError("Parameter 'body' ist für action='comment' erforderlich.")
		}
		if err := client.CommentIssue(runCtx, detected.FullPath, args.Number, args.Body); err != nil {
			return toolError(fmt.Sprintf("Issue-Kommentar konnte nicht erstellt werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"number":     args.Number,
			"commented":  true,
		})

	case "state":
		if args.Number <= 0 {
			return toolError("Parameter 'number' (> 0) ist für action='state' erforderlich.")
		}
		targetState := strings.ToLower(strings.TrimSpace(args.State))
		if targetState != "open" && targetState != "closed" {
			return toolError(fmt.Sprintf("Parameter 'state' muss 'open' oder 'closed' sein (erhalten: %q).", args.State))
		}
		issue, err := client.UpdateIssueState(runCtx, detected.FullPath, args.Number, targetState)
		if err != nil {
			return toolError(fmt.Sprintf("Issue-Status #%d konnte nicht auf %q geändert werden: %v", args.Number, targetState, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"number":     args.Number,
			"state":      targetState,
			"issue":      issue,
		})

	default:
		return toolError(fmt.Sprintf("Unbekannte Aktion %q für zenit_forge_issues (erlaubt: list, create, comment, state).", args.Action))
	}
}

func (s *Server) toolForgePRs(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Action        string                         `json:"action"`
		Path          string                         `json:"path"`
		InstanceID    string                         `json:"instanceId"`
		Repo          string                         `json:"repo"`
		State         string                         `json:"state"`
		Limit         int                            `json:"limit"`
		Title         string                         `json:"title"`
		Body          string                         `json:"body"`
		SourceBranch  string                         `json:"sourceBranch"`
		TargetBranch  string                         `json:"targetBranch"`
		Draft         bool                           `json:"draft"`
		Number        int                            `json:"number"`
		Method        string                         `json:"method"`
		CommitMessage string                         `json:"commitMessage"`
		DeleteBranch  bool                           `json:"deleteBranch"`
		Event         string                         `json:"event"`
		Comments      []gitforge.ReviewInlineComment `json:"comments"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_forge_prs: %v", err))
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "list"
	}

	svc, err := s.newForgeService()
	if err != nil {
		return toolError(err.Error())
	}
	runCtx := ensureContext(ctx)
	client, detected, err := s.resolveForgeClient(runCtx, svc, args.Path, args.InstanceID, args.Repo)
	if err != nil {
		return toolError(fmt.Sprintf("Git-Forge-Client konnte nicht aufgelöst werden: %v", err))
	}

	switch action {
	case "list":
		prs, err := client.ListPullRequests(runCtx, detected.FullPath, strings.TrimSpace(args.State), args.Limit)
		if err != nil {
			return toolError(fmt.Sprintf("Pull/Merge Requests konnten nicht geladen werden: %v", err))
		}
		if prs == nil {
			prs = []gitforge.PullRequest{}
		}
		return toolSuccessJSON(map[string]any{
			"action":       action,
			"provider":     detected.Provider,
			"instanceId":   detected.InstanceID,
			"repo":         detected.FullPath,
			"count":        len(prs),
			"pullRequests": prs,
		})

	case "create":
		title := strings.TrimSpace(args.Title)
		if title == "" {
			return toolError("Parameter 'title' ist für action='create' erforderlich.")
		}
		sourceBranch := strings.TrimSpace(args.SourceBranch)
		if sourceBranch == "" {
			return toolError("Parameter 'sourceBranch' ist für action='create' erforderlich.")
		}
		pr, err := client.CreatePullRequest(runCtx, detected.FullPath, gitforge.CreatePRRequest{
			Title:        title,
			Body:         args.Body,
			SourceBranch: sourceBranch,
			TargetBranch: strings.TrimSpace(args.TargetBranch),
			Draft:        args.Draft,
		})
		if err != nil {
			return toolError(fmt.Sprintf("Pull/Merge Request konnte nicht erstellt werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action":      action,
			"provider":    detected.Provider,
			"instanceId":  detected.InstanceID,
			"repo":        detected.FullPath,
			"pullRequest": pr,
		})

	case "merge":
		if args.Number <= 0 {
			return toolError("Parameter 'number' (> 0) ist für action='merge' erforderlich.")
		}
		method := strings.ToLower(strings.TrimSpace(args.Method))
		if method != "" && method != "merge" && method != "squash" && method != "rebase" {
			return toolError(fmt.Sprintf("Ungültige Merge-Methode %q (erlaubt: merge, squash, rebase).", args.Method))
		}
		if err := client.MergePullRequest(runCtx, detected.FullPath, args.Number, gitforge.MergePRRequest{
			Method:        method,
			CommitMessage: args.CommitMessage,
			DeleteBranch:  args.DeleteBranch,
		}); err != nil {
			return toolError(fmt.Sprintf("Pull/Merge Request #%d konnte nicht gemergt werden: %v", args.Number, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"number":     args.Number,
			"method":     method,
			"merged":     true,
		})

	case "comment":
		if args.Number <= 0 {
			return toolError("Parameter 'number' (> 0) ist für action='comment' erforderlich.")
		}
		if strings.TrimSpace(args.Body) == "" {
			return toolError("Parameter 'body' ist für action='comment' erforderlich.")
		}
		if err := client.CommentPullRequest(runCtx, detected.FullPath, args.Number, args.Body); err != nil {
			return toolError(fmt.Sprintf("PR/MR-Kommentar konnte nicht erstellt werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"number":     args.Number,
			"commented":  true,
		})

	case "detail":
		if args.Number <= 0 {
			return toolError("Parameter 'number' (> 0) ist für action='detail' erforderlich.")
		}
		pr, err := client.GetPullRequest(runCtx, detected.FullPath, args.Number)
		if err != nil {
			return toolError(fmt.Sprintf("Pull/Merge Request #%d konnte nicht geladen werden: %v", args.Number, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":      action,
			"provider":    detected.Provider,
			"instanceId":  detected.InstanceID,
			"repo":        detected.FullPath,
			"pullRequest": pr,
		})

	case "files":
		if args.Number <= 0 {
			return toolError("Parameter 'number' (> 0) ist für action='files' erforderlich.")
		}
		files, err := client.ListPullRequestFiles(runCtx, detected.FullPath, args.Number)
		if err != nil {
			return toolError(fmt.Sprintf("Geänderte Dateien für PR/MR #%d konnten nicht geladen werden: %v", args.Number, err))
		}
		if files == nil {
			files = []gitforge.PRFileDiff{}
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"number":     args.Number,
			"count":      len(files),
			"files":      files,
		})

	case "comments":
		if args.Number <= 0 {
			return toolError("Parameter 'number' (> 0) ist für action='comments' erforderlich.")
		}
		comments, err := client.ListPullRequestComments(runCtx, detected.FullPath, args.Number)
		if err != nil {
			return toolError(fmt.Sprintf("Kommentare für PR/MR #%d konnten nicht geladen werden: %v", args.Number, err))
		}
		if comments == nil {
			comments = []gitforge.PRComment{}
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"number":     args.Number,
			"count":      len(comments),
			"comments":   comments,
		})

	case "review":
		if args.Number <= 0 {
			return toolError("Parameter 'number' (> 0) ist für action='review' erforderlich.")
		}
		event := strings.ToUpper(strings.TrimSpace(args.Event))
		if event == "" {
			event = "COMMENT"
		}
		reviewRes, err := client.SubmitPullRequestReview(runCtx, detected.FullPath, args.Number, gitforge.SubmitReviewRequest{
			Event:    event,
			Body:     args.Body,
			Comments: args.Comments,
		})
		if err != nil {
			return toolError(fmt.Sprintf("Review für PR/MR #%d konnte nicht übermittelt werden: %v", args.Number, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"number":     args.Number,
			"review":     reviewRes,
		})

	default:
		return toolError(fmt.Sprintf("Unbekannte Aktion %q für zenit_forge_prs (erlaubt: list, detail, files, comments, review, create, merge, comment).", args.Action))
	}
}

func (s *Server) toolForgePipelines(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Action     string         `json:"action"`
		Path       string         `json:"path"`
		InstanceID string         `json:"instanceId"`
		Repo       string         `json:"repo"`
		PipelineID flexibleString `json:"pipelineId"`
		JobID      flexibleString `json:"jobId"`
		Limit      int            `json:"limit"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_forge_pipelines: %v", err))
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "list"
	}

	svc, err := s.newForgeService()
	if err != nil {
		return toolError(err.Error())
	}
	runCtx := ensureContext(ctx)
	client, detected, err := s.resolveForgeClient(runCtx, svc, args.Path, args.InstanceID, args.Repo)
	if err != nil {
		return toolError(fmt.Sprintf("Git-Forge-Client konnte nicht aufgelöst werden: %v", err))
	}

	switch action {
	case "list":
		pipelines, err := client.ListPipelines(runCtx, detected.FullPath, args.Limit)
		if err != nil {
			return toolError(fmt.Sprintf("Pipelines konnten nicht geladen werden: %v", err))
		}
		if pipelines == nil {
			pipelines = []gitforge.CIPipeline{}
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"count":      len(pipelines),
			"pipelines":  pipelines,
		})

	case "logs":
		pipelineID := strings.TrimSpace(string(args.PipelineID))
		if pipelineID == "" {
			return toolError("Parameter 'pipelineId' ist für action='logs' erforderlich.")
		}
		logText, err := client.GetPipelineFailedLog(runCtx, detected.FullPath, pipelineID)
		if err != nil {
			return toolError(fmt.Sprintf("Pipeline-Logs für %q konnten nicht geladen werden: %v", pipelineID, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"pipelineId": pipelineID,
			"log":        logText,
		})

	case "retry":
		pipelineID := strings.TrimSpace(string(args.PipelineID))
		if pipelineID == "" {
			return toolError("Parameter 'pipelineId' ist für action='retry' erforderlich.")
		}
		if err := client.RetryPipeline(runCtx, detected.FullPath, pipelineID); err != nil {
			return toolError(fmt.Sprintf("Pipeline %q konnte nicht neu gestartet werden: %v", pipelineID, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"pipelineId": pipelineID,
			"retried":    true,
		})

	case "job_log":
		jobID := strings.TrimSpace(string(args.JobID))
		if jobID == "" {
			return toolError("Parameter 'jobId' ist für action='job_log' erforderlich.")
		}
		jobLog, err := client.GetPipelineJobLog(runCtx, detected.FullPath, jobID)
		if err != nil {
			return toolError(fmt.Sprintf("Job-Log für %q konnte nicht geladen werden: %v", jobID, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"jobLog":     jobLog,
		})

	case "cancel":
		pipelineID := strings.TrimSpace(string(args.PipelineID))
		if pipelineID == "" {
			return toolError("Parameter 'pipelineId' ist für action='cancel' erforderlich.")
		}
		if err := client.CancelPipeline(runCtx, detected.FullPath, pipelineID); err != nil {
			return toolError(fmt.Sprintf("Pipeline %q konnte nicht abgebrochen werden: %v", pipelineID, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"pipelineId": pipelineID,
			"canceled":   true,
		})

	default:
		return toolError(fmt.Sprintf("Unbekannte Aktion %q für zenit_forge_pipelines (erlaubt: list, logs, job_log, retry, cancel).", args.Action))
	}
}

func (s *Server) toolForgeReleases(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Action     string `json:"action"`
		Path       string `json:"path"`
		InstanceID string `json:"instanceId"`
		Repo       string `json:"repo"`
		Limit      int    `json:"limit"`
		TagName    string `json:"tagName"`
		TargetRef  string `json:"targetRef"`
		Name       string `json:"name"`
		Body       string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_forge_releases: %v", err))
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "list"
	}

	svc, err := s.newForgeService()
	if err != nil {
		return toolError(err.Error())
	}
	runCtx := ensureContext(ctx)
	client, detected, err := s.resolveForgeClient(runCtx, svc, args.Path, args.InstanceID, args.Repo)
	if err != nil {
		return toolError(fmt.Sprintf("Git-Forge-Client konnte nicht aufgelöst werden: %v", err))
	}

	switch action {
	case "list":
		releases, err := client.ListReleases(runCtx, detected.FullPath, args.Limit)
		if err != nil {
			return toolError(fmt.Sprintf("Releases konnten nicht geladen werden: %v", err))
		}
		if releases == nil {
			releases = []gitforge.Release{}
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"count":      len(releases),
			"releases":   releases,
		})

	case "create":
		tagName := strings.TrimSpace(args.TagName)
		if tagName == "" {
			return toolError("Parameter 'tagName' ist für action='create' erforderlich.")
		}
		releaseName := strings.TrimSpace(args.Name)
		if releaseName == "" {
			releaseName = tagName
		}
		release, err := client.CreateRelease(runCtx, detected.FullPath, gitforge.CreateReleaseRequest{
			TagName:    tagName,
			TargetRef:  strings.TrimSpace(args.TargetRef),
			Name:       releaseName,
			Body:       args.Body,
			Draft:      args.Draft,
			Prerelease: args.Prerelease,
		})
		if err != nil {
			return toolError(fmt.Sprintf("Release %q konnte nicht erstellt werden: %v", tagName, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"provider":   detected.Provider,
			"instanceId": detected.InstanceID,
			"repo":       detected.FullPath,
			"release":    release,
		})

	default:
		return toolError(fmt.Sprintf("Unbekannte Aktion %q für zenit_forge_releases (erlaubt: list, create).", args.Action))
	}
}

func (s *Server) toolForgeRepos(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		InstanceID string `json:"instanceId"`
		Search     string `json:"search"`
		Limit      int    `json:"limit"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_forge_repos: %v", err))
	}

	instanceID := strings.TrimSpace(args.InstanceID)
	if instanceID == "" {
		return toolError("Parameter 'instanceId' ist erforderlich (nutze zenit_forge_instances zum Auflisten konfigurierter Instanzen).")
	}

	svc, err := s.newForgeService()
	if err != nil {
		return toolError(err.Error())
	}

	client, inst, err := svc.ClientForInstance(instanceID)
	if err != nil {
		return toolError(fmt.Sprintf("Git-Forge-Instanz %q konnte nicht geladen werden: %v", instanceID, err))
	}

	repos, err := client.ListRepos(ensureContext(ctx), strings.TrimSpace(args.Search), args.Limit)
	if err != nil {
		return toolError(fmt.Sprintf("Repositories konnten nicht geladen werden: %v", err))
	}
	if repos == nil {
		repos = []gitforge.RemoteRepo{}
	}

	return toolSuccessJSON(map[string]any{
		"instance":   inst,
		"provider":   inst.Provider,
		"instanceId": inst.ID,
		"search":     strings.TrimSpace(args.Search),
		"count":      len(repos),
		"repos":      repos,
	})
}
