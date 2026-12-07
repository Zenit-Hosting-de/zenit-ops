package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codeindex"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/quality"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/worktree"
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
						"description": "Optionaler Status-Filter für Endpunkte: matched, method_mismatch, broken_call, unused_route oder not_analyzed.",
						"enum":        []string{"matched", "method_mismatch", "broken_call", "unused_route", "not_analyzed"},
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
				Description: "Verwaltet konfigurierbare Subagent-Personas in .agent/agents/*.md: Auflisten (list), Built-in-Katalog abrufen (catalog) und fehlende Vorlagen installieren (install). Speichern (save), Entfernen (delete) und Überschreiben (overwrite) sind über MCP gesperrt und nur in der Zenit-Oberfläche möglich.",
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

// --- 1. zenit_graph_api_connections ---

func (s *Server) toolGraphAPIConnections(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Path         string `json:"path"`
		Federated    bool   `json:"federated"`
		Group        string `json:"group"`
		StatusFilter string `json:"statusFilter"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_api_connections: %v", err))
	}

	statusFilter := strings.ToLower(strings.TrimSpace(args.StatusFilter))
	switch statusFilter {
	case "", "matched", "method_mismatch", "broken_call", "unused_route", "not_analyzed":
	default:
		return toolError(fmt.Sprintf("Ungültiger statusFilter %q (erlaubt: matched, method_mismatch, broken_call, unused_route, not_analyzed).", args.StatusFilter))
	}

	groupFilter := strings.TrimSpace(args.Group)

	var connMap codegraph.APIConnectionMap
	mode := "single"

	if args.Federated && strings.TrimSpace(args.Path) == "" {
		if err := s.validateGraphWorkspace(); err != nil {
			return toolError(err.Error())
		}
		ws := s.resolveWorkspaceConfig()
		fed, err := codegraph.BuildFederatedGraph(ws, s.ensureGraphEngine())
		if err != nil {
			return toolError(fmt.Sprintf("Föderierter Graph für API-Verbindungen konnte nicht gebaut werden: %v", err))
		}
		connMap = codegraph.AnalyzeFederatedAPIConnections(fed)
		mode = "federated"
	} else {
		var targetPath string
		if p := strings.TrimSpace(args.Path); p != "" {
			resolved, err := s.resolveConfinedPath(p)
			if err != nil {
				return toolError(err.Error())
			}
			targetPath = resolved
		} else {
			if err := s.validateGraphWorkspace(); err != nil {
				return toolError(err.Error())
			}
			targetPath = s.workspacePath
		}
		g, err := s.loadGraphForPath(targetPath)
		if err != nil {
			return toolError(err.Error())
		}
		connMap = codegraph.AnalyzeAPIConnections(g, targetPath)
	}

	if connMap.Summary.Groups == nil {
		connMap.Summary.Groups = []codegraph.APIGroupSummary{}
	}
	if connMap.Endpoints == nil {
		connMap.Endpoints = []codegraph.APIEndpointConnection{}
	}
	if connMap.GraphNodes == nil {
		connMap.GraphNodes = []codegraph.GraphNode{}
	}
	if connMap.GraphEdges == nil {
		connMap.GraphEdges = []codegraph.GraphEdge{}
	}

	filteredEndpoints := connMap.Endpoints
	if groupFilter != "" || statusFilter != "" {
		lowerGroup := strings.ToLower(groupFilter)
		filtered := make([]codegraph.APIEndpointConnection, 0, len(connMap.Endpoints))
		for _, ep := range connMap.Endpoints {
			if statusFilter != "" && !strings.EqualFold(ep.Status, statusFilter) {
				continue
			}
			if lowerGroup != "" {
				gMatch := strings.EqualFold(ep.Group, groupFilter) ||
					strings.Contains(strings.ToLower(ep.Group), lowerGroup) ||
					strings.HasPrefix(strings.ToLower(ep.NormPath), lowerGroup) ||
					strings.HasPrefix(strings.ToLower(ep.Path), lowerGroup)
				if !gMatch {
					continue
				}
			}
			filtered = append(filtered, ep)
		}
		filteredEndpoints = filtered
	}

	return toolSuccessJSON(map[string]any{
		"mode":                  mode,
		"federated":             mode == "federated",
		"groupFilter":           groupFilter,
		"statusFilter":          statusFilter,
		"filteredEndpointCount": len(filteredEndpoints),
		"summary":               connMap.Summary,
		"endpoints":             filteredEndpoints,
		"graphNodes":            connMap.GraphNodes,
		"graphEdges":            connMap.GraphEdges,
	})
}

// --- 2. zenit_graph_federated ---

type federatedLayerDigest struct {
	LayerID        string         `json:"layerId"`
	LayerName      string         `json:"layerName"`
	RootPath       string         `json:"rootPath"`
	FileCount      int            `json:"fileCount"`
	NodeCount      int            `json:"nodeCount"`
	EdgeCount      int            `json:"edgeCount"`
	SubsystemCount int            `json:"subsystemCount"`
	Languages      map[string]int `json:"languages"`
	HealthScore    int            `json:"healthScore,omitempty"`
	HealthGrade    string         `json:"healthGrade,omitempty"`
}

type federatedHealthDigest struct {
	HealthScore      int                             `json:"healthScore"`
	HealthGrade      string                          `json:"healthGrade"`
	CycleCount       int                             `json:"cycleCount"`
	Cycles           []codegraph.DependencyCycle     `json:"cycles"`
	TestCoverageHint float64                         `json:"testCoverageHint"`
	OrphanCount      int                             `json:"orphanCount"`
	Findings         []codegraph.ArchitectureFinding `json:"findings"`
	TopPageRank      []codegraph.GraphNode           `json:"topPageRank"`
	Subsystems       []codegraph.SubsystemMetric     `json:"subsystems"`
}

func (s *Server) toolGraphFederated(rawArgs json.RawMessage) callToolResult {
	var args struct {
		WorkspaceIDs  []string `json:"workspaceIds"`
		AllWorkspaces bool     `json:"allWorkspaces"`
		ImpactTarget  string   `json:"impactTarget"`
		MaxDepth      int      `json:"maxDepth"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_federated: %v", err))
	}
	if args.MaxDepth < 0 {
		return toolError("Parameter 'maxDepth' darf nicht negativ sein.")
	}

	eng := s.ensureGraphEngine()
	var (
		fed *codegraph.FederatedGraphSummary
		err error
	)

	cleanedIDs := make([]string, 0, len(args.WorkspaceIDs))
	for _, id := range args.WorkspaceIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			cleanedIDs = append(cleanedIDs, trimmed)
		}
	}

	if args.AllWorkspaces || len(cleanedIDs) > 0 {
		var cfgStore *config.Store
		if strings.TrimSpace(s.dataDir) != "" {
			cfgStore, err = config.NewStore(s.dataDir)
			if err != nil {
				return toolError(fmt.Sprintf("Config-Store konnte nicht geöffnet werden: %v", err))
			}
		}

		workspaces := make([]config.Workspace, 0)
		if args.AllWorkspaces {
			if cfgStore != nil {
				workspaces = cfgStore.ListWorkspaces()
			}
			if len(workspaces) == 0 && strings.TrimSpace(s.workspacePath) != "" {
				workspaces = append(workspaces, s.resolveWorkspaceConfig())
			}
		} else {
			for _, id := range cleanedIDs {
				var found bool
				if cfgStore != nil {
					if ws, ok := cfgStore.GetWorkspace(id); ok {
						workspaces = append(workspaces, ws)
						found = true
					}
				}
				if !found && id == s.workspaceID && strings.TrimSpace(s.workspacePath) != "" {
					workspaces = append(workspaces, s.resolveWorkspaceConfig())
					found = true
				}
				if !found {
					return toolError(fmt.Sprintf("Workspace %q nicht gefunden.", id))
				}
			}
		}

		if len(workspaces) == 0 {
			return toolError("Keine Workspaces für Multi-Workspace-Graph gefunden.")
		}
		fed, err = codegraph.BuildMultiWorkspaceGraph(workspaces, eng)
	} else {
		if err := s.validateGraphWorkspace(); err != nil {
			return toolError(err.Error())
		}
		ws := s.resolveWorkspaceConfig()
		fed, err = codegraph.BuildFederatedGraph(ws, eng)
	}
	if err != nil {
		return toolError(fmt.Sprintf("Föderierter Code-Graph konnte nicht erstellt werden: %v", err))
	}

	layers := make([]federatedLayerDigest, 0, len(fed.Layers))
	for _, lg := range fed.Layers {
		langs := lg.Languages
		if langs == nil {
			langs = map[string]int{}
		}
		item := federatedLayerDigest{
			LayerID:        lg.LayerID,
			LayerName:      lg.LayerName,
			RootPath:       lg.RootPath,
			FileCount:      lg.FileCount,
			NodeCount:      lg.NodeCount,
			EdgeCount:      lg.EdgeCount,
			SubsystemCount: lg.SubsystemCount,
			Languages:      langs,
		}
		if lg.Analytics != nil {
			item.HealthScore = lg.Analytics.HealthScore
			item.HealthGrade = lg.Analytics.HealthGrade
		}
		layers = append(layers, item)
	}

	projectMatrix := fed.ProjectMatrix
	if projectMatrix == nil {
		projectMatrix = []codegraph.ProjectDependencyLink{}
	}
	crossLinks := fed.CrossLayerLinks
	if crossLinks == nil {
		crossLinks = []codegraph.CrossLayerLink{}
	}
	wsIDs := fed.WorkspaceIDs
	if wsIDs == nil {
		wsIDs = []string{}
	}

	var unifiedHealth *federatedHealthDigest
	if fed.Unified != nil && fed.Unified.Analytics != nil {
		an := fed.Unified.Analytics
		cycles := an.Cycles
		if cycles == nil {
			cycles = []codegraph.DependencyCycle{}
		}
		findings := an.Findings
		if findings == nil {
			findings = []codegraph.ArchitectureFinding{}
		}
		topPR := an.TopPageRank
		if topPR == nil {
			topPR = []codegraph.GraphNode{}
		}
		subsystems := an.Subsystems
		if subsystems == nil {
			subsystems = []codegraph.SubsystemMetric{}
		}
		unifiedHealth = &federatedHealthDigest{
			HealthScore:      an.HealthScore,
			HealthGrade:      an.HealthGrade,
			CycleCount:       an.CycleCount,
			Cycles:           cycles,
			TestCoverageHint: an.TestCoverageHint,
			OrphanCount:      len(an.Orphans),
			Findings:         findings,
			TopPageRank:      topPR,
			Subsystems:       subsystems,
		}
	}

	resp := map[string]any{
		"workspaceId":     fed.WorkspaceID,
		"workspaceName":   fed.WorkspaceName,
		"workspaceIds":    wsIDs,
		"generatedAt":     fed.GeneratedAt,
		"layerCount":      fed.LayerCount,
		"totalFiles":      fed.TotalFiles,
		"totalNodes":      fed.TotalNodes,
		"totalEdges":      fed.TotalEdges,
		"layers":          layers,
		"projectMatrix":   projectMatrix,
		"crossLayerLinks": crossLinks,
		"unifiedHealth":   unifiedHealth,
	}
	if fed.APIConnections != nil {
		resp["apiConnectionsSummary"] = fed.APIConnections.Summary
	}

	if impactTarget := strings.TrimSpace(args.ImpactTarget); impactTarget != "" {
		impact := codegraph.SimulateFederatedImpact(fed, impactTarget, args.MaxDepth)
		resp["impact"] = impact
	}

	return toolSuccessJSON(resp)
}

// --- 3. zenit_subagents_manage ---

func (s *Server) toolSubagentsManage(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Action          string               `json:"action"`
		Category        string               `json:"category"`
		TemplateID      string               `json:"templateId"`
		TemplateIDs     []string             `json:"templateIds"`
		Overwrite       bool                 `json:"overwrite"`
		ID              string               `json:"id"`
		Name            string               `json:"name"`
		Ref             string               `json:"ref"`
		Spec            *config.SubagentSpec `json:"spec"`
		Title           string               `json:"title"`
		Description     string               `json:"description"`
		Icon            string               `json:"icon"`
		Tags            []string             `json:"tags"`
		DefaultPrompt   string               `json:"defaultPrompt"`
		Tier            string               `json:"tier"`
		Access          string               `json:"access"`
		Worktree        bool                 `json:"worktree"`
		Provider        string               `json:"provider"`
		Model           string               `json:"model"`
		Effort          string               `json:"effort"`
		Rules           []string             `json:"rules"`
		AllowedMCPTools []string             `json:"allowedMcpTools"`
		MaxTokens       int64                `json:"maxTokens"`
		TimeoutSec      int                  `json:"timeoutSec"`
		EscalateOnRetry bool                 `json:"escalateOnRetry"`
		Body            string               `json:"body"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_subagents_manage: %v", err))
	}
	if strings.TrimSpace(s.workspacePath) == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad darf nicht verwaltet werden.")
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "list"
	}
	// Personas carry other agents' guardrails (access, allowedMcpTools, provider); an agent must not rewrite them.
	if action == "save" || action == "delete" || (action == "install" && args.Overwrite) {
		return toolError(fmt.Sprintf("zenit_subagents_manage action=%q ist über MCP nicht erlaubt, weil Personas Zugriffsstufe, erlaubte MCP-Tools und Provider anderer Agenten festlegen. Bitte Personas selbst in der Zenit-Oberfläche (Subagents) bearbeiten.", action))
	}

	switch action {
	case "list":
		agents, err := config.ListSubagents(s.workspacePath)
		if err != nil {
			return toolError(fmt.Sprintf("Subagents konnten nicht geladen werden: %v", err))
		}
		specs := make([]config.SubagentSpec, 0, len(agents))
		for _, a := range agents {
			if a.Spec != nil {
				specs = append(specs, *a.Spec)
			}
		}
		return toolSuccessJSON(map[string]any{
			"action":        action,
			"workspaceId":   s.workspaceID,
			"workspacePath": s.workspacePath,
			"count":         len(specs),
			"agents":        specs,
		})

	case "catalog":
		catFilter := strings.ToLower(strings.TrimSpace(args.Category))
		installedIDs := make(map[string]bool)
		if existing, err := config.ListSubagents(s.workspacePath); err == nil {
			for _, a := range existing {
				if a.Spec != nil && a.Spec.ID != "" {
					installedIDs[strings.ToLower(a.Spec.ID)] = true
				}
			}
		}

		type catalogItem struct {
			config.SubagentTemplate
			Installed bool `json:"installed"`
		}
		rawCatalog := config.BuiltinSubagentCatalog()
		items := make([]catalogItem, 0, len(rawCatalog))
		for _, tpl := range rawCatalog {
			if catFilter != "" && !strings.EqualFold(tpl.Category, catFilter) {
				continue
			}
			items = append(items, catalogItem{
				SubagentTemplate: tpl,
				Installed:        installedIDs[strings.ToLower(tpl.ID)],
			})
		}
		return toolSuccessJSON(map[string]any{
			"action":     action,
			"category":   catFilter,
			"categories": config.SubagentCategories(),
			"count":      len(items),
			"templates":  items,
		})

	case "install":
		ids := make([]string, 0, len(args.TemplateIDs)+1)
		for _, tid := range args.TemplateIDs {
			if trimmed := strings.TrimSpace(tid); trimmed != "" {
				ids = append(ids, trimmed)
			}
		}
		singleID := strings.TrimSpace(args.TemplateID)
		if singleID == "" && len(ids) == 0 {
			singleID = firstNonEmptyString(args.ID, args.Name)
		}

		if len(ids) > 0 || strings.EqualFold(singleID, "all") || singleID == "*" || strings.EqualFold(singleID, "recommended") {
			if singleID != "" {
				ids = append([]string{singleID}, ids...)
			}
			installed, err := config.InstallSubagentBundle(s.workspacePath, ids, args.Overwrite)
			if err != nil {
				return toolError(fmt.Sprintf("Subagent-Vorlagen konnten nicht installiert werden: %v", err))
			}
			if installed == nil {
				installed = []config.SubagentSpec{}
			}
			return toolSuccessJSON(map[string]any{
				"action":    action,
				"count":     len(installed),
				"installed": installed,
			})
		}

		if singleID == "" {
			return toolError("Parameter 'templateId' oder 'templateIds' ist für action='install' erforderlich.")
		}
		spec, err := config.InstallSubagentTemplate(s.workspacePath, singleID, args.Overwrite)
		if err != nil {
			return toolError(fmt.Sprintf("Subagent-Vorlage %q konnte nicht installiert werden: %v", singleID, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":    action,
			"installed": spec,
		})

	case "save":
		var spec config.SubagentSpec
		if args.Spec != nil {
			spec = *args.Spec
		}
		if strings.TrimSpace(args.ID) != "" {
			spec.ID = strings.TrimSpace(args.ID)
		}
		if strings.TrimSpace(args.Name) != "" {
			spec.Name = strings.TrimSpace(args.Name)
		}
		if strings.TrimSpace(args.Title) != "" {
			spec.Title = strings.TrimSpace(args.Title)
		}
		if strings.TrimSpace(args.Description) != "" {
			spec.Description = strings.TrimSpace(args.Description)
		}
		if strings.TrimSpace(args.Category) != "" {
			spec.Category = strings.TrimSpace(args.Category)
		}
		if strings.TrimSpace(args.Icon) != "" {
			spec.Icon = strings.TrimSpace(args.Icon)
		}
		if len(args.Tags) > 0 {
			spec.Tags = args.Tags
		}
		if strings.TrimSpace(args.DefaultPrompt) != "" {
			spec.DefaultPrompt = strings.TrimSpace(args.DefaultPrompt)
		}
		if strings.TrimSpace(args.Tier) != "" {
			spec.Tier = strings.TrimSpace(args.Tier)
		}
		if strings.TrimSpace(args.Access) != "" {
			spec.Access = strings.TrimSpace(args.Access)
		}
		if args.Worktree {
			spec.Worktree = true
		}
		if strings.TrimSpace(args.Provider) != "" {
			spec.Provider = strings.TrimSpace(args.Provider)
		}
		if strings.TrimSpace(args.Model) != "" {
			spec.Model = strings.TrimSpace(args.Model)
		}
		if strings.TrimSpace(args.Effort) != "" {
			spec.Effort = strings.TrimSpace(args.Effort)
		}
		if len(args.Rules) > 0 {
			spec.Rules = args.Rules
		}
		if len(args.AllowedMCPTools) > 0 {
			spec.AllowedMCPTools = args.AllowedMCPTools
		}
		if args.MaxTokens > 0 {
			spec.MaxTokens = args.MaxTokens
		}
		if args.TimeoutSec > 0 {
			spec.TimeoutSec = min(args.TimeoutSec, 86400)
		}
		if args.EscalateOnRetry {
			spec.EscalateOnRetry = true
		}
		if strings.TrimSpace(args.Body) != "" {
			spec.Body = args.Body
		}

		saved, err := config.SaveSubagentSpec(s.workspacePath, spec)
		if err != nil {
			return toolError(fmt.Sprintf("Subagent konnte nicht gespeichert werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"saved":  saved,
		})

	case "delete":
		ref := firstNonEmptyString(args.ID, args.Name, args.Ref)
		if ref == "" {
			return toolError("Parameter 'id' (oder 'name') ist für action='delete' erforderlich.")
		}
		if err := config.DeleteSubagentSpec(s.workspacePath, ref); err != nil {
			return toolError(fmt.Sprintf("Subagent %q konnte nicht gelöscht werden: %v", ref, err))
		}
		return toolSuccessJSON(map[string]any{
			"action":  action,
			"ok":      true,
			"deleted": ref,
		})

	default:
		return toolError(fmt.Sprintf("Unbekannte Aktion %q für zenit_subagents_manage (erlaubt: list, catalog, install, save, delete).", args.Action))
	}
}

// --- 4. zenit_quality_run ---

func (s *Server) resolveScopedWorkspace(explicitPath string) (config.Workspace, error) {
	if p := strings.TrimSpace(explicitPath); p != "" {
		resolved, err := s.resolveConfinedPath(p)
		if err != nil {
			return config.Workspace{}, err
		}
		return config.Workspace{
			ID:   s.workspaceID,
			Name: filepath.Base(resolved),
			Path: resolved,
		}, nil
	}
	if strings.TrimSpace(s.workspacePath) == "" {
		return config.Workspace{}, fmt.Errorf("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return config.Workspace{}, fmt.Errorf("Geschützter Pfad darf nicht verarbeitet werden.")
	}
	return s.resolveWorkspaceConfig(), nil
}

func (s *Server) toolQualityRun(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		LayerID    string `json:"layerId"`
		Path       string `json:"path"`
		DetectOnly bool   `json:"detectOnly"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_quality_run: %v", err))
	}

	ws, err := s.resolveScopedWorkspace(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	if args.DetectOnly {
		stack, planned := quality.DetectChecks(ws.Path, "")
		if planned == nil {
			planned = []quality.PlannedCheck{}
		}
		return toolSuccessJSON(map[string]any{
			"workspaceId":   ws.ID,
			"workspaceName": ws.Name,
			"repoPath":      ws.Path,
			"detectOnly":    true,
			"stack":         stack,
			"checks":        planned,
		})
	}

	rep, runErr := quality.RunWorkspace(ensureContext(ctx), s.dataDir, ws, strings.TrimSpace(args.LayerID))
	if runErr != nil && rep == nil {
		return toolError(fmt.Sprintf("Quality-Gate fehlgeschlagen: %v", runErr))
	}
	if rep.Checks == nil {
		rep.Checks = []quality.CheckResult{}
	}
	return toolSuccessJSON(rep)
}

// --- 5. zenit_diff_review ---

func (s *Server) toolDiffReview(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Scope   string `json:"scope"`
		LayerID string `json:"layerId"`
		Path    string `json:"path"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_diff_review: %v", err))
	}

	ws, err := s.resolveScopedWorkspace(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	rep, _, err := reviewer.ScanWorkspaceWithOptions(ensureContext(ctx), ws, reviewer.ScanOptions{
		LayerFilter: strings.TrimSpace(args.LayerID),
		Scope:       strings.TrimSpace(args.Scope),
	})
	if err != nil {
		return toolError(fmt.Sprintf("Diff-Review fehlgeschlagen: %v", err))
	}
	if rep.Findings == nil {
		rep.Findings = []reviewer.Finding{}
	}
	return toolSuccessJSON(rep)
}

// --- 6. zenit_code_search ---

func (s *Server) buildCodeIndexTargets(explicitPath, layerFilter string) ([]codeindex.RepoTarget, error) {
	if p := strings.TrimSpace(explicitPath); p != "" {
		resolved, err := s.resolveConfinedPath(p)
		if err != nil {
			return nil, err
		}
		return []codeindex.RepoTarget{
			{
				LayerID:   "custom",
				LayerName: filepath.Base(resolved),
				RepoPath:  resolved,
			},
		}, nil
	}
	if strings.TrimSpace(s.workspacePath) == "" {
		return nil, fmt.Errorf("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return nil, fmt.Errorf("Geschützter Pfad darf nicht durchsucht werden.")
	}

	ws := s.resolveWorkspaceConfig()
	filter := strings.TrimSpace(layerFilter)

	if len(ws.Layers) > 0 {
		targets := make([]codeindex.RepoTarget, 0, len(ws.Layers))
		seen := make(map[string]bool, len(ws.Layers))
		for _, layer := range ws.Layers {
			if filter != "" && !strings.EqualFold(layer.ID, filter) && !strings.EqualFold(layer.Name, filter) {
				continue
			}
			lp := strings.TrimSpace(config.ExpandHomePath(layer.Path))
			if lp == "" {
				continue
			}
			if !filepath.IsAbs(lp) {
				lp = filepath.Join(ws.Path, lp)
			}
			clean := filepath.Clean(lp)
			if isProtectedPath(clean) || seen[clean] {
				continue
			}
			seen[clean] = true
			name := strings.TrimSpace(layer.Name)
			if name == "" {
				name = layer.ID
			}
			targets = append(targets, codeindex.RepoTarget{
				LayerID:   layer.ID,
				LayerName: name,
				RepoPath:  clean,
			})
		}
		if filter != "" && len(targets) == 0 {
			return nil, fmt.Errorf("Layer %q im Workspace nicht gefunden.", filter)
		}
		if len(targets) > 0 {
			return targets, nil
		}
	}

	name := strings.TrimSpace(ws.Name)
	if name == "" {
		name = filepath.Base(ws.Path)
	}
	return []codeindex.RepoTarget{
		{
			LayerID:   "workspace",
			LayerName: name,
			RepoPath:  ws.Path,
		},
	}, nil
}

func (s *Server) toolCodeSearch(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Query         string `json:"query"`
		Regex         bool   `json:"regex"`
		CaseSensitive bool   `json:"caseSensitive"`
		PathGlob      string `json:"pathGlob"`
		ContextLines  int    `json:"contextLines"`
		Limit         int    `json:"limit"`
		Todos         bool   `json:"todos"`
		LayerID       string `json:"layerId"`
		Path          string `json:"path"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_code_search: %v", err))
	}
	if args.Limit < 0 {
		return toolError("Parameter 'limit' darf nicht negativ sein.")
	}
	if args.ContextLines < 0 {
		return toolError("Parameter 'contextLines' darf nicht negativ sein.")
	}

	targets, err := s.buildCodeIndexTargets(args.Path, args.LayerID)
	if err != nil {
		return toolError(err.Error())
	}

	runCtx := ensureContext(ctx)
	query := strings.TrimSpace(args.Query)
	pathGlob := strings.TrimSpace(args.PathGlob)

	if args.Todos {
		todos, err := codeindex.ScanTodos(runCtx, targets, args.Limit)
		if err != nil {
			return toolError(fmt.Sprintf("TODO-Scan fehlgeschlagen: %v", err))
		}
		if todos == nil {
			todos = []codeindex.TodoItem{}
		}
		if query != "" || pathGlob != "" {
			var queryRe *regexp.Regexp
			if query != "" && args.Regex {
				pat := query
				if !args.CaseSensitive && !strings.HasPrefix(pat, "(?i)") {
					pat = "(?i)" + pat
				}
				queryRe, err = regexp.Compile(pat)
				if err != nil {
					return toolError(fmt.Sprintf("Ungültiger Regex %q: %v", query, err))
				}
			}
			lowerQuery := strings.ToLower(query)
			filtered := make([]codeindex.TodoItem, 0, len(todos))
			for _, item := range todos {
				if pathGlob != "" {
					matchedBase, _ := filepath.Match(pathGlob, filepath.Base(item.File))
					matchedFull, _ := filepath.Match(pathGlob, filepath.ToSlash(item.File))
					if !matchedBase && !matchedFull {
						continue
					}
				}
				if query != "" {
					haystack := item.Kind + " " + item.Text + " " + item.File
					if queryRe != nil {
						if !queryRe.MatchString(haystack) {
							continue
						}
					} else if args.CaseSensitive {
						if !strings.Contains(haystack, query) {
							continue
						}
					} else {
						if !strings.Contains(strings.ToLower(haystack), lowerQuery) {
							continue
						}
					}
				}
				filtered = append(filtered, item)
			}
			todos = filtered
		}
		return toolSuccessJSON(map[string]any{
			"mode":     "todos",
			"query":    query,
			"pathGlob": pathGlob,
			"count":    len(todos),
			"todos":    todos,
		})
	}

	if query == "" {
		return toolError("Parameter 'query' ist erforderlich (oder 'todos: true' für TODO/FIXME-Scan).")
	}

	matches, err := codeindex.SearchReposWithOptions(runCtx, targets, codeindex.SearchOptions{
		Query:         query,
		Limit:         args.Limit,
		Regex:         args.Regex,
		CaseSensitive: args.CaseSensitive,
		PathGlob:      pathGlob,
		ContextLines:  args.ContextLines,
	})
	if err != nil {
		return toolError(fmt.Sprintf("Code-Suche fehlgeschlagen: %v", err))
	}
	if matches == nil {
		matches = []codeindex.SearchMatch{}
	}

	return toolSuccessJSON(map[string]any{
		"mode":          "search",
		"query":         query,
		"regex":         args.Regex,
		"caseSensitive": args.CaseSensitive,
		"pathGlob":      pathGlob,
		"count":         len(matches),
		"matches":       matches,
	})
}

// --- 7. zenit_worktree_manage ---

func (s *Server) resolveListedWorktree(ctx context.Context, ref string) (worktree.WorktreeInfo, error) {
	needle := strings.TrimSpace(ref)
	if needle == "" {
		return worktree.WorktreeInfo{}, fmt.Errorf("Parameter 'worktreePath' (oder 'branch'/'name') ist erforderlich.")
	}
	if isProtectedPath(needle) {
		return worktree.WorktreeInfo{}, fmt.Errorf("Geschützter Pfad ist für Worktree-Operationen nicht erlaubt.")
	}

	listResp, err := worktree.List(ctx, s.dataDir, s.workspaceID, s.workspacePath)
	if err != nil {
		return worktree.WorktreeInfo{}, fmt.Errorf("Git-Worktrees konnten nicht ermittelt werden: %v", err)
	}

	needleAbs, needleResolved := canonicalMatchVariants(needle)

	for _, wt := range listResp.Worktrees {
		wtAbs, wtResolved := canonicalMatchVariants(wt.Path)
		if wt.Path == needle || (needleAbs != "" && wtAbs == needleAbs) || (needleResolved != "" && wtResolved == needleResolved) {
			return wt, nil
		}
	}
	for _, wt := range listResp.Worktrees {
		if strings.EqualFold(wt.ID, needle) || strings.EqualFold(wt.Branch, needle) || strings.EqualFold(filepath.Base(wt.Path), needle) {
			return wt, nil
		}
	}
	return worktree.WorktreeInfo{}, fmt.Errorf("Worktree %q wurde im Repository %s nicht gefunden.", needle, s.workspacePath)
}

func (s *Server) toolWorktreeManage(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Action           string `json:"action"`
		WorktreePath     string `json:"worktreePath"`
		Path             string `json:"path"`
		Name             string `json:"name"`
		ID               string `json:"id"`
		Branch           string `json:"branch"`
		SourceBranch     string `json:"sourceBranch"`
		BaseRef          string `json:"baseRef"`
		MaxBytes         int    `json:"maxBytes"`
		Strategy         string `json:"strategy"`
		ForceDirtySource bool   `json:"forceDirtySource"`
		DeleteAfterMerge bool   `json:"deleteAfterMerge"`
		DeleteBranch     bool   `json:"deleteBranch"`
		CommitMessage    string `json:"commitMessage"`
		Force            bool   `json:"force"`
		Reason           string `json:"reason"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_worktree_manage: %v", err))
	}
	if strings.TrimSpace(s.workspacePath) == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad darf nicht verwaltet werden.")
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		return toolError("Parameter 'action' ist erforderlich (diff, merge, remove, prune, lock, unlock).")
	}

	runCtx := ensureContext(ctx)
	wtRef := firstNonEmptyString(args.WorktreePath, args.Path, args.Name, args.ID, args.Branch)

	switch action {
	case "diff":
		if args.MaxBytes < 0 {
			return toolError("Parameter 'maxBytes' darf nicht negativ sein.")
		}
		wt, err := s.resolveListedWorktree(runCtx, wtRef)
		if err != nil {
			return toolError(err.Error())
		}
		var (
			summary worktree.DiffSummary
			diffErr error
		)
		if baseRef := strings.TrimSpace(args.BaseRef); baseRef != "" {
			summary, diffErr = worktree.DiffAgainst(runCtx, wt.Path, baseRef, args.MaxBytes)
		} else {
			summary, diffErr = worktree.Diff(runCtx, wt.Path, args.MaxBytes)
		}
		if diffErr != nil {
			return toolError(fmt.Sprintf("Worktree-Diff fehlgeschlagen: %v", diffErr))
		}
		if summary.ChangedFiles == nil {
			summary.ChangedFiles = []string{}
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"diff":   summary,
		})

	case "merge":
		sourceBranch := firstNonEmptyString(args.SourceBranch, args.Branch)
		if sourceBranch == "" && wtRef != "" {
			wt, err := s.resolveListedWorktree(runCtx, wtRef)
			if err != nil {
				return toolError(err.Error())
			}
			sourceBranch = strings.TrimSpace(wt.Branch)
		}
		if sourceBranch == "" {
			return toolError("Parameter 'branch' (oder 'worktreePath') ist für action='merge' erforderlich.")
		}
		res, err := worktree.MergeIntoMain(runCtx, s.workspacePath, sourceBranch, worktree.MergeOptions{
			Strategy:         strings.TrimSpace(args.Strategy),
			ForceDirtySource: args.ForceDirtySource,
			DeleteAfterMerge: args.DeleteAfterMerge,
			DeleteBranch:     args.DeleteBranch,
			CommitMessage:    strings.TrimSpace(args.CommitMessage),
		})
		if err != nil {
			return toolError(fmt.Sprintf("Worktree-Merge fehlgeschlagen: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"result": res,
		})

	case "remove":
		wt, err := s.resolveListedWorktree(runCtx, wtRef)
		if err != nil {
			return toolError(err.Error())
		}
		if wt.IsMain {
			return toolError("Haupt-Worktree darf nicht entfernt werden.")
		}
		if err := worktree.Remove(runCtx, s.workspacePath, wt.Path, args.Force, worktree.RemoveOptions{
			DeleteBranch: args.DeleteBranch,
		}); err != nil {
			return toolError(fmt.Sprintf("Worktree konnte nicht entfernt werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action":       action,
			"ok":           true,
			"worktreePath": wt.Path,
			"branch":       wt.Branch,
			"force":        args.Force,
			"deleteBranch": args.DeleteBranch,
		})

	case "prune":
		out, err := worktree.Prune(runCtx, s.workspacePath)
		if err != nil {
			return toolError(fmt.Sprintf("Worktree-Prune fehlgeschlagen: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action": action,
			"ok":     true,
			"output": out,
		})

	case "lock":
		wt, err := s.resolveListedWorktree(runCtx, wtRef)
		if err != nil {
			return toolError(err.Error())
		}
		if wt.IsMain {
			return toolError("Haupt-Worktree kann nicht gesperrt werden.")
		}
		reason := strings.TrimSpace(args.Reason)
		if err := worktree.LockWorktree(runCtx, s.workspacePath, wt.Path, reason); err != nil {
			return toolError(fmt.Sprintf("Worktree konnte nicht gesperrt werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action":       action,
			"ok":           true,
			"worktreePath": wt.Path,
			"branch":       wt.Branch,
			"reason":       reason,
			"lockedAt":     time.Now().UTC(),
		})

	case "unlock":
		wt, err := s.resolveListedWorktree(runCtx, wtRef)
		if err != nil {
			return toolError(err.Error())
		}
		if wt.IsMain {
			return toolError("Haupt-Worktree kann nicht entsperrt werden.")
		}
		if err := worktree.UnlockWorktree(runCtx, s.workspacePath, wt.Path); err != nil {
			return toolError(fmt.Sprintf("Worktree konnte nicht entsperrt werden: %v", err))
		}
		return toolSuccessJSON(map[string]any{
			"action":       action,
			"ok":           true,
			"worktreePath": wt.Path,
			"branch":       wt.Branch,
		})

	default:
		return toolError(fmt.Sprintf("Unbekannte Aktion %q für zenit_worktree_manage (erlaubt: diff, merge, remove, prune, lock, unlock).", args.Action))
	}
}
