package mcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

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
	case "", "matched", "method_mismatch", "broken_call", "unused_route":
	default:
		return toolError(fmt.Sprintf("Ungültiger statusFilter %q (erlaubt: matched, method_mismatch, broken_call, unused_route).", args.StatusFilter))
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
