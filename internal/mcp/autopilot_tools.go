package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/autopilot"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

const autopilotToolCategory = "Autopilot"

func autopilotTools() []toolDefinition {
	return []toolDefinition{
		{
			Info: ToolInfo{
				Name:        "zenit_goal_create",
				Category:    autopilotToolCategory,
				Description: "Erstellt ein neues autonomes Autopilot-Ziel (Goal) im Workspace, zerlegt es optional sofort in abhängigkeitsgeordnete Kanban-Tickets und startet es optional direkt.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID (Standard: aktiver Workspace).",
					},
					"title": map[string]any{
						"type":        "string",
						"description": "Prägnanter Titel des Entwicklungsziels.",
					},
					"description": map[string]any{
						"type":        "string",
						"description": "Ausführliche Zielbeschreibung / Akzeptanzkriterien.",
					},
					"priority": map[string]any{
						"type":        "string",
						"description": "Priorität: low, medium (Standard), high oder critical.",
						"enum":        []string{"low", "medium", "high", "critical"},
					},
					"autoDecompose": map[string]any{
						"type":        "boolean",
						"description": "Optional: true zerlegt das Ziel sofort deterministisch in abhängigkeitsgeordnete Kanban-Tickets.",
					},
					"autoStart": map[string]any{
						"type":        "boolean",
						"description": "Optional: true aktiviert das Ziel sofort für die autonome Abarbeitung.",
					},
					"autoCreatePRs": map[string]any{
						"type":        "boolean",
						"description": "Optional: true erstellt automatisch verknüpfte Pull/Merge Requests für abgeschlossene Pipelines.",
					},
					"targetReleaseTag": map[string]any{
						"type":        "string",
						"description": "Optionales Ziel-Release-Tag (z. B. v2.0.0).",
					},
				},
				"required": []string{"title"},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_goal_status",
				Category:    autopilotToolCategory,
				Description: "Liefert die aktuelle Autopilot-Konfiguration sowie alle Ziele (Goals) eines Workspaces inkl. Live-Fortschritt als JSON.",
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
				Name:        "zenit_autopilot_control",
				Category:    autopilotToolCategory,
				Description: "Steuert den Workspace-Autopilot: aktivieren (enable), pausieren (disable) oder einen sofortigen Dispatch-Tick (tick) auslösen.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceId": map[string]any{
						"type":        "string",
						"description": "Optionale Workspace-ID (Standard: aktiver Workspace).",
					},
					"action": map[string]any{
						"type":        "string",
						"description": "Auszuführende Aktion: enable, disable oder tick.",
						"enum":        []string{"enable", "disable", "tick"},
					},
				},
				"required": []string{"action"},
			},
		},
	}
}

// SetAutopilotEngine injects a live Autopilot Engine (e.g. from the Zenit Ops daemon).
func (s *Server) SetAutopilotEngine(eng *autopilot.Engine) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.autopilot = eng
}

func (s *Server) ensureAutopilotEngine() (*autopilot.Engine, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.autopilot != nil {
		return s.autopilot, nil
	}
	wsStore, err := config.NewStore(s.dataDir)
	if err != nil {
		return nil, fmt.Errorf("open workspace config store: %w", err)
	}
	eng, err := autopilot.NewEngine(s.dataDir, wsStore, s.taskStore, nil, nil)
	if err != nil {
		return nil, fmt.Errorf("init autopilot engine: %w", err)
	}
	s.autopilot = eng
	return s.autopilot, nil
}

func (s *Server) callAutopilotTool(_ context.Context, name string, rawArgs json.RawMessage) (callToolResult, bool) {
	switch name {
	case "zenit_goal_create":
		return s.toolGoalCreate(rawArgs), true
	case "zenit_goal_status":
		return s.toolGoalStatus(rawArgs), true
	case "zenit_autopilot_control":
		return s.toolAutopilotControl(rawArgs), true
	default:
		return callToolResult{}, false
	}
}

func (s *Server) resolveAutopilotWorkspaceID(raw string) string {
	if trimmed := strings.TrimSpace(raw); trimmed != "" {
		return trimmed
	}
	return s.workspaceID
}

func (s *Server) toolGoalCreate(rawArgs json.RawMessage) callToolResult {
	var args struct {
		WorkspaceID      string `json:"workspaceId"`
		Title            string `json:"title"`
		Description      string `json:"description"`
		Priority         string `json:"priority"`
		AutoDecompose    bool   `json:"autoDecompose"`
		AutoStart        bool   `json:"autoStart"`
		AutoCreatePRs    bool   `json:"autoCreatePRs"`
		TargetReleaseTag string `json:"targetReleaseTag"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_goal_create: %v", err))
	}
	title := strings.TrimSpace(args.Title)
	if title == "" {
		return toolError("Parameter 'title' ist erforderlich.")
	}

	eng, err := s.ensureAutopilotEngine()
	if err != nil {
		return toolError(fmt.Sprintf("Autopilot-Engine konnte nicht initialisiert werden: %v", err))
	}

	wsID := s.resolveAutopilotWorkspaceID(args.WorkspaceID)
	goal, err := eng.CreateGoal(wsID, autopilot.Goal{
		Title:               title,
		Description:         strings.TrimSpace(args.Description),
		Priority:            tasks.Priority(strings.ToLower(strings.TrimSpace(args.Priority))),
		AutoCreatePRs:       args.AutoCreatePRs,
		UseWorktrees:        true,
		EnableVerifier:      true,
		MaxVerifierFixLoops: 1,
		AutoPlan:            true,
		MaxRetriesPerTask:   1,
		TargetReleaseTag:    strings.TrimSpace(args.TargetReleaseTag),
	})
	if err != nil {
		return toolError(fmt.Sprintf("Ziel konnte nicht erstellt werden: %v", err))
	}

	var createdTasks []tasks.Task
	var decomposeWarning string
	if args.AutoDecompose {
		if list, decErr := eng.DecomposeGoalInstant(wsID, goal.ID); decErr != nil {
			decomposeWarning = decErr.Error()
		} else {
			createdTasks = list
		}
	}

	if args.AutoStart {
		if started, startErr := eng.StartGoal(wsID, goal.ID); startErr == nil {
			goal = started
		}
	} else if refreshed, ok := eng.GetGoalWithProgress(wsID, goal.ID); ok {
		goal = refreshed
	}

	payload := map[string]any{
		"workspaceId":  wsID,
		"goal":         goal,
		"createdTasks": createdTasks,
	}
	if decomposeWarning != "" {
		payload["decomposeWarning"] = decomposeWarning
	}
	out, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return toolError(fmt.Sprintf("JSON-Serialisierung fehlgeschlagen: %v", err))
	}
	return toolSuccess(string(out))
}

func (s *Server) toolGoalStatus(rawArgs json.RawMessage) callToolResult {
	var args struct {
		WorkspaceID string `json:"workspaceId"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_goal_status: %v", err))
	}

	eng, err := s.ensureAutopilotEngine()
	if err != nil {
		return toolError(fmt.Sprintf("Autopilot-Engine konnte nicht initialisiert werden: %v", err))
	}

	wsID := s.resolveAutopilotWorkspaceID(args.WorkspaceID)
	cfg := eng.GetConfig(wsID)
	goals := eng.ListGoalsWithProgress(wsID)

	payload := map[string]any{
		"workspaceId": wsID,
		"config":      cfg,
		"goals":       goals,
		"goalCount":   len(goals),
	}
	out, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return toolError(fmt.Sprintf("JSON-Serialisierung fehlgeschlagen: %v", err))
	}
	return toolSuccess(string(out))
}

func (s *Server) toolAutopilotControl(rawArgs json.RawMessage) callToolResult {
	var args struct {
		WorkspaceID string `json:"workspaceId"`
		Action      string `json:"action"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_autopilot_control: %v", err))
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action != "enable" && action != "disable" && action != "tick" {
		return toolError(fmt.Sprintf("Ungültige Aktion %q (erlaubt: enable, disable, tick).", args.Action))
	}

	eng, err := s.ensureAutopilotEngine()
	if err != nil {
		return toolError(fmt.Sprintf("Autopilot-Engine konnte nicht initialisiert werden: %v", err))
	}

	wsID := s.resolveAutopilotWorkspaceID(args.WorkspaceID)
	payload := map[string]any{
		"workspaceId": wsID,
		"action":      action,
	}

	switch action {
	case "enable":
		cfg := eng.GetConfig(wsID)
		cfg.Enabled = true
		saved, err := eng.SetConfig(wsID, cfg)
		if err != nil {
			return toolError(fmt.Sprintf("Autopilot konnte nicht aktiviert werden: %v", err))
		}
		payload["config"] = saved
	case "disable":
		cfg := eng.GetConfig(wsID)
		cfg.Enabled = false
		saved, err := eng.SetConfig(wsID, cfg)
		if err != nil {
			return toolError(fmt.Sprintf("Autopilot konnte nicht deaktiviert werden: %v", err))
		}
		payload["config"] = saved
	case "tick":
		tickRes := eng.TickWorkspace(wsID)
		payload["tick"] = tickRes
		payload["config"] = eng.GetConfig(wsID)
	}

	out, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return toolError(fmt.Sprintf("JSON-Serialisierung fehlgeschlagen: %v", err))
	}
	return toolSuccess(string(out))
}
