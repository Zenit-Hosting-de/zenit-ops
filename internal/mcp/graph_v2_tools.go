package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
)

const (
	graphV2GitCommitWindow  = 200
	graphV2GitCountTimeout  = 2 * time.Second
)

type graphAnalyticsResponse struct {
	HealthScore      int                             `json:"healthScore"`
	HealthGrade      string                          `json:"healthGrade"`
	CycleCount       int                             `json:"cycleCount"`
	Cycles           []codegraph.DependencyCycle     `json:"cycles"`
	TopPageRank      []codegraph.GraphNode           `json:"topPageRank"`
	Subsystems       []codegraph.SubsystemMetric     `json:"subsystems"`
	Hotspots         []codegraph.GitHotspot          `json:"hotspots"`
	CoChanges        []codegraph.CoChangePair        `json:"coChanges"`
	Findings         []codegraph.ArchitectureFinding `json:"findings"`
	TestCoverageHint float64                         `json:"testCoverageHint"`
	OrphanCount      int                             `json:"orphanCount"`
	Orphans          *[]codegraph.OrphanCandidate    `json:"orphans,omitempty"`
	ComputedAt       time.Time                       `json:"computedAt"`
}

type graphHotspotsResponse struct {
	Hotspots             []codegraph.GitHotspot   `json:"hotspots"`
	CoChanges            []codegraph.CoChangePair `json:"coChanges"`
	TotalCommitsAnalyzed int                      `json:"totalCommitsAnalyzed"`
}

func (s *Server) validateGraphWorkspace() error {
	if strings.TrimSpace(s.workspacePath) == "" {
		return fmt.Errorf("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return fmt.Errorf("Geschützter Pfad darf nicht analysiert werden.")
	}
	return nil
}

func graphHasPageRank(g *codegraph.CodeGraphSummary) bool {
	if g == nil || len(g.Nodes) == 0 {
		return true
	}
	for _, n := range g.Nodes {
		if n.PageRank > 0 {
			return true
		}
	}
	return false
}

func ensureGraphPageRank(g *codegraph.CodeGraphSummary) {
	if graphHasPageRank(g) {
		return
	}
	codegraph.ComputePageRank(g, 0, 0)
}

func (s *Server) ensureGraphEnriched(rootPath string, g *codegraph.CodeGraphSummary) {
	if g == nil {
		return
	}
	s.graphEnrichMu.Lock()
	defer s.graphEnrichMu.Unlock()
	if !graphHasPageRank(g) {
		codegraph.ComputePageRank(g, 0, 0)
	}
	if g.Analytics == nil {
		intel := codegraph.CollectGitIntel(rootPath, graphV2GitCommitWindow)
		hotspots, coChanges := codegraph.ApplyGitIntel(g, intel)
		g.Analytics = codegraph.AnalyzeArchitecture(g, hotspots, coChanges)
	}
}

func (s *Server) loadGraphForPath(rootPath string) (*codegraph.CodeGraphSummary, error) {
	cleanRoot := strings.TrimSpace(rootPath)
	if cleanRoot == "" {
		return nil, fmt.Errorf("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(cleanRoot) {
		return nil, fmt.Errorf("Geschützter Pfad darf nicht analysiert werden.")
	}
	g, err := s.ensureGraphEngine().Get(cleanRoot)
	if err != nil {
		return nil, fmt.Errorf("Code-Graph konnte nicht geladen werden: %v", err)
	}
	s.ensureGraphEnriched(cleanRoot, g)
	return g, nil
}

func (s *Server) loadGraphV2() (*codegraph.CodeGraphSummary, error) {
	if err := s.validateGraphWorkspace(); err != nil {
		return nil, err
	}
	return s.loadGraphForPath(s.workspacePath)
}

func (s *Server) loadGraphV2Indexed() (*codegraph.CodeGraphSummary, *codegraph.GraphIndex, error) {
	if err := s.validateGraphWorkspace(); err != nil {
		return nil, nil, err
	}
	g, idx, err := s.ensureGraphEngine().GetIndexed(s.workspacePath)
	if err != nil {
		return nil, nil, fmt.Errorf("Code-Graph konnte nicht geladen werden: %v", err)
	}
	s.ensureGraphEnriched(s.workspacePath, g)
	return g, idx, nil
}

func (s *Server) toolGraphImpact(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Targets []string `json:"targets"`
		MaxHops int      `json:"maxHops"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_impact: %v", err))
	}
	if args.MaxHops < 0 {
		return toolError("Parameter 'maxHops' darf nicht negativ sein.")
	}

	targets := make([]string, 0, len(args.Targets))
	for _, t := range args.Targets {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			targets = append(targets, trimmed)
		}
	}
	if len(targets) == 0 {
		return toolError("Parameter 'targets' ist erforderlich (mindestens ein Zielknoten oder Dateipfad).")
	}

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	report := codegraph.AnalyzeImpact(g, targets, args.MaxHops)
	return toolSuccessJSON(report)
}

func (s *Server) toolGraphDiffImpact(rawArgs json.RawMessage) callToolResult {
	var args struct {
		MaxHops int `json:"maxHops"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_diff_impact: %v", err))
	}
	if args.MaxHops < 0 {
		return toolError("Parameter 'maxHops' darf nicht negativ sein.")
	}

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	report, err := codegraph.AnalyzeGitDiffImpact(g, s.workspacePath, args.MaxHops)
	if err != nil {
		return toolError(fmt.Sprintf("Git-Diff-Impact-Analyse fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(report)
}

func (s *Server) toolGraphContextPack(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Task            string   `json:"task"`
		FocusFiles      []string `json:"focusFiles"`
		MaxTokens       int      `json:"maxTokens"`
		MaxFiles        int      `json:"maxFiles"`
		IncludeSnippets bool     `json:"includeSnippets"`
		IncludeTests    bool     `json:"includeTests"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_context_pack: %v", err))
	}
	task := strings.TrimSpace(args.Task)
	if task == "" {
		return toolError("Parameter 'task' ist erforderlich.")
	}
	if args.MaxTokens < 0 {
		return toolError("Parameter 'maxTokens' darf nicht negativ sein.")
	}
	if args.MaxFiles < 0 {
		return toolError("Parameter 'maxFiles' darf nicht negativ sein.")
	}

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	res := codegraph.PackContext(g, s.workspacePath, codegraph.ContextPackRequest{
		Task:            task,
		FocusFiles:      args.FocusFiles,
		MaxTokens:       args.MaxTokens,
		MaxFiles:        args.MaxFiles,
		IncludeSnippets: args.IncludeSnippets,
		IncludeTests:    args.IncludeTests,
	})
	return toolSuccessJSON(res)
}

func (s *Server) toolGraphAnalytics(rawArgs json.RawMessage) callToolResult {
	var args struct {
		IncludeOrphans bool `json:"includeOrphans"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_analytics: %v", err))
	}

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	analytics := g.Analytics
	if analytics == nil {
		analytics = codegraph.AnalyzeArchitecture(g, nil, nil)
	}

	cycles := analytics.Cycles
	if cycles == nil {
		cycles = []codegraph.DependencyCycle{}
	}
	topPR := analytics.TopPageRank
	if topPR == nil {
		topPR = []codegraph.GraphNode{}
	}
	subsystems := analytics.Subsystems
	if subsystems == nil {
		subsystems = []codegraph.SubsystemMetric{}
	}
	hotspots := analytics.Hotspots
	if hotspots == nil {
		hotspots = []codegraph.GitHotspot{}
	}
	coChanges := analytics.CoChanges
	if coChanges == nil {
		coChanges = []codegraph.CoChangePair{}
	}
	findings := analytics.Findings
	if findings == nil {
		findings = []codegraph.ArchitectureFinding{}
	}
	orphans := analytics.Orphans
	if orphans == nil {
		orphans = []codegraph.OrphanCandidate{}
	}

	resp := graphAnalyticsResponse{
		HealthScore:      analytics.HealthScore,
		HealthGrade:      analytics.HealthGrade,
		CycleCount:       analytics.CycleCount,
		Cycles:           cycles,
		TopPageRank:      topPR,
		Subsystems:       subsystems,
		Hotspots:         hotspots,
		CoChanges:        coChanges,
		Findings:         findings,
		TestCoverageHint: analytics.TestCoverageHint,
		OrphanCount:      len(orphans),
		ComputedAt:       analytics.ComputedAt,
	}
	if args.IncludeOrphans {
		orphansCopy := make([]codegraph.OrphanCandidate, len(orphans))
		copy(orphansCopy, orphans)
		resp.Orphans = &orphansCopy
	}

	return toolSuccessJSON(resp)
}

func (s *Server) toolGraphSymbol(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Symbol string `json:"symbol"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_symbol: %v", err))
	}
	symbol := strings.TrimSpace(args.Symbol)
	if symbol == "" {
		return toolError("Parameter 'symbol' ist erforderlich.")
	}

	_, idx, err := s.loadGraphV2Indexed()
	if err != nil {
		return toolError(err.Error())
	}

	res := idx.LookupSymbol(symbol)
	return toolSuccessJSON(res)
}

func (s *Server) toolGraphHotspots(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Limit int `json:"limit"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_hotspots: %v", err))
	}
	if args.Limit < 0 {
		return toolError("Parameter 'limit' darf nicht negativ sein.")
	}

	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	// Clone graph nodes before ApplyGitIntel so concurrent callers never race on cached Engine data.
	gCopy := *g
	if len(g.Nodes) > 0 {
		gCopy.Nodes = make([]codegraph.GraphNode, len(g.Nodes))
		copy(gCopy.Nodes, g.Nodes)
	}

	intel := codegraph.CollectGitIntel(s.workspacePath, graphV2GitCommitWindow)
	hotspots, coChanges := codegraph.ApplyGitIntel(&gCopy, intel)

	if len(hotspots) == 0 && g.Analytics != nil && len(g.Analytics.Hotspots) > 0 {
		hotspots = make([]codegraph.GitHotspot, len(g.Analytics.Hotspots))
		copy(hotspots, g.Analytics.Hotspots)
	}
	if len(coChanges) == 0 && g.Analytics != nil && len(g.Analytics.CoChanges) > 0 {
		coChanges = make([]codegraph.CoChangePair, len(g.Analytics.CoChanges))
		copy(coChanges, g.Analytics.CoChanges)
	}

	if hotspots == nil {
		hotspots = []codegraph.GitHotspot{}
	}
	if coChanges == nil {
		coChanges = []codegraph.CoChangePair{}
	}

	if args.Limit > 0 {
		if len(hotspots) > args.Limit {
			hotspots = hotspots[:args.Limit]
		}
		if len(coChanges) > args.Limit {
			coChanges = coChanges[:args.Limit]
		}
	}

	totalCommits := countAnalyzedGitCommits(s.workspacePath, graphV2GitCommitWindow, intel)

	return toolSuccessJSON(graphHotspotsResponse{
		Hotspots:             hotspots,
		CoChanges:            coChanges,
		TotalCommitsAnalyzed: totalCommits,
	})
}

func countAnalyzedGitCommits(rootPath string, maxCommits int, intel codegraph.GitIntel) int {
	if intel.HeadSHA != "" {
		ctx, cancel := context.WithTimeout(context.Background(), graphV2GitCountTimeout)
		defer cancel()

		cmd := exec.CommandContext(ctx, "git", "-C", rootPath, "rev-list", "--count", "--max-count="+strconv.Itoa(maxCommits), "HEAD")
		if out, err := cmd.Output(); err == nil {
			if n, parseErr := strconv.Atoi(strings.TrimSpace(string(out))); parseErr == nil && n >= 0 {
				return n
			}
		}
	}

	maxFileCommits := 0
	for _, st := range intel.FileStats {
		if st.Commits > maxFileCommits {
			maxFileCommits = st.Commits
		}
	}
	return maxFileCommits
}
