package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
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
						"description": "Optional: true aktiviert automatischen 1x-Retry mit Modell-Eskalation bei postHook-Fehlern.",
					},
				},
				"required": []string{"ticket"},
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

	// Local standalone fallback when daemon is not running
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

func (s *Server) resolveDaemonBaseURL(ctx context.Context) string {
	candidates := []string{}
	if daemonURL := s.getDaemonURL(); daemonURL != "" {
		candidates = append(candidates, strings.TrimRight(daemonURL, "/"))
	} else if envURL := strings.TrimSpace(os.Getenv("ZENIT_OPS_URL")); envURL != "" {
		candidates = append(candidates, strings.TrimRight(envURL, "/"))
	} else {
		candidates = append(candidates, "http://127.0.0.1:3333")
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
