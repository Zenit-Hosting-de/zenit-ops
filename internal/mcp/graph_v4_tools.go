package mcp

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
)

type graphGQLResponse struct {
	Result  codegraph.GQLResult   `json:"result"`
	Presets []codegraph.GQLPreset `json:"presets"`
}

func (s *Server) toolGraphGQL(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Query string `json:"query"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_gql: %v", err))
	}

	g, idx, err := s.loadGraphV2Indexed()
	if err != nil {
		return toolError(err.Error())
	}

	res := codegraph.ExecuteGQL(g, idx, strings.TrimSpace(args.Query))
	if res.ParsedTerms == nil {
		res.ParsedTerms = []string{}
	}
	if res.Nodes == nil {
		res.Nodes = []codegraph.GraphNode{}
	}
	if res.Edges == nil {
		res.Edges = []codegraph.GraphEdge{}
	}

	presets := codegraph.DefaultGQLPresets()
	if presets == nil {
		presets = []codegraph.GQLPreset{}
	}

	return toolSuccessJSON(graphGQLResponse{
		Result:  res,
		Presets: presets,
	})
}

func (s *Server) toolGraphContracts(rawArgs json.RawMessage) callToolResult {
	var args struct{}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_contracts: %v", err))
	}

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	report := codegraph.AnalyzeContractDrift(g, s.workspacePath)
	if report.BrokenCalls == nil {
		report.BrokenCalls = []codegraph.ContractLink{}
	}
	if report.UnusedRoutes == nil {
		report.UnusedRoutes = []codegraph.ContractLink{}
	}
	if report.MatchedContracts == nil {
		report.MatchedContracts = []codegraph.ContractLink{}
	}
	return toolSuccessJSON(report)
}

func (s *Server) toolGraphPlan(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Task       string   `json:"task"`
		FocusFiles []string `json:"focusFiles"`
		MaxSteps   int      `json:"maxSteps"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_plan: %v", err))
	}

	task := strings.TrimSpace(args.Task)
	if task == "" {
		return toolError("Parameter 'task' ist erforderlich.")
	}
	if args.MaxSteps < 0 {
		return toolError("Parameter 'maxSteps' darf nicht negativ sein.")
	}

	focusFiles := make([]string, 0, len(args.FocusFiles))
	for _, f := range args.FocusFiles {
		if trimmed := strings.TrimSpace(f); trimmed != "" {
			focusFiles = append(focusFiles, trimmed)
		}
	}

	g, idx, err := s.loadGraphV2Indexed()
	if err != nil {
		return toolError(err.Error())
	}

	plan := codegraph.PlanTaskFromGraph(g, idx, s.workspacePath, task, focusFiles, args.MaxSteps)
	if plan.Steps == nil {
		plan.Steps = []codegraph.TaskPlanStep{}
	}
	if plan.AffectedRoutes == nil {
		plan.AffectedRoutes = []string{}
	}
	if plan.AffectedTests == nil {
		plan.AffectedTests = []string{}
	}
	if plan.CoChangeChecklist == nil {
		plan.CoChangeChecklist = []string{}
	}
	if plan.RecommendedCmds == nil {
		plan.RecommendedCmds = []string{}
	}
	return toolSuccessJSON(plan)
}

func (s *Server) toolGraphAlerts(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Refresh bool `json:"refresh"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_alerts: %v", err))
	}

	if err := s.validateGraphWorkspace(); err != nil {
		return toolError(err.Error())
	}

	eng := s.ensureGraphEngine()
	if args.Refresh {
		if _, err := eng.Rebuild(s.workspacePath); err != nil {
			return toolError(fmt.Sprintf("Code-Graph konnte nicht neu aufgebaut werden: %v", err))
		}
	}

	report, err := eng.RunBackgroundIntelSweep(s.workspacePath)
	if err != nil {
		return toolError(fmt.Sprintf("Background-Intel-Sweep fehlgeschlagen: %v", err))
	}
	if report.Alerts == nil {
		report.Alerts = []codegraph.BackgroundAlert{}
	}
	if report.UntestedHotspots == nil {
		report.UntestedHotspots = []codegraph.GraphNode{}
	}
	return toolSuccessJSON(report)
}

func (s *Server) toolGraphCallchain(rawArgs json.RawMessage) callToolResult {
	var args struct {
		From     string `json:"from"`
		To       string `json:"to"`
		MaxPaths int    `json:"maxPaths"`
		MaxHops  int    `json:"maxHops"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_callchain: %v", err))
	}

	from := strings.TrimSpace(args.From)
	to := strings.TrimSpace(args.To)
	if from == "" || to == "" {
		return toolError("Parameter 'from' und 'to' sind erforderlich.")
	}
	if args.MaxPaths < 0 {
		return toolError("Parameter 'maxPaths' darf nicht negativ sein.")
	}
	if args.MaxHops < 0 {
		return toolError("Parameter 'maxHops' darf nicht negativ sein.")
	}

	g, idx, err := s.loadGraphV2Indexed()
	if err != nil {
		return toolError(err.Error())
	}

	report := codegraph.TraceCallChains(g, idx, from, to, args.MaxPaths, args.MaxHops)
	if report.Paths == nil {
		report.Paths = []codegraph.CallChainPath{}
	}
	return toolSuccessJSON(report)
}
