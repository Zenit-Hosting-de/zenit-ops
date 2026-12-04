package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/environments"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
)

const environmentToolCategory = "Environments"

func environmentTools() []toolDefinition {
	return []toolDefinition{
		{
			Info: ToolInfo{
				Name:        "zenit_env_list",
				Category:    environmentToolCategory,
				Description: "Listet alle konfigurierten Environments (Prod, Staging, Dev, QA, Custom) eines Workspaces inkl. URLs, K8s-Namespace, DB-Zugriffsmodus, Knowledge Base und Links (Secrets 100% maskiert).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID (Standard: aktiver Workspace).",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_env_knowledge",
				Category:    environmentToolCategory,
				Description: "Liest (action: list) oder speichert (action: add) persistente Knowledge-Base-Einträge (Auth, Architektur, Datenbank, Testing, Incidents) für ein Environment und synchronisiert sie optional in den Langzeit-Speicher.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID (Standard: aktiver Workspace).",
					},
					"environmentId": map[string]any{
						"type":        "string",
						"description": "ID oder Slug des Ziel-Environments (z. B. dev oder env-...).",
					},
					"action": map[string]any{
						"type":        "string",
						"description": "Aktion: list (Einträge abrufen) oder add (neuen Eintrag speichern).",
						"enum":        []string{"list", "add"},
					},
					"category": map[string]any{
						"type":        "string",
						"description": "Kategorie für action=add: auth, architecture, database, testing, incident oder general.",
						"enum":        []string{"auth", "architecture", "database", "testing", "incident", "general"},
					},
					"title": map[string]any{
						"type":        "string",
						"description": "Titel des Knowledge-Eintrags (erforderlich für action=add).",
					},
					"content": map[string]any{
						"type":        "string",
						"description": "Inhalt des Knowledge-Eintrags (erforderlich für action=add).",
					},
					"tags": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optionale Schlagwörter für action=add.",
					},
					"source": map[string]any{
						"type":        "string",
						"description": "Optionale Quelle für action=add: user, agent (Standard) oder browser.",
						"enum":        []string{"user", "agent", "browser"},
					},
					"syncToMemory": map[string]any{
						"type":        "boolean",
						"description": "Optional: true spiegelt den neuen Eintrag zusätzlich in den Workspace-Langzeit-Speicher (LTM).",
					},
				},
				"required": []string{"environmentId", "action"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_env_db_query",
				Category:    environmentToolCategory,
				Description: "Führt eine sichere Read-Only-SQL-Abfrage (SELECT/WITH/EXPLAIN/SHOW/TABLE) gegen die konfigurierte PostgreSQL-Datenbank eines Environments aus (automatisch per Direktverbindung, SSH-Tunnel oder K8s-Exec über SSH).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID (Standard: aktiver Workspace).",
					},
					"environmentId": map[string]any{
						"type":        "string",
						"description": "ID oder Slug des Ziel-Environments.",
					},
					"query": map[string]any{
						"type":        "string",
						"description": "Auszuführende Read-Only-SQL-Abfrage (z. B. SELECT count(*) FROM users).",
					},
					"maxRows": map[string]any{
						"type":        "integer",
						"description": "Optionale maximale Zeilenzahl (Standard: 200, max. 1000).",
					},
				},
				"required": []string{"environmentId", "query"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_env_context",
				Category:    environmentToolCategory,
				Description: "Liefert den vollständigen, strukturierten Agent- und Browser-Test-Kontext eines Environments (URLs, K8s-Namespace, Test-Routen, Login-Hinweise ohne Klartext-Passwörter, Knowledge Base & verknüpfte Ressourcen).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID (Standard: aktiver Workspace).",
					},
					"environmentId": map[string]any{
						"type":        "string",
						"description": "ID oder Slug des Ziel-Environments.",
					},
				},
				"required": []string{"environmentId"},
			},
		},
	}
}

// SetEnvironmentStore injects a shared environments.Store (e.g. from the Zenit Ops daemon).
func (s *Server) SetEnvironmentStore(st *environments.Store) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.envStore = st
}

// SetSSHStore injects a shared sshclient.Store (e.g. from the Zenit Ops daemon).
func (s *Server) SetSSHStore(st *sshclient.Store) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sshStore = st
}

func (s *Server) ensureEnvStore() (*environments.Store, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.envStore != nil {
		return s.envStore, nil
	}
	st, err := environments.NewStore(s.dataDir)
	if err != nil {
		return nil, fmt.Errorf("init environments store: %w", err)
	}
	s.envStore = st
	return s.envStore, nil
}

func (s *Server) ensureSSHStore() (*sshclient.Store, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sshStore != nil {
		return s.sshStore, nil
	}
	st, err := sshclient.NewStore(s.dataDir)
	if err != nil {
		return nil, fmt.Errorf("init ssh store: %w", err)
	}
	s.sshStore = st
	return s.sshStore, nil
}

func (s *Server) callEnvironmentTool(ctx context.Context, name string, rawArgs json.RawMessage) (callToolResult, bool) {
	switch name {
	case "zenit_env_list":
		return s.toolEnvList(rawArgs), true
	case "zenit_env_knowledge":
		return s.toolEnvKnowledge(rawArgs), true
	case "zenit_env_db_query":
		return s.toolEnvDBQuery(ctx, rawArgs), true
	case "zenit_env_context":
		return s.toolEnvContext(rawArgs), true
	default:
		return callToolResult{}, false
	}
}

func (s *Server) resolveEnvWorkspaceID(raw string) string {
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		return trimmed
	}
	return s.workspaceID
}

func (s *Server) toolEnvList(rawArgs json.RawMessage) callToolResult {
	var args struct {
		WorkspaceID string `json:"workspaceId"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_env_list: %v", err))
	}
	st, err := s.ensureEnvStore()
	if err != nil {
		return toolError(fmt.Sprintf("Environments-Store konnte nicht geladen werden: %v", err))
	}

	wsID := s.resolveEnvWorkspaceID(args.WorkspaceID)
	rawList := st.List(wsID)
	redacted := make([]environments.Environment, len(rawList))
	for i, e := range rawList {
		redacted[i] = e.Redacted()
	}

	return toolSuccessJSON(map[string]any{
		"workspaceId":  wsID,
		"count":        len(redacted),
		"environments": redacted,
	})
}

func (s *Server) toolEnvKnowledge(rawArgs json.RawMessage) callToolResult {
	var args struct {
		WorkspaceID   string   `json:"workspaceId"`
		EnvironmentID string   `json:"environmentId"`
		Action        string   `json:"action"`
		Category      string   `json:"category"`
		Title         string   `json:"title"`
		Content       string   `json:"content"`
		Tags          []string `json:"tags"`
		Source        string   `json:"source"`
		SyncToMemory  bool     `json:"syncToMemory"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_env_knowledge: %v", err))
	}
	envID := strings.TrimSpace(args.EnvironmentID)
	if envID == "" {
		return toolError("Parameter 'environmentId' ist erforderlich.")
	}
	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "list"
	}
	if action != "list" && action != "add" {
		return toolError(fmt.Sprintf("Ungültige Aktion %q (erlaubt: list, add).", args.Action))
	}

	st, err := s.ensureEnvStore()
	if err != nil {
		return toolError(fmt.Sprintf("Environments-Store konnte nicht geladen werden: %v", err))
	}
	wsID := s.resolveEnvWorkspaceID(args.WorkspaceID)
	env, ok := st.Get(wsID, envID)
	if !ok {
		return toolError(fmt.Sprintf("Environment %q im Workspace %q nicht gefunden.", envID, wsID))
	}

	if action == "list" {
		entries := env.Knowledge
		if entries == nil {
			entries = []environments.KnowledgeEntry{}
		}
		return toolSuccessJSON(map[string]any{
			"workspaceId":   wsID,
			"environmentId": env.ID,
			"slug":          env.Slug,
			"count":         len(entries),
			"knowledge":     entries,
		})
	}

	title := strings.TrimSpace(args.Title)
	content := strings.TrimSpace(args.Content)
	if title == "" || content == "" {
		return toolError("Für action='add' sind 'title' und 'content' erforderlich.")
	}
	source := strings.TrimSpace(args.Source)
	if source == "" {
		source = "agent"
	}

	created, err := st.AddKnowledge(wsID, env.ID, environments.KnowledgeEntry{
		Category: args.Category,
		Title:    title,
		Content:  content,
		Tags:     args.Tags,
		Source:   source,
	})
	if err != nil {
		return toolError(fmt.Sprintf("Knowledge-Eintrag konnte nicht gespeichert werden: %v", err))
	}

	payload := map[string]any{
		"workspaceId":   wsID,
		"environmentId": env.ID,
		"slug":          env.Slug,
		"entry":         created,
	}

	if args.SyncToMemory && s.memStore != nil {
		memType := memory.TypeInfra
		if created.Category == "incident" || created.Category == "testing" {
			memType = memory.TypeGotcha
		}
		tags := append([]string{"env:" + env.Slug, created.Category}, created.Tags...)
		if memEntry, memErr := s.memStore.Create(wsID, memory.Entry{
			Type:    memType,
			Title:   fmt.Sprintf("[%s] %s", env.Name, created.Title),
			Content: created.Content,
			Tags:    tags,
			Source:  "mcp-env",
		}); memErr == nil {
			payload["memoryEntryId"] = memEntry.ID
			if s.workspacePath != "" && !isProtectedPath(s.workspacePath) {
				_ = s.memStore.SyncToMarkdown(wsID, s.workspacePath)
			}
		}
	}

	return toolSuccessJSON(payload)
}

func (s *Server) toolEnvDBQuery(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		WorkspaceID   string `json:"workspaceId"`
		EnvironmentID string `json:"environmentId"`
		Query         string `json:"query"`
		MaxRows       int    `json:"maxRows"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_env_db_query: %v", err))
	}
	envID := strings.TrimSpace(args.EnvironmentID)
	if envID == "" {
		return toolError("Parameter 'environmentId' ist erforderlich.")
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		return toolError("Parameter 'query' ist erforderlich.")
	}

	st, err := s.ensureEnvStore()
	if err != nil {
		return toolError(fmt.Sprintf("Environments-Store konnte nicht geladen werden: %v", err))
	}
	wsID := s.resolveEnvWorkspaceID(args.WorkspaceID)
	env, ok := st.Get(wsID, envID)
	if !ok {
		return toolError(fmt.Sprintf("Environment %q im Workspace %q nicht gefunden.", envID, wsID))
	}

	// MCP DB queries are ALWAYS enforced read-only for safety.
	env.Database.ReadOnly = true

	var sshSt *sshclient.Store
	if env.Database.AccessMode == environments.DBAccessSSHTunnel || env.Database.AccessMode == environments.DBAccessSSHK8sExec {
		sshSt, err = s.ensureSSHStore()
		if err != nil {
			return toolError(fmt.Sprintf("SSH-Store konnte nicht geladen werden: %v", err))
		}
	}

	res := environments.RunPostgresQuery(ensureContext(ctx), env, sshSt, query, args.MaxRows)
	if !res.OK {
		return toolError(fmt.Sprintf("DB-Abfrage fehlgeschlagen: %s", res.Error))
	}
	return toolSuccessJSON(res)
}

func (s *Server) toolEnvContext(rawArgs json.RawMessage) callToolResult {
	var args struct {
		WorkspaceID   string `json:"workspaceId"`
		EnvironmentID string `json:"environmentId"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_env_context: %v", err))
	}
	envID := strings.TrimSpace(args.EnvironmentID)
	if envID == "" {
		return toolError("Parameter 'environmentId' ist erforderlich.")
	}

	st, err := s.ensureEnvStore()
	if err != nil {
		return toolError(fmt.Sprintf("Environments-Store konnte nicht geladen werden: %v", err))
	}
	wsID := s.resolveEnvWorkspaceID(args.WorkspaceID)
	env, ok := st.Get(wsID, envID)
	if !ok {
		return toolError(fmt.Sprintf("Environment %q im Workspace %q nicht gefunden.", envID, wsID))
	}

	safeEnv := env.Redacted()
	contextMD := environments.BuildAgentContextBlock(safeEnv, false)

	return toolSuccessJSON(map[string]any{
		"workspaceId":     wsID,
		"environment":     safeEnv,
		"contextMarkdown": contextMD,
	})
}
