package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codeindex"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func subagentTools() []toolDefinition {
	return []toolDefinition{
		{
			Info: ToolInfo{
				Name:        "zenit_agents_list",
				Category:    "Orchestrierung",
				Description: "Listet alle verfügbaren Subagent-Personas aus .agent/agents/*.md inkl. Capabilities (Tier, Access Read-Only/Write, aktive Regeln, erlaubte MCP-Tools und Timeout).",
			},
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_subagent_spawn",
				Category:    "Orchestrierung",
				Description: "Delegiert eine fokussierte Teilaufgabe an einen spezialisierten Subagenten (.agent/agents/*.md) mit optionaler Git-Worktree-Isolation, Read-Only-Guardrails, Timeout und Budget-Kontrolle.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"subagent": map[string]any{
						"type":        "string",
						"description": "ID oder Dateiname der Subagent-Persona (z. B. 'backend-engineer', 'angular-engineer', 'code-reviewer', 'verifier', 'qa-browser-tester').",
					},
					"prompt": map[string]any{
						"type":        "string",
						"description": "Präziser, fokussierter Teilauftrag inklusive Akzeptanzkriterien für diesen Subagenten.",
					},
					"layerId": map[string]any{
						"type":        "string",
						"description": "Optionale Layer-ID für Multi-Repo-Workspaces (z. B. 'backend', 'frontend').",
					},
					"useWorktree": map[string]any{
						"type":        "boolean",
						"description": "Optional: true startet schreibende Subagents in einem isolierten Git-Worktree.",
					},
					"provider": map[string]any{
						"type":        "string",
						"description": "Optionaler Provider-Override (antigravity, claude-code, codex, gemini-cli).",
					},
					"model": map[string]any{
						"type":        "string",
						"description": "Optionaler Modell-Override.",
					},
					"effort": map[string]any{
						"type":        "string",
						"description": "Optionales Reasoning-Effort-Level (low, medium, high, xhigh).",
					},
					"access": map[string]any{
						"type":        "string",
						"description": "Optionaler Zugriffsmodus: read-only, workspace-write oder worktree-write.",
						"enum":        []string{"read-only", "workspace-write", "worktree-write"},
					},
					"timeoutSec": map[string]any{
						"type":        "integer",
						"description": "Optionales Ausführungs-Timeout in Sekunden (Standard: aus Persona oder 600s).",
					},
					"wait": map[string]any{
						"type":        "boolean",
						"description": "Optional: true wartet synchron auf das Ergebnis des Subagenten (Standard: false / asynchron).",
					},
					"parentRunId": map[string]any{
						"type":        "string",
						"description": "Optionale übergeordnete Run-ID für hierarchisches Tracing.",
					},
					"parentSpanId": map[string]any{
						"type":        "string",
						"description": "Optionale übergeordnete Span-ID für hierarchisches Tracing.",
					},
				},
				"required": []string{"subagent", "prompt"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_subagent_status",
				Category:    "Orchestrierung",
				Description: "Prüft den Live-Status (QUEUED/RUNNING/COMPLETED/FAILED/CANCELED), Laufzeit und Worktree-Infos eines gestarteten Subagenten oder listet alle Subagent-Runs des Workspaces.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"runId": map[string]any{
						"type":        "string",
						"description": "Optionale Subagent-Run-ID (z. B. sub-...). Wenn leer, werden alle aktuellen Subagent-Runs aufgelistet.",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_subagent_result",
				Category:    "Orchestrierung",
				Description: "Liefert das vollständige Ergebnis eines Subagent-Runs inkl. Output, Zusammenfassung, geänderter Dateien und statischem Sicherheits-/Diff-Review-Bericht.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"runId": map[string]any{
						"type":        "string",
						"description": "Eindeutige Subagent-Run-ID (z. B. sub-...).",
					},
				},
				"required": []string{"runId"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_subagent_cancel",
				Category:    "Orchestrierung",
				Description: "Bricht einen laufenden oder eingereihten Subagent-Run sauber per Kill-Switch ab.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"runId": map[string]any{
						"type":        "string",
						"description": "Eindeutige Subagent-Run-ID (z. B. sub-...).",
					},
				},
				"required": []string{"runId"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_pipeline_start",
				Category:    "Orchestrierung",
				Description: "Startet eine Multi-Layer-Pipeline über den laufenden Zenit Ops Daemon (optional mit Hybrid-Organisator-Planung, automatischem Read-Only-Verifier-Gate, isolierten Worktrees und striktem Outcome-Protokoll).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"ticket": map[string]any{
						"type":        "string",
						"description": "Aufgabenbeschreibung / Ticket-Prompt für die Multi-Layer-Pipeline.",
					},
					"startLayer": map[string]any{
						"type":        "string",
						"description": "Optionale Start-Ebene (Standard: erste konfigurierte Ebene).",
					},
					"autoPlan": map[string]any{
						"type":        "boolean",
						"description": "Optional: true aktiviert den Hybrid-Organisator-Agenten (CodeGraph + Master-Zerlegung).",
					},
					"enableVerifier": map[string]any{
						"type":        "boolean",
						"description": "Optional: true führt nach Abschluss aller Ebenen einen Read-Only-Verifier/Reviewer aus.",
					},
					"strictOutcome": map[string]any{
						"type":        "boolean",
						"description": "Optional: true verlangt explizite STATUS-Marker von jedem Layer-Agenten.",
					},
					"useWorktrees": map[string]any{
						"type":        "boolean",
						"description": "Optional: true isoliert jede Ebene in einem eigenen Git-Worktree.",
					},
					"autoRetry": map[string]any{
						"type":        "boolean",
						"description": "Optional: true aktiviert automatischen Retry bei postHook-Fehlern sowie autonomen Verifier→Builder Fix-Loop.",
					},
					"autoCreatePRs": map[string]any{
						"type":        "boolean",
						"description": "Optional: true erstellt nach erfolgreichem Abschluss automatisch verknüpfte Pull/Merge Requests für alle geänderten Ebenen.",
					},
					"autoPRDraft": map[string]any{
						"type":        "boolean",
						"description": "Optional: true erstellt automatische Pull/Merge Requests als Draft.",
					},
					"maxVerifierFixLoops": map[string]any{
						"type":        "integer",
						"description": "Optional: maximale Anzahl autonomer Verifier→Builder Fix-Iterationen bei autoRetry=true (Standard: 1, Maximum: 3).",
					},
				},
				"required": []string{"ticket"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_pipeline_status",
				Category:    "Orchestrierung",
				Description: "Fragt den Live-Status eines laufenden oder abgeschlossenen Multi-Layer-Pipeline-Runs (inkl. Steuerer-Hub & Layer-Fortschritt) ab oder listet alle Pipeline-Runs des Workspaces auf.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"runId": map[string]any{
						"type":        "string",
						"description": "Optionale Pipeline-Run-ID (z. B. pipe-...). Wenn leer, werden alle aktuellen Pipeline-Runs des Workspaces aufgelistet.",
					},
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID (Standard: aktiver Workspace).",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_pipeline_approve",
				Category:    "Orchestrierung",
				Description: "Lehnt eine wartende Upstream-Freigabe (AWAITING_APPROVAL) eines Multi-Layer-Pipeline-Runs ab (approved=false). Freigeben ist über MCP gesperrt und nur in der Zenit-Oberfläche möglich.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID (Standard: aktiver Workspace).",
					},
					"runId": map[string]any{
						"type":        "string",
						"description": "Pipeline-Run-ID (z. B. pipe-...).",
					},
					"layerId": map[string]any{
						"type":        "string",
						"description": "Optionale Ziel-Ebene (Layer-ID) bei mehreren parallelen Freigaben.",
					},
					"approved": map[string]any{
						"type":        "boolean",
						"description": "Muss false sein (Ablehnung); approved=true wird über MCP abgelehnt.",
					},
					"reason": map[string]any{
						"type":        "string",
						"description": "Optionaler Kommentar bzw. Ablehnungsgrund.",
					},
				},
				"required": []string{"runId"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_pipeline_respond",
				Category:    "Orchestrierung",
				Description: "Beantwortet eine Rückfrage einer blockierten Pipeline-Ebene (BLOCKED) und setzt den Pipeline-Run nahtlos fort.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID (Standard: aktiver Workspace).",
					},
					"runId": map[string]any{
						"type":        "string",
						"description": "Pipeline-Run-ID (z. B. pipe-...).",
					},
					"answer": map[string]any{
						"type":        "string",
						"description": "Konkrete Antwort auf die Rückfrage des blockierten Agenten.",
					},
					"layerId": map[string]any{
						"type":        "string",
						"description": "Optionale Layer-ID, falls mehrere Ebenen blockiert sind.",
					},
				},
				"required": []string{"runId", "answer"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_pipeline_retry",
				Category:    "Orchestrierung",
				Description: "Startet eine fehlgeschlagene, abgebrochene oder gestoppte Ebene (oder alle fehlgeschlagenen Ebenen) eines Pipeline-Runs gezielt neu.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID (Standard: aktiver Workspace).",
					},
					"runId": map[string]any{
						"type":        "string",
						"description": "Pipeline-Run-ID (z. B. pipe-...).",
					},
					"layerId": map[string]any{
						"type":        "string",
						"description": "Optionale Layer-ID für gezielten Retry einer Ebene.",
					},
					"allFailed": map[string]any{
						"type":        "boolean",
						"description": "Optional: true startet alle fehlgeschlagenen Ebenen parallel neu.",
					},
					"note": map[string]any{
						"type":        "string",
						"description": "Optionaler Fortsetzungshinweis / Korrekturanweisung für den Retry.",
					},
					"layerOnly": map[string]any{
						"type":        "boolean",
						"description": "Optional: true führt nur diese Ebene ohne Downstream-Trigger aus.",
					},
					"provider": map[string]any{
						"type":        "string",
						"description": "Optionaler Provider-Override für diesen Retry.",
					},
					"model": map[string]any{
						"type":        "string",
						"description": "Optionaler Modell-Override für diesen Retry.",
					},
					"effort": map[string]any{
						"type":        "string",
						"description": "Optionaler Reasoning-Effort-Override für diesen Retry.",
					},
				},
				"required": []string{"runId"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_pipeline_create_prs",
				Category:    "Orchestrierung",
				Description: "Pusht Branches und erstellt verknüpfte Cross-Repo Pull/Merge Requests (oder eine Dry-Run-Vorschau) für alle geänderten Ebenen eines Pipeline-Runs.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID (Standard: aktiver Workspace).",
					},
					"runId": map[string]any{
						"type":        "string",
						"description": "Pipeline-Run-ID (z. B. pipe-...).",
					},
					"titlePrefix": map[string]any{
						"type":        "string",
						"description": "Optionales Präfix für die PR/MR-Titel (z. B. 'feat:').",
					},
					"draft": map[string]any{
						"type":        "boolean",
						"description": "Optional: true erstellt Pull/Merge Requests als Entwurf (Draft).",
					},
					"dryRun": map[string]any{
						"type":        "boolean",
						"description": "Optional: true liefert nur eine Vorschau ohne Push oder PR-Erstellung.",
					},
					"layerIds": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optionale Liste von Layer-IDs zur Eingrenzung der PR-Erstellung.",
					},
				},
				"required": []string{"runId"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_pipeline_artifacts",
				Category:    "Orchestrierung",
				Description: "Liest alle gespeicherten Blackboard-Artefakte (Plan, Layer-Ergebnisse, Synthesis-Report) eines Pipeline-Runs aus.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID (Standard: aktiver Workspace).",
					},
					"runId": map[string]any{
						"type":        "string",
						"description": "Pipeline-Run-ID (z. B. pipe-...).",
					},
				},
				"required": []string{"runId"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_global_search",
				Category:    "Code-Suche",
				Description: "Durchsucht global Workspaces, Tasks, Langzeit-Speicher, Prompt-Vorlagen und Code über den laufenden Zenit Ops Daemon (mit lokalem Workspace-Fallback bei nicht erreichbarem Daemon).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "Suchbegriff für die globale Suche über Workspaces, Code, Tasks, Memory und Vorlagen.",
					},
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID zur Eingrenzung der Suche (Standard: aktiver Workspace).",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Optionale maximale Anzahl Ergebnisse pro Kategorie (Standard: 20).",
					},
				},
				"required": []string{"query"},
			},
		},
	}
}

// SetDaemonURL overrides the Zenit Ops daemon base URL used by orchestration MCP tools (useful for tests).
func (s *Server) SetDaemonURL(baseURL string) {
	s.mu.Lock()
	s.daemonURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	s.mu.Unlock()
}

// SetLocalRunner attaches a local runner fallback for offline/in-process subagent MCP execution.
func (s *Server) SetLocalRunner(r *runner.Runner) {
	s.mu.Lock()
	s.localRunner = r
	s.mu.Unlock()
}

func (s *Server) getLocalRunner() *runner.Runner {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.localRunner
}

func (s *Server) toolAgentsList() callToolResult {
	if strings.TrimSpace(s.workspacePath) == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	agents, err := config.ListSubagents(s.workspacePath)
	if err != nil {
		return toolError(fmt.Sprintf("Subagents konnten nicht geladen werden: %v", err))
	}

	type agentSummary struct {
		ID              string   `json:"id"`
		Name            string   `json:"name"`
		Path            string   `json:"path"`
		Title           string   `json:"title,omitempty"`
		Tier            string   `json:"tier,omitempty"`
		Access          string   `json:"access,omitempty"`
		Provider        string   `json:"provider,omitempty"`
		Model           string   `json:"model,omitempty"`
		Effort          string   `json:"effort,omitempty"`
		Rules           []string `json:"rules,omitempty"`
		AllowedMCPTools []string `json:"allowedMcpTools,omitempty"`
		TimeoutSec      int      `json:"timeoutSec,omitempty"`
		HasFrontmatter  bool     `json:"hasFrontmatter"`
	}

	list := make([]agentSummary, 0, len(agents))
	for _, a := range agents {
		item := agentSummary{
			Name: a.Name,
			Path: a.Path,
		}
		if a.Spec != nil {
			item.ID = a.Spec.ID
			item.Title = a.Spec.Title
			item.Tier = a.Spec.Tier
			item.Access = a.Spec.Access
			item.Provider = a.Spec.Provider
			item.Model = a.Spec.Model
			item.Effort = a.Spec.Effort
			item.Rules = a.Spec.Rules
			item.AllowedMCPTools = a.Spec.AllowedMCPTools
			item.TimeoutSec = a.Spec.TimeoutSec
			item.HasFrontmatter = a.Spec.HasFrontmatter
		}
		list = append(list, item)
	}

	return toolSuccessJSON(map[string]any{
		"workspaceId":   s.workspaceID,
		"workspacePath": s.workspacePath,
		"count":         len(list),
		"agents":        list,
	})
}

func (s *Server) toolSubagentSpawn(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var req runner.SpawnSubagentRequest
	if err := decodeToolArgs(rawArgs, &req); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_subagent_spawn: %v", err))
	}
	if strings.TrimSpace(req.Subagent) == "" {
		return toolError("Parameter 'subagent' ist erforderlich.")
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return toolError("Parameter 'prompt' ist erforderlich.")
	}
	req.TimeoutSec = min(req.TimeoutSec, 86400)
	if a := strings.TrimSpace(req.Access); a != "" {
		if base := runner.SubagentPersonaAccess(s.resolveWorkspaceConfig(), req); subagentAccessLevel(a) > subagentAccessLevel(base) {
			return toolError(fmt.Sprintf("access=%q lockert die konfigurierte Zugriffsstufe %q der Persona %q und ist über MCP nicht erlaubt. Bitte die Persona selbst in der Zenit-Oberfläche anpassen.", a, base, req.Subagent))
		}
	}

	// Prefer live Zenit Ops daemon so spawned subagents appear in Mission Control & share EventBus/Budget.
	if baseURL := s.resolveDaemonBaseURL(ctx); baseURL != "" {
		body, status, err := s.callDaemonJSON(ctx, http.MethodPost, fmt.Sprintf("%s/api/workspaces/%s/subagents/spawn", baseURL, s.workspaceID), req)
		if err == nil && status >= 200 && status < 300 {
			return toolSuccess(string(body))
		}
		if err == nil && status >= 400 && status != http.StatusNotFound {
			return toolError(fmt.Sprintf("Daemon lehnte Subagent-Start ab (HTTP %d): %s", status, strings.TrimSpace(string(body))))
		}
	}

	// Local standalone fallback when daemon is not running. Inside an agent launched by Zenit
	// (ZENIT_OPS_SPOC=1) every MCP process would get its own runner and parallel limit, so nested
	// spawns would multiply unbounded and outlive their parent; those must go through the daemon.
	if os.Getenv("ZENIT_OPS_SPOC") == "1" {
		return toolError("Verschachtelte Subagents (aus einem von Zenit gestarteten Agenten) laufen nur über den Zenit-Ops-Daemon, damit Parallel- und Budget-Limits greifen. Bitte den Daemon starten bzw., falls er läuft, diesen Workspace dort registrieren.")
	}
	lr, ws, err := s.ensureLocalRunner()
	if err != nil {
		return toolError(fmt.Sprintf("Subagent konnte weder über Daemon noch lokal gestartet werden: %v", err))
	}
	run, err := lr.SpawnSubagent(ctx, ws, req)
	if err != nil {
		return toolError(fmt.Sprintf("Subagent-Start fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(map[string]any{"run": run, "mode": "local"})
}

// subagentAccessLevel orders access modes the way SpawnSubagent applies them; unknown values write
// into the main checkout and therefore rank as workspace-write.
func subagentAccessLevel(access string) int {
	switch strings.ToLower(strings.TrimSpace(access)) {
	case config.AccessReadOnly:
		return 0
	case config.AccessWorktreeWrite:
		return 1
	default:
		return 2
	}
}

func (s *Server) toolSubagentStatus(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		RunID string `json:"runId"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_subagent_status: %v", err))
	}
	runID := strings.TrimSpace(args.RunID)

	if baseURL := s.resolveDaemonBaseURL(ctx); baseURL != "" {
		endpoint := fmt.Sprintf("%s/api/workspaces/%s/subagents/runs", baseURL, s.workspaceID)
		if runID != "" {
			endpoint += "/" + runID
		}
		body, status, err := s.callDaemonJSON(ctx, http.MethodGet, endpoint, nil)
		if err == nil && status >= 200 && status < 300 {
			return toolSuccess(string(body))
		}
	}

	if lr := s.getLocalRunner(); lr != nil {
		if runID != "" {
			if run, ok := lr.GetSubagentRun(s.workspaceID, runID); ok {
				return toolSuccessJSON(map[string]any{"run": run})
			}
			return toolError(fmt.Sprintf("Subagent-Run %q nicht gefunden.", runID))
		}
		return toolSuccessJSON(map[string]any{"runs": lr.ListSubagentRuns(s.workspaceID)})
	}
	return toolSuccessJSON(map[string]any{"runs": []any{}, "note": "Kein aktiver Zenit Ops Daemon oder lokaler Subagent-Run gefunden."})
}

func (s *Server) toolSubagentResult(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		RunID string `json:"runId"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_subagent_result: %v", err))
	}
	runID := strings.TrimSpace(args.RunID)
	if runID == "" {
		return toolError("Parameter 'runId' ist erforderlich.")
	}

	if baseURL := s.resolveDaemonBaseURL(ctx); baseURL != "" {
		endpoint := fmt.Sprintf("%s/api/workspaces/%s/subagents/runs/%s", baseURL, s.workspaceID, runID)
		body, status, err := s.callDaemonJSON(ctx, http.MethodGet, endpoint, nil)
		if err == nil && status >= 200 && status < 300 {
			return toolSuccess(string(body))
		}
	}

	if lr := s.getLocalRunner(); lr != nil {
		if run, ok := lr.GetSubagentRun(s.workspaceID, runID); ok {
			return toolSuccessJSON(map[string]any{"run": run})
		}
	}
	return toolError(fmt.Sprintf("Subagent-Run %q nicht gefunden.", runID))
}

func (s *Server) toolSubagentCancel(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		RunID string `json:"runId"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_subagent_cancel: %v", err))
	}
	runID := strings.TrimSpace(args.RunID)
	if runID == "" {
		return toolError("Parameter 'runId' ist erforderlich.")
	}

	if baseURL := s.resolveDaemonBaseURL(ctx); baseURL != "" {
		endpoint := fmt.Sprintf("%s/api/workspaces/%s/subagents/runs/%s/cancel", baseURL, s.workspaceID, runID)
		body, status, err := s.callDaemonJSON(ctx, http.MethodPost, endpoint, map[string]any{})
		if err == nil && status >= 200 && status < 300 {
			return toolSuccess(string(body))
		}
	}

	if lr := s.getLocalRunner(); lr != nil {
		run, err := lr.CancelSubagentRun(s.workspaceID, runID)
		if err != nil {
			return toolError(err.Error())
		}
		return toolSuccessJSON(map[string]any{"run": run})
	}
	return toolError(fmt.Sprintf("Subagent-Run %q nicht gefunden.", runID))
}

func (s *Server) toolPipelineStart(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var req pipeline.StartRequest
	if err := decodeToolArgs(rawArgs, &req); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_pipeline_start: %v", err))
	}
	if strings.TrimSpace(req.Ticket) == "" {
		return toolError("Parameter 'ticket' ist erforderlich.")
	}
	req.TimeoutSec = min(req.TimeoutSec, 86400)
	if req.AutoMergeToDevelop || strings.TrimSpace(req.AutoMergeTargetBranch) != "" || len(req.ProtectedBranches) > 0 {
		return toolError("Auto-Merge, Ziel-Branch und geschützte Branches sind über MCP nicht erlaubt. Bitte diese Pipeline-Optionen selbst in der Zenit-Oberfläche setzen.")
	}

	baseURL := s.resolveDaemonBaseURL(ctx)
	if baseURL == "" {
		return toolError("Kein laufender Zenit Ops Daemon erreichbar (bitte `zenit-ops --daemon` starten oder ZENIT_OPS_URL setzen).")
	}

	endpoint := fmt.Sprintf("%s/api/workspaces/%s/pipeline/start", baseURL, s.workspaceID)
	body, status, err := s.callDaemonJSON(ctx, http.MethodPost, endpoint, req)
	if err != nil {
		return toolError(fmt.Sprintf("Pipeline-Start über Daemon fehlgeschlagen: %v", err))
	}
	if status < 200 || status >= 300 {
		return toolError(fmt.Sprintf("Pipeline-Start abgelehnt (HTTP %d): %s", status, strings.TrimSpace(string(body))))
	}
	return toolSuccess(string(body))
}

func (s *Server) toolPipelineStatus(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		RunID       string `json:"runId"`
		WorkspaceID string `json:"workspaceId"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_pipeline_status: %v", err))
	}

	wsID := strings.TrimSpace(args.WorkspaceID)
	if wsID == "" {
		wsID = strings.TrimSpace(s.workspaceID)
	}
	if wsID == "" {
		return toolError("Kein Workspace konfiguriert.")
	}
	runID := strings.TrimSpace(args.RunID)

	baseURL := s.resolveDaemonBaseURL(ctx)
	if baseURL == "" {
		return toolError("Kein laufender Zenit Ops Daemon erreichbar (bitte `zenit-ops --daemon` starten oder ZENIT_OPS_URL setzen).")
	}

	var endpoint string
	if runID != "" {
		endpoint = fmt.Sprintf("%s/api/workspaces/%s/pipeline/%s/live", baseURL, url.PathEscape(wsID), url.PathEscape(runID))
	} else {
		endpoint = fmt.Sprintf("%s/api/workspaces/%s/pipeline/runs", baseURL, url.PathEscape(wsID))
	}

	body, status, err := s.callDaemonJSON(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return toolError(fmt.Sprintf("Pipeline-Status-Abfrage über Daemon fehlgeschlagen: %v", err))
	}
	if status < 200 || status >= 300 {
		return toolError(fmt.Sprintf("Pipeline-Status nicht verfügbar (HTTP %d): %s", status, strings.TrimSpace(string(body))))
	}
	return toolSuccess(string(body))
}

func (s *Server) resolvePipelineTarget(ctx context.Context, rawWorkspaceID, rawRunID string) (baseURL, wsID, runID string, errMsg string) {
	wsID = strings.TrimSpace(rawWorkspaceID)
	if wsID == "" {
		wsID = strings.TrimSpace(s.workspaceID)
	}
	if wsID == "" {
		return "", "", "", "Kein Workspace konfiguriert."
	}
	runID = strings.TrimSpace(rawRunID)
	if runID == "" {
		return "", "", "", "Parameter 'runId' ist erforderlich."
	}
	baseURL = s.resolveDaemonBaseURL(ctx)
	if baseURL == "" {
		return "", "", "", "Kein laufender Zenit Ops Daemon erreichbar (bitte `zenit-ops --daemon` starten oder ZENIT_OPS_URL setzen)."
	}
	return baseURL, wsID, runID, ""
}

func (s *Server) toolPipelineApprove(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		WorkspaceID string `json:"workspaceId"`
		RunID       string `json:"runId"`
		LayerID     string `json:"layerId"`
		Approved    *bool  `json:"approved"`
		Reason      string `json:"reason"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_pipeline_approve: %v", err))
	}
	// The approval gate exists so a human signs off; an agent must only be able to reject.
	if args.Approved == nil || *args.Approved {
		return toolError("Freigeben (approved=true) ist über MCP nicht erlaubt. Bitte die Freigabe selbst in der Zenit-Oberfläche erteilen; über MCP ist nur Ablehnen (approved=false) möglich.")
	}
	baseURL, wsID, runID, errMsg := s.resolvePipelineTarget(ctx, args.WorkspaceID, args.RunID)
	if errMsg != "" {
		return toolError(errMsg)
	}

	approved := false
	payload := map[string]any{
		"approved": approved,
		"layerId":  strings.TrimSpace(args.LayerID),
		"reason":   strings.TrimSpace(args.Reason),
	}
	endpoint := fmt.Sprintf("%s/api/workspaces/%s/pipeline/%s/approve", baseURL, url.PathEscape(wsID), url.PathEscape(runID))
	body, status, err := s.callDaemonJSON(ctx, http.MethodPost, endpoint, payload)
	if err != nil {
		return toolError(fmt.Sprintf("Pipeline-Freigabe über Daemon fehlgeschlagen: %v", err))
	}
	if status < 200 || status >= 300 {
		return toolError(fmt.Sprintf("Pipeline-Freigabe abgelehnt (HTTP %d): %s", status, strings.TrimSpace(string(body))))
	}
	return toolSuccess(string(body))
}

func (s *Server) toolPipelineRespond(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		WorkspaceID string `json:"workspaceId"`
		RunID       string `json:"runId"`
		LayerID     string `json:"layerId"`
		Answer      string `json:"answer"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_pipeline_respond: %v", err))
	}
	if strings.TrimSpace(args.Answer) == "" {
		return toolError("Parameter 'answer' ist erforderlich.")
	}
	baseURL, wsID, runID, errMsg := s.resolvePipelineTarget(ctx, args.WorkspaceID, args.RunID)
	if errMsg != "" {
		return toolError(errMsg)
	}

	payload := map[string]any{
		"layerId": strings.TrimSpace(args.LayerID),
		"answer":  strings.TrimSpace(args.Answer),
	}
	endpoint := fmt.Sprintf("%s/api/workspaces/%s/pipeline/%s/respond", baseURL, url.PathEscape(wsID), url.PathEscape(runID))
	body, status, err := s.callDaemonJSON(ctx, http.MethodPost, endpoint, payload)
	if err != nil {
		return toolError(fmt.Sprintf("Pipeline-Antwort über Daemon fehlgeschlagen: %v", err))
	}
	if status < 200 || status >= 300 {
		return toolError(fmt.Sprintf("Pipeline-Antwort abgelehnt (HTTP %d): %s", status, strings.TrimSpace(string(body))))
	}
	return toolSuccess(string(body))
}

func (s *Server) toolPipelineRetry(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		WorkspaceID string `json:"workspaceId"`
		RunID       string `json:"runId"`
		LayerID     string `json:"layerId"`
		AllFailed   bool   `json:"allFailed"`
		Note        string `json:"note"`
		LayerOnly   bool   `json:"layerOnly"`
		Provider    string `json:"provider"`
		Model       string `json:"model"`
		Effort      string `json:"effort"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_pipeline_retry: %v", err))
	}
	baseURL, wsID, runID, errMsg := s.resolvePipelineTarget(ctx, args.WorkspaceID, args.RunID)
	if errMsg != "" {
		return toolError(errMsg)
	}

	payload := pipeline.RetryOptions{
		LayerID:   strings.TrimSpace(args.LayerID),
		AllFailed: args.AllFailed,
		Note:      strings.TrimSpace(args.Note),
		LayerOnly: args.LayerOnly,
		Provider:  strings.TrimSpace(args.Provider),
		Model:     strings.TrimSpace(args.Model),
		Effort:    strings.TrimSpace(args.Effort),
	}
	endpoint := fmt.Sprintf("%s/api/workspaces/%s/pipeline/%s/retry", baseURL, url.PathEscape(wsID), url.PathEscape(runID))
	body, status, err := s.callDaemonJSON(ctx, http.MethodPost, endpoint, payload)
	if err != nil {
		return toolError(fmt.Sprintf("Pipeline-Retry über Daemon fehlgeschlagen: %v", err))
	}
	if status < 200 || status >= 300 {
		return toolError(fmt.Sprintf("Pipeline-Retry abgelehnt (HTTP %d): %s", status, strings.TrimSpace(string(body))))
	}
	return toolSuccess(string(body))
}

func (s *Server) toolPipelineCreatePRs(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		WorkspaceID string   `json:"workspaceId"`
		RunID       string   `json:"runId"`
		TitlePrefix string   `json:"titlePrefix"`
		Draft       bool     `json:"draft"`
		DryRun      bool     `json:"dryRun"`
		LayerIDs    []string `json:"layerIds"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_pipeline_create_prs: %v", err))
	}
	baseURL, wsID, runID, errMsg := s.resolvePipelineTarget(ctx, args.WorkspaceID, args.RunID)
	if errMsg != "" {
		return toolError(errMsg)
	}

	payload := pipeline.CreatePRsRequest{
		TitlePrefix: strings.TrimSpace(args.TitlePrefix),
		Draft:       args.Draft,
		DryRun:      args.DryRun,
		LayerIDs:    args.LayerIDs,
	}
	endpoint := fmt.Sprintf("%s/api/workspaces/%s/pipeline/%s/prs", baseURL, url.PathEscape(wsID), url.PathEscape(runID))
	body, status, err := s.callDaemonJSON(ctx, http.MethodPost, endpoint, payload)
	if err != nil {
		return toolError(fmt.Sprintf("Pipeline-PR-Erstellung über Daemon fehlgeschlagen: %v", err))
	}
	if status < 200 || status >= 300 {
		return toolError(fmt.Sprintf("Pipeline-PR-Erstellung abgelehnt (HTTP %d): %s", status, strings.TrimSpace(string(body))))
	}
	return toolSuccess(string(body))
}

func (s *Server) toolPipelineArtifacts(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		WorkspaceID string `json:"workspaceId"`
		RunID       string `json:"runId"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_pipeline_artifacts: %v", err))
	}
	baseURL, wsID, runID, errMsg := s.resolvePipelineTarget(ctx, args.WorkspaceID, args.RunID)
	if errMsg != "" {
		return toolError(errMsg)
	}

	endpoint := fmt.Sprintf("%s/api/workspaces/%s/pipeline/%s/artifacts", baseURL, url.PathEscape(wsID), url.PathEscape(runID))
	body, status, err := s.callDaemonJSON(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return toolError(fmt.Sprintf("Pipeline-Artefakte über Daemon fehlgeschlagen: %v", err))
	}
	if status < 200 || status >= 300 {
		return toolError(fmt.Sprintf("Pipeline-Artefakte nicht verfügbar (HTTP %d): %s", status, strings.TrimSpace(string(body))))
	}
	return toolSuccess(string(body))
}

func (s *Server) toolGlobalSearch(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Query       string `json:"query"`
		Q           string `json:"q"`
		WorkspaceID string `json:"workspaceId"`
		Limit       int    `json:"limit"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_global_search: %v", err))
	}

	query := strings.TrimSpace(args.Query)
	if query == "" {
		query = strings.TrimSpace(args.Q)
	}
	if query == "" {
		return toolError("Parameter 'query' ist erforderlich.")
	}

	wsID := strings.TrimSpace(args.WorkspaceID)
	if wsID == "" {
		wsID = strings.TrimSpace(s.workspaceID)
	}

	limit := args.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	if baseURL := s.resolveDaemonBaseURL(ctx); baseURL != "" {
		qParams := url.Values{}
		qParams.Set("q", query)
		if wsID != "" {
			qParams.Set("workspaceId", wsID)
		}
		if args.Limit > 0 {
			qParams.Set("limit", strconv.Itoa(limit))
		}
		endpoint := fmt.Sprintf("%s/api/search?%s", baseURL, qParams.Encode())
		body, status, err := s.callDaemonJSON(ctx, http.MethodGet, endpoint, nil)
		if err == nil && status >= 200 && status < 300 {
			return toolSuccess(string(body))
		}
	}

	return s.localGlobalSearch(ctx, query, wsID, limit)
}

func (s *Server) localGlobalSearch(ctx context.Context, query, wsID string, limit int) callToolResult {
	lowerQ := strings.ToLower(query)

	type searchItem struct {
		Kind        string `json:"kind"`
		ID          string `json:"id"`
		Title       string `json:"title"`
		Subtitle    string `json:"subtitle,omitempty"`
		WorkspaceID string `json:"workspaceId,omitempty"`
		Route       string `json:"route,omitempty"`
	}

	workspacesSection := []searchItem{}
	tasksSection := []searchItem{}
	memorySection := []searchItem{}
	templatesSection := []searchItem{}
	codeSection := []searchItem{}
	unified := []searchItem{}

	appendItem := func(section *[]searchItem, item searchItem) {
		if len(*section) >= limit {
			return
		}
		*section = append(*section, item)
		unified = append(unified, item)
	}

	// 1. Workspaces from local config store
	if s.dataDir != "" {
		if cfgStore, err := config.NewStore(s.dataDir); err == nil {
			for _, ws := range cfgStore.ListWorkspaces() {
				haystack := strings.ToLower(strings.Join([]string{
					ws.ID, ws.Name, ws.Path, ws.Group, ws.Description, strings.Join(ws.Tags, " "),
				}, " "))
				matched := strings.Contains(haystack, lowerQ)
				if !matched {
					for _, l := range ws.Layers {
						if strings.Contains(strings.ToLower(l.ID+" "+l.Name+" "+l.Role), lowerQ) {
							matched = true
							break
						}
					}
				}
				if matched {
					appendItem(&workspacesSection, searchItem{
						Kind:        "workspace",
						ID:          ws.ID,
						Title:       ws.Name,
						Subtitle:    ws.Path,
						WorkspaceID: ws.ID,
						Route:       "/workspaces/" + ws.ID,
					})
				}
			}
		}
	}

	// 2. Tasks from local task store
	if s.taskStore != nil && wsID != "" {
		for _, t := range s.taskStore.List(wsID) {
			haystack := strings.ToLower(strings.Join([]string{
				t.ID, t.Title, t.Description, t.TargetLayer, string(t.Status), strings.Join(t.Tags, " "),
			}, " "))
			if strings.Contains(haystack, lowerQ) {
				appendItem(&tasksSection, searchItem{
					Kind:        "task",
					ID:          t.ID,
					Title:       t.Title,
					Subtitle:    fmt.Sprintf("%s · %s", t.Status, t.Priority),
					WorkspaceID: t.WorkspaceID,
					Route:       fmt.Sprintf("/workspaces/%s/tasks", t.WorkspaceID),
				})
			}
		}
	}

	// 3. Long-term memory entries
	if s.memStore != nil && wsID != "" {
		for _, m := range s.memStore.Search(wsID, query, "") {
			appendItem(&memorySection, searchItem{
				Kind:        "memory",
				ID:          m.ID,
				Title:       m.Title,
				Subtitle:    string(m.Type),
				WorkspaceID: wsID,
				Route:       fmt.Sprintf("/workspaces/%s/memory", wsID),
			})
		}
	}

	// 4. Saved & built-in DX prompt/pipeline templates
	dxStore := config.NewDXStore(s.dataDir)
	for _, tpl := range dxStore.ListTemplates(wsID) {
		haystack := strings.ToLower(strings.Join([]string{
			tpl.ID, tpl.Title, tpl.Description, tpl.Category, tpl.Kind, tpl.Prompt,
		}, " "))
		if strings.Contains(haystack, lowerQ) {
			appendItem(&templatesSection, searchItem{
				Kind:        "template",
				ID:          tpl.ID,
				Title:       tpl.Title,
				Subtitle:    tpl.Category,
				WorkspaceID: tpl.WorkspaceID,
				Route:       "/templates/" + tpl.ID,
			})
		}
	}

	// 5. Local code search fallback in workspace repository
	if strings.TrimSpace(s.workspacePath) != "" {
		if targets, err := s.buildCodeIndexTargets("", ""); err == nil && len(targets) > 0 {
			if matches, err := codeindex.SearchReposWithOptions(ensureContext(ctx), targets, codeindex.SearchOptions{
				Query: query,
				Limit: limit,
			}); err == nil {
				for _, m := range matches {
					loc := fmt.Sprintf("%s:%d", m.File, m.Line)
					appendItem(&codeSection, searchItem{
						Kind:        "code",
						ID:          loc,
						Title:       loc,
						Subtitle:    strings.TrimSpace(m.Text),
						WorkspaceID: wsID,
						Route:       fmt.Sprintf("/workspaces/%s/code?file=%s&line=%d", wsID, url.QueryEscape(m.File), m.Line),
					})
				}
			}
		}
	}

	return toolSuccessJSON(map[string]any{
		"query":       query,
		"workspaceId": wsID,
		"mode":        "local_fallback",
		"totalCount":  len(unified),
		"results":     unified,
		"sections": map[string]any{
			"workspaces": workspacesSection,
			"tasks":      tasksSection,
			"memory":     memorySection,
			"templates":  templatesSection,
			"code":       codeSection,
		},
	})
}

func daemonMetadataBaseURL(meta daemon.Metadata) string {
	if meta.Port <= 0 || meta.Port > 65535 {
		return ""
	}
	host := strings.TrimSpace(meta.Host)
	host = strings.Trim(host, "[]")
	switch host {
	case "", "0.0.0.0", "::", "*":
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, strconv.Itoa(meta.Port))
}

func (s *Server) resolveDaemonBaseURL(ctx context.Context) string {
	candidates := []string{}
	addCandidate := func(raw string) {
		trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
		if trimmed == "" {
			return
		}
		for _, existing := range candidates {
			if existing == trimmed {
				return
			}
		}
		candidates = append(candidates, trimmed)
	}

	if daemonURL := s.getDaemonURL(); daemonURL != "" {
		addCandidate(daemonURL)
	} else if envURL := strings.TrimSpace(os.Getenv("ZENIT_OPS_URL")); envURL != "" {
		addCandidate(envURL)
	} else {
		if strings.TrimSpace(s.dataDir) != "" {
			if meta, err := daemon.ReadMetadata(s.dataDir); err == nil {
				if metaURL := daemonMetadataBaseURL(meta); metaURL != "" {
					addCandidate(metaURL)
				}
			}
		}
		addCandidate("http://127.0.0.1:3333")
	}

	client := &http.Client{Timeout: 400 * time.Millisecond}
	for _, base := range candidates {
		req, err := http.NewRequestWithContext(ensureContext(ctx), http.MethodGet, base+"/api/health", nil)
		if err != nil {
			continue
		}
		resp, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return base
			}
		}
	}
	return ""
}

func (s *Server) callDaemonJSON(ctx context.Context, method, url string, payload any) ([]byte, int, error) {
	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return nil, 0, err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ensureContext(ctx), method, url, bodyReader)
	if err != nil {
		return nil, 0, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if tok := s.readDaemonToken(); tok != "" {
		req.Header.Set("Authorization", "Bearer "+tok)
	}
	client := &http.Client{Timeout: 10 * time.Minute}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	return data, resp.StatusCode, err
}

func (s *Server) readDaemonToken() string {
	if s.dataDir == "" {
		return ""
	}
	raw, err := os.ReadFile(filepath.Join(s.dataDir, ".access_token"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

func (s *Server) ensureLocalRunner() (*runner.Runner, config.Workspace, error) {
	cfgStore, err := config.NewStore(s.dataDir)
	if err != nil {
		return nil, config.Workspace{}, err
	}
	ws, ok := cfgStore.GetWorkspace(s.workspaceID)
	if !ok {
		ws = config.Workspace{
			ID:              s.workspaceID,
			Name:            filepath.Base(s.workspacePath),
			Path:            s.workspacePath,
			DefaultProvider: cfgStore.Snapshot().DefaultProvider,
		}
	}
	if lr := s.getLocalRunner(); lr != nil {
		return lr, ws, nil
	}

	evBus := bus.New(filepath.Join(s.dataDir, "logs"))
	tracker, err := telemetry.NewTracker(s.dataDir)
	if err != nil {
		return nil, config.Workspace{}, err
	}
	guardian := telemetry.NewGuardian(tracker, cfgStore)
	collector := telemetry.NewMetricsCollector()
	reg := providers.NewRegistry(cfgStore.Snapshot().CustomProvider)
	lr := runner.New(evBus, reg, cfgStore, tracker, guardian, collector)
	lr.SetMemoryStore(s.memStore)
	lr.SetHandoffStore(s.handoffStore)

	s.mu.Lock()
	if s.localRunner == nil {
		s.localRunner = lr
	} else {
		lr = s.localRunner
	}
	s.mu.Unlock()
	return lr, ws, nil
}
