package envarch

import (
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// StackPreset describes a selectable project stack archetype (e.g. Angular, React, Go, Fullstack).
type StackPreset struct {
	ID             string   `json:"id"`
	Label          string   `json:"label"`
	Category       string   `json:"category"` // frontend, backend, fullstack, systems, infra
	Description    string   `json:"description"`
	Frameworks     []string `json:"frameworks"`
	Languages      []string `json:"languages"`
	DefaultDevURL  string   `json:"defaultDevUrl,omitempty"`
	DefaultBuild   string   `json:"defaultBuild,omitempty"`
	DefaultTest    string   `json:"defaultTest,omitempty"`
	RecommendedMCP []string `json:"recommendedMcp"`
}

// DetectedTech records a single detected language, framework, database, or tool.
type DetectedTech struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Category   string `json:"category"` // language, frontend, backend, ui, database, devops, testing, package_manager
	Version    string `json:"version,omitempty"`
	Confidence string `json:"confidence"` // high, medium, user_override
	Evidence   string `json:"evidence,omitempty"`
}

// LayerProfile captures the detected stack for one repository/layer in a workspace.
type LayerProfile struct {
	LayerID        string         `json:"layerId"`
	LayerName      string         `json:"layerName"`
	Role           string         `json:"role,omitempty"`
	RepoPath       string         `json:"repoPath"`
	PrimaryStack   string         `json:"primaryStack"`
	Languages      []string       `json:"languages"`
	Frameworks     []string       `json:"frameworks"`
	Databases      []string       `json:"databases"`
	DevOps         []string       `json:"devops"`
	Testing        []string       `json:"testing"`
	PackageManager string         `json:"packageManager,omitempty"`
	DevServerURL   string         `json:"devServerUrl,omitempty"`
	BuildCommand   string         `json:"buildCommand,omitempty"`
	TestCommand    string         `json:"testCommand,omitempty"`
	Techs          []DetectedTech `json:"techs"`
}

// ProjectProfile is the comprehensive stack fingerprint of a workspace (single-repo or multi-repo solution).
type ProjectProfile struct {
	WorkspaceID     string         `json:"workspaceId"`
	WorkspaceName   string         `json:"workspaceName"`
	RootPath        string         `json:"rootPath"`
	Summary         string         `json:"summary"`
	ProjectType     string         `json:"projectType"` // e.g. "Angular 22 + Go Backend (Multi-Repo)", "React + Vite", "Python FastAPI"
	UserDescription string         `json:"userDescription,omitempty"`
	SelectedStacks  []string       `json:"selectedStacks"`
	Languages       []string       `json:"languages"`
	Frameworks      []string       `json:"frameworks"`
	Databases       []string       `json:"databases"`
	DevOps          []string       `json:"devops"`
	Testing         []string       `json:"testing"`
	HasFrontend     bool           `json:"hasFrontend"`
	HasBackend      bool           `json:"hasBackend"`
	HasGitHub       bool           `json:"hasGitHub"`
	HasDocker       bool           `json:"hasDocker"`
	HasKubernetes   bool           `json:"hasKubernetes"`
	DevServerURL    string         `json:"devServerUrl,omitempty"`
	Techs           []DetectedTech `json:"techs"`
	Layers          []LayerProfile `json:"layers"`
	DetectedAt      time.Time      `json:"detectedAt"`
}

// MCPServerSpec defines a curated or custom MCP server that can be provisioned into AI clients.
type MCPServerSpec struct {
	ID                string            `json:"id"`
	Name              string            `json:"name"`
	Category          string            `json:"category"` // core, frontend, docs, browser, database, devops, git, reasoning, custom
	Description       string            `json:"description"`
	Reason            string            `json:"reason,omitempty"`
	Transport         string            `json:"transport"` // stdio, http
	Command           string            `json:"command"`
	Args              []string          `json:"args"`
	Env               map[string]string `json:"env,omitempty"`
	RequiredEnv       []string          `json:"requiredEnv,omitempty"`
	URL               string            `json:"url,omitempty"`
	Triggers          []string          `json:"triggers,omitempty"`
	SelectedByDefault bool              `json:"selectedByDefault"`
	RequiresNode      bool              `json:"requiresNode,omitempty"`
	InstalledLocally  bool              `json:"installedLocally,omitempty"`
}

// MCPClientTarget identifies an AI client config location that Zenit Ops can safely generate or merge.
type MCPClientTarget struct {
	ID          string `json:"id"` // agents, cursor, vscode, project_mcp, antigravity, gemini_cli, codex
	Label       string `json:"label"`
	Scope       string `json:"scope"` // workspace, user
	ConfigPath  string `json:"configPath"`
	Format      string `json:"format"` // json, toml
	Exists      bool   `json:"exists"`
	SafeDefault bool   `json:"safeDefault"`
	Description string `json:"description"`
}

// PlannedFile previews a file that will be created, merged, or skipped during environment provisioning.
type PlannedFile struct {
	Path      string `json:"path"`
	Action    string `json:"action"`   // create, merge, update, skip
	Category  string `json:"category"` // mcp, rules, subagent, context, ignore, graph
	Summary   string `json:"summary"`
	Preview   string `json:"preview,omitempty"`
	Protected bool   `json:"protected,omitempty"`
	// Error explains why this file was skipped (e.g. an existing config that cannot be merged safely).
	Error string `json:"error,omitempty"`
}

// AnalyzeRequest lets users specify or override project stack hints and goals before provisioning.
type AnalyzeRequest struct {
	ProjectHint    string   `json:"projectHint,omitempty"`    // e.g. "Angular Frontend mit Design-System und Go API"
	SelectedStacks []string `json:"selectedStacks,omitempty"` // explicit stack IDs e.g. ["angular", "go", "postgres"]
	DevServerURL   string   `json:"devServerUrl,omitempty"`
	BinaryPath     string   `json:"binaryPath,omitempty"`
}

// AnalyzeResult bundles deep stack detection, MCP recommendations, client targets, and planned context artifacts.
type AnalyzeResult struct {
	Profile            ProjectProfile       `json:"profile"`
	RecommendedMCPs    []MCPServerSpec      `json:"recommendedMcps"`
	AvailableClients   []MCPClientTarget    `json:"availableClients"`
	PlannedFiles       []PlannedFile        `json:"plannedFiles"`
	RecommendedRules   []string             `json:"recommendedRules"`
	RecommendedAgents  []string             `json:"recommendedAgents"`
	RecommendedLayers  []config.LayerConfig `json:"recommendedLayers,omitempty"`
	StackPresets       []StackPreset        `json:"stackPresets"`
	ClaudeProtectedMsg string               `json:"claudeProtectedMsg"`
}

// ApplyRequest configures deterministic AI environment provisioning.
type ApplyRequest struct {
	ProjectHint       string          `json:"projectHint,omitempty"`
	SelectedStacks    []string        `json:"selectedStacks,omitempty"`
	DevServerURL      string          `json:"devServerUrl,omitempty"`
	SelectedMCPIDs    []string        `json:"selectedMcpIds,omitempty"`
	CustomMCPs        []MCPServerSpec `json:"customMcps,omitempty"`
	TargetClients     []string        `json:"targetClients,omitempty"` // e.g. ["agents", "cursor", "antigravity"]
	BuildCodeGraph    *bool           `json:"buildCodeGraph,omitempty"`
	InstallGitHook    bool            `json:"installGitHook,omitempty"`
	SeedMemory        *bool           `json:"seedMemory,omitempty"`
	ApplyPolicyPreset bool            `json:"applyPolicyPreset,omitempty"`
	DryRun            bool            `json:"dryRun,omitempty"`
	BinaryPath        string          `json:"binaryPath,omitempty"`
}

// ApplyResult summarizes every artifact created, merged, or skipped during environment provisioning.
type ApplyResult struct {
	WorkspaceID       string          `json:"workspaceId"`
	Profile           ProjectProfile  `json:"profile"`
	DryRun            bool            `json:"dryRun"`
	AppliedMCPs       []MCPServerSpec `json:"appliedMcps"`
	WrittenClients    []string        `json:"writtenClients"`
	Files             []PlannedFile   `json:"files"`
	CreatedCount      int             `json:"createdCount"`
	UpdatedCount      int             `json:"updatedCount"`
	SkippedCount      int             `json:"skippedCount"`
	MemorySeededCount int             `json:"memorySeededCount"`
	GraphNodes        int             `json:"graphNodes"`
	GraphEdges        int             `json:"graphEdges"`
	ReadinessScore    int             `json:"readinessScore"`
	ReadinessGrade    string          `json:"readinessGrade"`
	Message           string          `json:"message"`
}

// AISetupRequest extends ApplyRequest with parameters for launching the autonomous AI Architect agent.
type AISetupRequest struct {
	ApplyRequest
	Goal     string `json:"goal,omitempty"`
	Provider string `json:"provider,omitempty"`
	Model    string `json:"model,omitempty"`
	Effort   string `json:"effort,omitempty"`
}

// CatalogResponse exposes the curated stack presets and full MCP server registry.
type CatalogResponse struct {
	Stacks     []StackPreset   `json:"stacks"`
	MCPServers []MCPServerSpec `json:"mcpServers"`
}
