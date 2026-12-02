package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envarch"
)

type envRecommendedMCP struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Category          string   `json:"category"`
	Reason            string   `json:"reason,omitempty"`
	RequiredEnv       []string `json:"requiredEnv,omitempty"`
	SelectedByDefault bool     `json:"selectedByDefault"`
	InstalledLocally  bool     `json:"installedLocally"`
}

type envAnalyzeResponse struct {
	WorkspaceID       string              `json:"workspaceId"`
	WorkspacePath     string              `json:"workspacePath"`
	ProjectType       string              `json:"projectType"`
	Summary           string              `json:"summary"`
	SelectedStacks    []string            `json:"selectedStacks"`
	Frameworks        []string            `json:"frameworks"`
	Languages         []string            `json:"languages"`
	Databases         []string            `json:"databases"`
	DevOps            []string            `json:"devops"`
	Testing           []string            `json:"testing"`
	DevServerURL      string              `json:"devServerUrl,omitempty"`
	RecommendedMCPs   []envRecommendedMCP `json:"recommendedMcps"`
	RecommendedMCPIDs []string            `json:"recommendedMcpIds"`
	OptionalMCPIDs    []string            `json:"optionalMcpIds"`
	RecommendedRules  []string            `json:"recommendedRules"`
	RecommendedAgents []string            `json:"recommendedAgents"`
	ClaudeProtected   bool                `json:"claudeProtected"`
}

type envClientStatus struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Scope       string `json:"scope"`
	ConfigPath  string `json:"configPath"`
	Format      string `json:"format"`
	Exists      bool   `json:"exists"`
	SafeDefault bool   `json:"safeDefault"`
}

type envAgentsStatus struct {
	RulesCount   int      `json:"rulesCount"`
	Rules        []string `json:"rules"`
	AgentsCount  int      `json:"agentsCount"`
	Agents       []string `json:"agents"`
	HasAgentsMD  bool     `json:"hasAgentsMd"`
	HasContracts bool     `json:"hasContractsMd"`
	HasHandoff   bool     `json:"hasHandoffMd"`
	HasMemory    bool     `json:"hasMemoryMd"`
	HasMCPConfig bool     `json:"hasMcpConfig"`
}

type envStatusResponse struct {
	WorkspaceID       string                         `json:"workspaceId"`
	WorkspacePath     string                         `json:"workspacePath"`
	ReadinessScore    int                            `json:"readinessScore"`
	ReadinessGrade    string                         `json:"readinessGrade"`
	GraphExists       bool                           `json:"graphExists"`
	GraphAgeHours     float64                        `json:"graphAgeHours,omitempty"`
	Checks            []codegraph.RepoReadinessCheck `json:"checks"`
	MCPClients        []envClientStatus              `json:"mcpClients"`
	ConfiguredClients int                            `json:"configuredClients"`
	Agents            envAgentsStatus                `json:"agents"`
	Recommendations   []string                       `json:"recommendations"`
	ClaudeProtected   bool                           `json:"claudeProtected"`
}

func (s *Server) toolEnvAnalyze(rawArgs json.RawMessage) callToolResult {
	var args struct {
		ProjectHint    string   `json:"projectHint"`
		SelectedStacks []string `json:"selectedStacks"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_env_analyze: %v", err))
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad darf nicht analysiert werden.")
	}

	ws := s.resolveWorkspaceConfig()
	binPath := resolveMCPBinaryPath()

	profile := envarch.DetectWorkspace(ws, envarch.AnalyzeRequest{
		ProjectHint:    strings.TrimSpace(args.ProjectHint),
		SelectedStacks: args.SelectedStacks,
		BinaryPath:     binPath,
	})
	allMCPs := envarch.RecommendMCPs(profile, binPath)
	recommendedRules := nonNilStrings(envarch.RecommendedRuleNames(profile))
	recommendedAgents := nonNilStrings(envarch.RecommendedAgentNames(profile))

	recommendedMCPs := make([]envRecommendedMCP, 0, len(allMCPs))
	recommendedIDs := make([]string, 0, len(allMCPs))
	optionalIDs := make([]string, 0, len(allMCPs))
	for _, spec := range allMCPs {
		if spec.SelectedByDefault {
			recommendedMCPs = append(recommendedMCPs, envRecommendedMCP{
				ID:                spec.ID,
				Name:              spec.Name,
				Category:          spec.Category,
				Reason:            spec.Reason,
				RequiredEnv:       spec.RequiredEnv,
				SelectedByDefault: spec.SelectedByDefault,
				InstalledLocally:  spec.InstalledLocally,
			})
			recommendedIDs = append(recommendedIDs, spec.ID)
		} else {
			optionalIDs = append(optionalIDs, spec.ID)
		}
	}

	resp := envAnalyzeResponse{
		WorkspaceID:       s.workspaceID,
		WorkspacePath:     s.workspacePath,
		ProjectType:       profile.ProjectType,
		Summary:           profile.Summary,
		SelectedStacks:    nonNilStrings(profile.SelectedStacks),
		Frameworks:        nonNilStrings(profile.Frameworks),
		Languages:         nonNilStrings(profile.Languages),
		Databases:         nonNilStrings(profile.Databases),
		DevOps:            nonNilStrings(profile.DevOps),
		Testing:           nonNilStrings(profile.Testing),
		DevServerURL:      profile.DevServerURL,
		RecommendedMCPs:   recommendedMCPs,
		RecommendedMCPIDs: recommendedIDs,
		OptionalMCPIDs:    optionalIDs,
		RecommendedRules:  recommendedRules,
		RecommendedAgents: recommendedAgents,
		ClaudeProtected:   true,
	}
	return toolSuccessJSON(resp)
}

func (s *Server) toolEnvStatus(rawArgs json.RawMessage) callToolResult {
	var args struct{}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_env_status: %v", err))
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad darf nicht geprüft werden.")
	}

	audit := codegraph.AuditRepo(s.workspaceID, "", s.workspacePath)
	targets := envarch.AvailableClientTargets(s.workspacePath, "")

	clients := make([]envClientStatus, 0, len(targets))
	configuredClients := 0
	for _, t := range targets {
		if t.Exists {
			configuredClients++
		}
		clients = append(clients, envClientStatus{
			ID:          t.ID,
			Label:       t.Label,
			Scope:       t.Scope,
			ConfigPath:  t.ConfigPath,
			Format:      t.Format,
			Exists:      t.Exists,
			SafeDefault: t.SafeDefault,
		})
	}

	agentsStatus := inspectAgentsDirectory(s.workspacePath)

	recs := make([]string, 0, len(audit.Recommendations)+3)
	recs = append(recs, audit.Recommendations...)
	if configuredClients == 0 {
		recs = append(recs, "Keine MCP-Client-Konfiguration gefunden – führe 'zenit-ops init-ai' aus, um .agent/mcp.json und Client-Konfigurationen anzulegen.")
	}
	if agentsStatus.RulesCount == 0 {
		recs = append(recs, "Keine Stack-Regeln in .agent/rules/ vorhanden – führe 'zenit-ops init-ai' aus, um passende Architektur- & Qualitätsregeln zu generieren.")
	}
	if agentsStatus.AgentsCount == 0 {
		recs = append(recs, "Keine Subagent-Personas in .agent/agents/ vorhanden – führe 'zenit-ops init-ai' aus, um spezialisierte Agent-Rollen anzulegen.")
	}

	checks := audit.Checks
	if checks == nil {
		checks = []codegraph.RepoReadinessCheck{}
	}

	resp := envStatusResponse{
		WorkspaceID:       s.workspaceID,
		WorkspacePath:     s.workspacePath,
		ReadinessScore:    audit.Score,
		ReadinessGrade:    audit.Grade,
		GraphExists:       audit.GraphExists,
		GraphAgeHours:     audit.GraphAgeHours,
		Checks:            checks,
		MCPClients:        clients,
		ConfiguredClients: configuredClients,
		Agents:            agentsStatus,
		Recommendations:   recs,
		ClaudeProtected:   true,
	}
	return toolSuccessJSON(resp)
}

func (s *Server) toolMigrateAgent(rawArgs json.RawMessage) callToolResult {
	var args struct {
		DryRun            *bool `json:"dry_run"`
		IncludeClaude     *bool `json:"include_claude"`
		RemoveEmptyLegacy *bool `json:"remove_empty_legacy"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_migrate_agent: %v", err))
	}
	if s.workspacePath == "" {
		return toolError("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return toolError("Geschützter Pfad darf nicht migriert werden.")
	}

	opts := config.DefaultAgentMigrationOptions()
	if args.DryRun != nil {
		opts.DryRun = *args.DryRun
	}
	if args.IncludeClaude != nil {
		opts.IncludeClaude = *args.IncludeClaude
	}
	if args.RemoveEmptyLegacy != nil {
		opts.RemoveEmptyLegacy = *args.RemoveEmptyLegacy
	}

	res, err := config.MigrateAgentDir(s.workspacePath, opts)
	if err != nil {
		return toolError(fmt.Sprintf("Agent-Migration fehlgeschlagen: %v", err))
	}
	return toolSuccessJSON(res)
}

func (s *Server) resolveWorkspaceConfig() config.Workspace {
	if s.dataDir != "" {
		cfgPath := filepath.Join(s.dataDir, "config.json")
		if _, err := os.Stat(cfgPath); err == nil {
			if cfgStore, err := config.NewStore(s.dataDir); err == nil {
				if ws, ok := cfgStore.GetWorkspace(s.workspaceID); ok && strings.TrimSpace(ws.Path) != "" {
					return ws
				}
			}
		}
	}

	name := filepath.Base(s.workspacePath)
	if name == "" || name == "." || name == string(filepath.Separator) {
		name = s.workspaceID
	}
	return config.Workspace{
		ID:   s.workspaceID,
		Name: name,
		Path: s.workspacePath,
	}
}

func resolveMCPBinaryPath() string {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return serverName
	}
	return exe
}

func inspectAgentsDirectory(workspacePath string) envAgentsStatus {
	agentRoot := filepath.Join(workspacePath, ".agent")
	if info, err := os.Stat(agentRoot); err != nil || !info.IsDir() {
		legacyRoot := filepath.Join(workspacePath, ".agents")
		if linfo, lerr := os.Stat(legacyRoot); lerr == nil && linfo.IsDir() {
			agentRoot = legacyRoot
		}
	}
	rules := listMarkdownFiles(filepath.Join(agentRoot, "rules"))
	agents := listMarkdownFiles(filepath.Join(agentRoot, "agents"))

	return envAgentsStatus{
		RulesCount:   len(rules),
		Rules:        rules,
		AgentsCount:  len(agents),
		Agents:       agents,
		HasAgentsMD:  regularFileExists(filepath.Join(agentRoot, "AGENTS.md")),
		HasContracts: regularFileExists(filepath.Join(agentRoot, "CONTRACTS.md")),
		HasHandoff:   regularFileExists(filepath.Join(agentRoot, "HANDOFF.md")),
		HasMemory:    regularFileExists(filepath.Join(agentRoot, "memory.md")),
		HasMCPConfig: regularFileExists(filepath.Join(agentRoot, "mcp.json")),
	}
}

func listMarkdownFiles(dir string) []string {
	if isProtectedPath(dir) {
		return []string{}
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []string{}
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(strings.ToLower(name), ".md") {
			files = append(files, name)
		}
	}
	sort.Strings(files)
	return files
}

func regularFileExists(path string) bool {
	if isProtectedPath(path) {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func nonNilStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}
