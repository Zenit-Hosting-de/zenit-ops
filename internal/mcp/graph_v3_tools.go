package mcp

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
)

type graphArchCheckResponse struct {
	Source          string                    `json:"source"`
	ConfigPath      string                    `json:"configPath"`
	ComplianceScore int                       `json:"complianceScore"`
	Grade           string                    `json:"grade"`
	Passed          bool                      `json:"passed"`
	TotalRules      int                       `json:"totalRules"`
	PassedRules     int                       `json:"passedRules"`
	FailedRules     int                       `json:"failedRules"`
	CriticalCount   int                       `json:"criticalCount"`
	WarningCount    int                       `json:"warningCount"`
	Rules           *[]codegraph.ArchRule     `json:"rules,omitempty"`
	Violations      []codegraph.ArchViolation `json:"violations"`
	Summary         string                    `json:"summary"`
	CheckedAt       time.Time                 `json:"checkedAt"`
}

func (s *Server) toolGraphSubgraph(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Seeds     []string `json:"seeds"`
		Direction string   `json:"direction"`
		MaxHops   int      `json:"maxHops"`
		MaxNodes  int      `json:"maxNodes"`
		Relations []string `json:"relations"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_subgraph: %v", err))
	}

	seeds := make([]string, 0, len(args.Seeds))
	for _, seed := range args.Seeds {
		if trimmed := strings.TrimSpace(seed); trimmed != "" {
			seeds = append(seeds, trimmed)
		}
	}
	if len(seeds) == 0 {
		return toolError("Parameter 'seeds' ist erforderlich (mindestens ein Startknoten oder Dateipfad).")
	}

	direction := strings.ToLower(strings.TrimSpace(args.Direction))
	if direction != "" && direction != "both" && direction != "callers" && direction != "callees" {
		return toolError(fmt.Sprintf("Ungültige direction %q (erlaubt: both, callers, callees).", args.Direction))
	}
	if args.MaxHops < 0 {
		return toolError("Parameter 'maxHops' darf nicht negativ sein.")
	}
	if args.MaxNodes < 0 {
		return toolError("Parameter 'maxNodes' darf nicht negativ sein.")
	}

	relations := make([]string, 0, len(args.Relations))
	for _, rel := range args.Relations {
		if trimmed := strings.TrimSpace(rel); trimmed != "" {
			relations = append(relations, trimmed)
		}
	}

	g, idx, err := s.loadGraphV2Indexed()
	if err != nil {
		return toolError(err.Error())
	}

	res := codegraph.ExtractSubgraph(g, idx, codegraph.SubgraphRequest{
		Seeds:     seeds,
		Direction: direction,
		MaxHops:   args.MaxHops,
		MaxNodes:  args.MaxNodes,
		Relations: relations,
	})
	return toolSuccessJSON(res)
}

func (s *Server) toolGraphArchCheck(rawArgs json.RawMessage) callToolResult {
	var args struct {
		IncludeRules bool `json:"includeRules"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_arch_check: %v", err))
	}

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	report := codegraph.EvaluateArchRules(s.workspacePath, g, nil)
	violations := report.Violations
	if violations == nil {
		violations = []codegraph.ArchViolation{}
	}

	resp := graphArchCheckResponse{
		Source:          report.Source,
		ConfigPath:      report.ConfigPath,
		ComplianceScore: report.ComplianceScore,
		Grade:           report.Grade,
		Passed:          report.Passed,
		TotalRules:      report.TotalRules,
		PassedRules:     report.PassedRules,
		FailedRules:     report.FailedRules,
		CriticalCount:   report.CriticalCount,
		WarningCount:    report.WarningCount,
		Violations:      violations,
		Summary:         report.Summary,
		CheckedAt:       report.CheckedAt,
	}
	if args.IncludeRules {
		rulesCopy := make([]codegraph.ArchRule, len(report.Rules))
		copy(rulesCopy, report.Rules)
		resp.Rules = &rulesCopy
	}

	return toolSuccessJSON(resp)
}

func (s *Server) toolGraphCommunities(rawArgs json.RawMessage) callToolResult {
	var args struct{}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_communities: %v", err))
	}

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	report := codegraph.DetectCommunities(g)
	if report.Communities == nil {
		report.Communities = []codegraph.GraphCommunity{}
	}
	if report.BridgeNodes == nil {
		report.BridgeNodes = []codegraph.GraphNode{}
	}
	if report.MisplacedFiles == nil {
		report.MisplacedFiles = []codegraph.MisplacedFile{}
	}
	return toolSuccessJSON(report)
}

func (s *Server) toolGraphHistory(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Limit int `json:"limit"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_history: %v", err))
	}
	if args.Limit < 0 {
		return toolError("Parameter 'limit' darf nicht negativ sein.")
	}

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	// Best-effort checkpoint recording so the history always reflects the current graph state.
	_, _ = codegraph.RecordHistoryPoint(s.workspacePath, g)

	report := codegraph.LoadHistory(s.workspacePath, args.Limit)
	if report.Points == nil {
		report.Points = []codegraph.GraphHistoryPoint{}
	}
	if report.Delta.NewHubs == nil {
		report.Delta.NewHubs = []string{}
	}
	return toolSuccessJSON(report)
}

func (s *Server) toolGraphExport(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Format    string   `json:"format"`
		Focus     string   `json:"focus"`
		Subsystem string   `json:"subsystem"`
		MaxHops   int      `json:"maxHops"`
		MaxNodes  int      `json:"maxNodes"`
		ClusterBy string   `json:"clusterBy"`
		Relations []string `json:"relations"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_export: %v", err))
	}

	format := strings.ToLower(strings.TrimSpace(args.Format))
	if format != "" && format != "mermaid" && format != "dot" && format != "markdown" && format != "md" {
		return toolError(fmt.Sprintf("Ungültiges Format %q (erlaubt: mermaid, dot, markdown).", args.Format))
	}

	clusterBy := strings.ToLower(strings.TrimSpace(args.ClusterBy))
	if clusterBy != "" && clusterBy != "subsystem" && clusterBy != "community" && clusterBy != "none" {
		return toolError(fmt.Sprintf("Ungültiges clusterBy %q (erlaubt: subsystem, community, none).", args.ClusterBy))
	}

	if args.MaxHops < 0 {
		return toolError("Parameter 'maxHops' darf nicht negativ sein.")
	}
	if args.MaxNodes < 0 {
		return toolError("Parameter 'maxNodes' darf nicht negativ sein.")
	}

	relations := make([]string, 0, len(args.Relations))
	for _, rel := range args.Relations {
		if trimmed := strings.TrimSpace(rel); trimmed != "" {
			relations = append(relations, trimmed)
		}
	}

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	res := codegraph.ExportGraph(g, codegraph.ExportOptions{
		Format:    format,
		Focus:     strings.TrimSpace(args.Focus),
		Subsystem: strings.TrimSpace(args.Subsystem),
		MaxHops:   args.MaxHops,
		MaxNodes:  args.MaxNodes,
		Relations: relations,
		ClusterBy: clusterBy,
	})
	return toolSuccessJSON(res)
}
