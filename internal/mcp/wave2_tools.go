package mcp

import (
	"context"
	"encoding/json"
)

func wave2Tools() []toolDefinition {
	return []toolDefinition{
		{
			Info: ToolInfo{
				Name:        "zenit_graph_api_connections",
				Category:    "Code-Graph",
				Description: "Analysiert Endpunkt-für-Endpunkt Frontend↔Backend API-Verbindungen (Methoden, Parameter, Mismatches, defekte Aufrufe, ungenutzte Routen & 3-Tier-Flow-Subgraph) für ein Repository oder föderiert über alle Workspace-Layer.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler lokaler Repository-Pfad innerhalb der Workspace-Grenzen (Standard: aktiver Workspace).",
					},
					"federated": map[string]any{
						"type":        "boolean",
						"description": "Optional: true analysiert föderiert über alle Layer des Workspaces via AnalyzeFederatedAPIConnections (Standard: false).",
					},
					"group": map[string]any{
						"type":        "string",
						"description": "Optionaler API-Gruppen- oder Routen-Präfix-Filter (z. B. /api/workspaces).",
					},
					"statusFilter": map[string]any{
						"type":        "string",
						"description": "Optionaler Status-Filter für Endpunkte: matched, method_mismatch, broken_call oder unused_route.",
						"enum":        []string{"matched", "method_mismatch", "broken_call", "unused_route"},
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_graph_federated",
				Category:    "Code-Graph",
				Description: "Erstellt einen föderierten Multi-Layer- oder Multi-Workspace-Code-Graph inkl. Projekt-Abhängigkeitsmatrix, Cross-Layer-Links, Unified-Health-Analytik und optionaler Cross-Projekt-Blast-Radius-Simulation (impactTarget).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workspaceIds": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optionale Liste registrierter Workspace-IDs für einen Multi-Workspace-Graph (leer = aktiver Workspace mit allen Layern).",
					},
					"allWorkspaces": map[string]any{
						"type":        "boolean",
						"description": "Optional: true kombiniert alle registrierten Workspaces zu einem gemeinsamen Multi-Workspace-Graph.",
					},
					"impactTarget": map[string]any{
						"type":        "string",
						"description": "Optionaler Zielknoten (Datei, Symbol oder HTTP-Route) für Cross-Projekt-Blast-Radius-Simulation via SimulateFederatedImpact.",
					},
					"maxDepth": map[string]any{
						"type":        "integer",
						"description": "Optionale maximale Hop-Tiefe für impactTarget (1–5, Standard: 4).",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_subagents_manage",
				Category:    "Orchestrierung",
				Description: "Verwaltet konfigurierbare Subagent-Personas in .agent/agents/*.md: Auflisten (list), Built-in-Katalog abrufen (catalog), Vorlagen installieren (install), benutzerdefinierte Personas speichern (save) oder entfernen (delete).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "Auszuführende Aktion: list (Standard), catalog, install, save oder delete.",
						"enum":        []string{"list", "catalog", "install", "save", "delete"},
					},
					"category": map[string]any{
						"type":        "string",
						"description": "Optionaler Kategorie-Filter für action='catalog' (z. B. security, quality, performance, ui, api, testing, devops, architecture, engineering) oder Kategorie für action='save'.",
					},
					"templateId": map[string]any{
						"type":        "string",
						"description": "Template-ID für action='install' (z. B. 'security-auditor', 'code-quality', 'recommended' oder 'all').",
					},
					"templateIds": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optionale Liste mehrerer Template-IDs für Bulk-Installation bei action='install'.",
					},
					"overwrite": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='install': true überschreibt bereits vorhandene Personas (Standard: false).",
					},
					"id": map[string]any{
						"type":        "string",
						"description": "Subagent-ID (für action='save' oder action='delete').",
					},
					"name": map[string]any{
						"type":        "string",
						"description": "Optionaler Dateiname oder Referenz-Alias (für action='save' oder action='delete').",
					},
					"spec": map[string]any{
						"type":        "object",
						"description": "Optionales vollständiges SubagentSpec-Objekt für action='save' (alternativ können Felder wie id, title, tier, access, body direkt auf Top-Level übergeben werden).",
					},
					"title": map[string]any{
						"type":        "string",
						"description": "Anzeigetitel für action='save'.",
					},
					"description": map[string]any{
						"type":        "string",
						"description": "Kurzbeschreibung für action='save'.",
					},
					"tier": map[string]any{
						"type":        "string",
						"description": "Rollen-Tier für action='save' (orchestrator, planner, builder, fast, reviewer, verifier).",
					},
					"access": map[string]any{
						"type":        "string",
						"description": "Zugriffsmodus für action='save' (read-only, workspace-write, worktree-write).",
					},
					"worktree": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='save': true aktiviert isolierte Worktree-Ausführung.",
					},
					"provider": map[string]any{
						"type":        "string",
						"description": "Optionaler Standard-Provider für action='save'.",
					},
					"model": map[string]any{
						"type":        "string",
						"description": "Optionales Standard-Modell für action='save'.",
					},
					"effort": map[string]any{
						"type":        "string",
						"description": "Optionales Effort-Level für action='save' (low, medium, high, xhigh).",
					},
					"rules": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optionale Liste von Regeldateien aus .agent/rules/ für action='save'.",
					},
					"allowedMcpTools": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optionale Liste erlaubter MCP-Tools für action='save'.",
					},
					"tags": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optionale Schlagwörter für action='save'.",
					},
					"defaultPrompt": map[string]any{
						"type":        "string",
						"description": "Optionaler Standard-Prompt für action='save'.",
					},
					"timeoutSec": map[string]any{
						"type":        "integer",
						"description": "Optionales Timeout in Sekunden für action='save'.",
					},
					"body": map[string]any{
						"type":        "string",
						"description": "Markdown-Instruktionen der Subagent-Persona für action='save'.",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_quality_run",
				Category:    "Qualität & Review",
				Description: "Führt das automatische Quality-Gate (Go vet/test, npm/pnpm/yarn build/lint/test, pytest/ruff, cargo test sowie .agent/quality.json Custom Checks) auf dem Workspace aus und liefert strukturierte Pass/Fail-Ergebnisse als JSON.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"layerId": map[string]any{
						"type":        "string",
						"description": "Optionale Layer-ID zur Eingrenzung auf eine einzelne Ebene bei Multi-Layer-Workspaces.",
					},
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler Repository-Pfad innerhalb der Workspace-Grenzen.",
					},
					"detectOnly": map[string]any{
						"type":        "boolean",
						"description": "Optional: true erkennt nur Stack & geplante Quality-Checks ohne Befehle auszuführen (Standard: false).",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_diff_review",
				Category:    "Qualität & Review",
				Description: "Führt einen statischen Pre-Commit-Sicherheits- und Diff-Review-Scan (Secret-Leaks, geschützte Pfade, Debug-Reste, große/binäre Dateien) über Working-Tree, Staged-Index oder einen Commit-Bereich (range:A..B) aus.",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"scope": map[string]any{
						"type":        "string",
						"description": "Optionaler Diff-Bereich: 'working' (Standard: staged + unstaged + untracked), 'staged' (nur Index) oder 'range:<refA>..<refB>'.",
					},
					"layerId": map[string]any{
						"type":        "string",
						"description": "Optionale Layer-ID für Multi-Layer-Workspaces.",
					},
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler Repository-Pfad innerhalb der Workspace-Grenzen.",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_code_search",
				Category:    "Code-Suche",
				Description: "Schnelle Pure-Go-Volltext-, Regex- und Glob-Code-Suche über alle Workspace-Repositories (inkl. .gitignore/.agentignore- & Secret-Schutz) sowie optionaler TODO/FIXME/HACK/BUG-Marker-Scan (todos: true).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "Suchbegriff oder Regex-Muster (erforderlich wenn todos=false; optionaler Filter wenn todos=true).",
					},
					"regex": map[string]any{
						"type":        "boolean",
						"description": "Optional: true interpretiert query als regulären Ausdruck (Standard: false).",
					},
					"caseSensitive": map[string]any{
						"type":        "boolean",
						"description": "Optional: true aktiviert Groß-/Kleinschreibung (Standard: false).",
					},
					"pathGlob": map[string]any{
						"type":        "string",
						"description": "Optionaler Datei-Glob-Filter (z. B. '*.go', 'internal/**/*.go', 'frontend/**/*.ts').",
					},
					"contextLines": map[string]any{
						"type":        "integer",
						"description": "Optionale Anzahl Kontextzeilen vor und nach jedem Treffer (0–10).",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Optionale maximale Trefferanzahl (Standard: 100 für Suche, 200 für TODOs).",
					},
					"todos": map[string]any{
						"type":        "boolean",
						"description": "Optional: true scannt nach TODO/FIXME/HACK/BUG-Kommentaren statt normaler Textsuche.",
					},
					"layerId": map[string]any{
						"type":        "string",
						"description": "Optionale Layer-ID für Multi-Layer-Workspaces.",
					},
					"path": map[string]any{
						"type":        "string",
						"description": "Optionaler Repository-Pfad innerhalb der Workspace-Grenzen.",
					},
				},
			},
		},
		{
			Info: ToolInfo{
				Name:        "zenit_worktree_manage",
				Category:    "Git-Worktrees",
				Description: "Verwaltet Git-Worktrees vollständig: Diff inspizieren (diff), Branch sauber in den Haupt-Branch mergen (merge mit strategy/deleteAfterMerge/deleteBranch), Worktree entfernen (remove mit force/deleteBranch), verwaiste Metadaten bereinigen (prune) sowie sperren/entsperren (lock/unlock).",
			},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"description": "Auszuführende Aktion: diff, merge, remove, prune, lock oder unlock.",
						"enum":        []string{"diff", "merge", "remove", "prune", "lock", "unlock"},
					},
					"worktreePath": map[string]any{
						"type":        "string",
						"description": "Pfad, ID, Name oder Branch eines gelisteten Git-Worktrees (für diff, remove, lock, unlock oder als Branch-Lookup für merge).",
					},
					"path": map[string]any{
						"type":        "string",
						"description": "Alias für worktreePath.",
					},
					"name": map[string]any{
						"type":        "string",
						"description": "Optionaler Worktree-Name/Slug-Alias für worktreePath.",
					},
					"branch": map[string]any{
						"type":        "string",
						"description": "Quell-Branch für action='merge' (oder Worktree-Lookup für diff/remove/lock/unlock).",
					},
					"baseRef": map[string]any{
						"type":        "string",
						"description": "Optionale Basis-Ref für action='diff' (z. B. main oder HEAD~1).",
					},
					"maxBytes": map[string]any{
						"type":        "integer",
						"description": "Optionale maximale Diff-Größe in Bytes für action='diff'.",
					},
					"strategy": map[string]any{
						"type":        "string",
						"description": "Merge-Strategie für action='merge': no-ff (Standard), squash oder ff-only.",
						"enum":        []string{"no-ff", "squash", "ff-only"},
					},
					"forceDirtySource": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='merge': true erlaubt Merge trotz uncommitteter Änderungen im Quell-Worktree.",
					},
					"deleteAfterMerge": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='merge': true entfernt das verknüpfte Worktree nach erfolgreichem Merge.",
					},
					"deleteBranch": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='merge' und action='remove': true löscht den zugehörigen Branch.",
					},
					"commitMessage": map[string]any{
						"type":        "string",
						"description": "Optionale benutzerdefinierte Commit-Nachricht für action='merge' (no-ff oder squash).",
					},
					"force": map[string]any{
						"type":        "boolean",
						"description": "Optional für action='remove': true erzwingt das Entfernen (--force).",
					},
					"reason": map[string]any{
						"type":        "string",
						"description": "Optionaler Sperrgrund für action='lock'.",
					},
				},
				"required": []string{"action"},
			},
		},
	}
}

func (s *Server) callWave2Tool(ctx context.Context, name string, rawArgs json.RawMessage) (callToolResult, bool) {
	switch name {
	case "zenit_graph_api_connections":
		return s.toolGraphAPIConnections(rawArgs), true
	case "zenit_graph_federated":
		return s.toolGraphFederated(rawArgs), true
	case "zenit_subagents_manage":
		return s.toolSubagentsManage(rawArgs), true
	case "zenit_quality_run":
		return s.toolQualityRun(ctx, rawArgs), true
	case "zenit_diff_review":
		return s.toolDiffReview(ctx, rawArgs), true
	case "zenit_code_search":
		return s.toolCodeSearch(ctx, rawArgs), true
	case "zenit_worktree_manage":
		return s.toolWorktreeManage(ctx, rawArgs), true
	default:
		return callToolResult{}, false
	}
}
