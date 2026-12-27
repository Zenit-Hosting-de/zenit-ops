package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/autopilot"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/environments"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

const (
	protocolVersion       = "2024-11-05"
	serverName            = "zenit-ops"
	maxScanToken          = 4 * 1024 * 1024 // 4 MiB line buffer for stdio JSON-RPC messages
	maxConcurrentMCPCalls = 16

	errCodeParseError       = -32700
	errCodeInvalidRequest   = -32600
	errCodeMethodNotFound   = -32601
	errCodeInvalidParams    = -32602
	errCodeResourceNotFound = -32002
)

// ToolInfo describes a single Zenit Ops MCP tool for UI discovery and CLI info output.
type ToolInfo struct {
	Name        string `json:"name"`
	Category    string `json:"category"`
	Description string `json:"description"`
}

// Info describes how external AI coding agents can connect to the Zenit Ops MCP server.
type Info struct {
	Command       string            `json:"command"`
	Args          []string          `json:"args"`
	WorkspacePath string            `json:"workspacePath"`
	Tools         []ToolInfo        `json:"tools"`
	Snippets      map[string]string `json:"snippets"` // keys: "antigravity", "claude-code", "codex", "gemini-cli", "cursor"
}

// Options configures a native MCP stdio Server instance.
type Options struct {
	DataDir       string
	WorkspacePath string
	WorkspaceID   string
	Version       string
}

// Server implements a native MCP (Model Context Protocol) JSON-RPC 2.0 stdio server
// exposing Zenit Ops's Code Knowledge Graph, Long-Term Memory, Session Handoffs, Task Board,
// Subagent Orchestration, and live Headless Browser Automation & QA tools.
type Server struct {
	dataDir       string
	workspacePath string
	workspaceID   string
	version       string

	mu          sync.RWMutex
	daemonURL   string
	browser     *browser.Manager
	localRunner *runner.Runner

	graphEngineMu sync.Mutex
	graphEngine   *codegraph.Engine
	graphEnrichMu sync.Mutex

	memStore     *memory.Store
	handoffStore *handoff.Store
	taskStore    *tasks.Store
	autopilot    *autopilot.Engine
	envStore     *environments.Store
	sshStore     *sshclient.Store

	// Optional test hook used exclusively by package tests to deterministically test concurrency & cancellation.
	testToolHook func(ctx context.Context, name string, rawArgs json.RawMessage) (callToolResult, bool)
}

type toolDefinition struct {
	Info        ToolInfo
	InputSchema map[string]any
}

// Catalog returns metadata for all 96 native Zenit Ops MCP tools.
func Catalog() []ToolInfo {
	out := make([]ToolInfo, len(toolCatalog))
	for i, def := range toolCatalog {
		out[i] = def.Info
	}
	return out
}

// BuildInfo builds copy-paste-ready MCP client connection info and configuration snippets
// for Antigravity, Claude Code, Codex, Gemini CLI, and Cursor.
func BuildInfo(binaryPath, workspacePath string) Info {
	cmd := strings.TrimSpace(binaryPath)
	if cmd == "" {
		cmd = serverName
	}

	wsPath := strings.TrimSpace(workspacePath)
	if wsPath != "" {
		wsPath = filepath.Clean(wsPath)
	}

	args := []string{"mcp"}
	if wsPath != "" {
		args = append(args, "--workspace", wsPath)
	}

	jsonSnippet := buildJSONServersSnippet(cmd, args)
	claudeCLI := buildClaudeCLICommand(cmd, args)
	codexTOML := buildCodexTOMLSnippet(cmd, args)

	snippets := map[string]string{
		"antigravity": jsonSnippet,
		"claude-code": fmt.Sprintf("# CLI:\n%s\n\n# JSON (.mcp.json):\n%s", claudeCLI, jsonSnippet),
		"codex":       codexTOML,
		"gemini-cli":  jsonSnippet,
		"cursor":      jsonSnippet,
	}

	return Info{
		Command:       cmd,
		Args:          args,
		WorkspacePath: wsPath,
		Tools:         Catalog(),
		Snippets:      snippets,
	}
}

func buildJSONServersSnippet(cmd string, args []string) string {
	payload := struct {
		MCPServers map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		} `json:"mcpServers"`
	}{
		MCPServers: map[string]struct {
			Command string   `json:"command"`
			Args    []string `json:"args"`
		}{
			serverName: {
				Command: cmd,
				Args:    args,
			},
		},
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func buildClaudeCLICommand(cmd string, args []string) string {
	parts := make([]string, 0, 6+len(args))
	parts = append(parts, "claude", "mcp", "add", serverName, "--", shellQuoteArg(cmd))
	for _, a := range args {
		parts = append(parts, shellQuoteArg(a))
	}
	return strings.Join(parts, " ")
}

func buildCodexTOMLSnippet(cmd string, args []string) string {
	quotedArgs := make([]string, len(args))
	for i, a := range args {
		quotedArgs[i] = strconv.Quote(a)
	}
	var sb strings.Builder
	sb.WriteString("[mcp_servers.zenit-ops]\n")
	fmt.Fprintf(&sb, "command = %s\n", strconv.Quote(cmd))
	fmt.Fprintf(&sb, "args = [%s]", strings.Join(quotedArgs, ", "))
	return sb.String()
}

func shellQuoteArg(s string) string {
	if s == "" {
		return `""`
	}
	needsQuote := false
	for _, r := range s {
		if unicode.IsSpace(r) || strings.ContainsRune(`"'$`+"`\\&|;<>()*?![]{}", r) {
			needsQuote = true
			break
		}
	}
	if !needsQuote {
		return s
	}
	return strconv.Quote(s)
}

// NewServer initializes a native MCP Server connected to Zenit Ops's local stores.
func NewServer(opts Options) (*Server, error) {
	dataDir := strings.TrimSpace(opts.DataDir)
	if dataDir == "" {
		defDir, err := config.DefaultDataDir()
		if err != nil {
			return nil, fmt.Errorf("resolve default data dir: %w", err)
		}
		dataDir = defDir
	}
	dataDir = filepath.Clean(expandHomePath(dataDir))

	wsPath := strings.TrimSpace(opts.WorkspacePath)
	if wsPath != "" {
		expanded := expandHomePath(wsPath)
		if abs, err := filepath.Abs(expanded); err == nil {
			wsPath = filepath.Clean(abs)
		} else {
			wsPath = filepath.Clean(expanded)
		}
		if isProtectedPath(wsPath) {
			return nil, config.ErrProtectedPath
		}
		if resolved, evalErr := resolveSymlinksAllowMissing(wsPath); evalErr == nil && isProtectedPath(resolved) {
			return nil, config.ErrProtectedPath
		}
	}

	wsID := strings.TrimSpace(opts.WorkspaceID)
	cfgStore, err := config.NewStore(dataDir)
	if err != nil {
		return nil, fmt.Errorf("open config store: %w", err)
	}

	if wsID == "" && wsPath != "" {
		wsID = matchWorkspaceIDByPath(cfgStore, wsPath)
	}
	if wsID != "" && wsPath == "" {
		if ws, ok := cfgStore.GetWorkspace(wsID); ok && strings.TrimSpace(ws.Path) != "" {
			candidate := filepath.Clean(expandHomePath(ws.Path))
			if abs, err := filepath.Abs(candidate); err == nil {
				candidate = filepath.Clean(abs)
			}
			if !isProtectedPath(candidate) {
				if resolved, evalErr := resolveSymlinksAllowMissing(candidate); evalErr != nil || !isProtectedPath(resolved) {
					wsPath = candidate
				}
			}
		}
	}
	if wsPath == "" {
		if cwd, cwdErr := os.Getwd(); cwdErr == nil && !isProtectedPath(cwd) {
			wsPath = filepath.Clean(cwd)
			if wsID == "" {
				wsID = matchWorkspaceIDByPath(cfgStore, wsPath)
			}
		}
	}
	if wsID == "" {
		wsID = fallbackWorkspaceID(wsPath)
	}

	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		return nil, fmt.Errorf("open memory store: %w", err)
	}
	handoffStore, err := handoff.NewStore(dataDir)
	if err != nil {
		return nil, fmt.Errorf("open handoff store: %w", err)
	}
	taskStore, err := tasks.NewStore(dataDir)
	if err != nil {
		return nil, fmt.Errorf("open task store: %w", err)
	}

	ver := strings.TrimSpace(opts.Version)
	if ver == "" {
		ver = "dev"
	}

	return &Server{
		dataDir:       dataDir,
		workspacePath: wsPath,
		workspaceID:   wsID,
		version:       ver,
		memStore:      memStore,
		handoffStore:  handoffStore,
		taskStore:     taskStore,
		browser:       browser.NewManager(dataDir),
	}, nil
}

// ensureGraphEngine lazily initializes and returns the cached thread-safe CodeGraph Engine.
func (s *Server) ensureGraphEngine() *codegraph.Engine {
	s.graphEngineMu.Lock()
	defer s.graphEngineMu.Unlock()
	if s.graphEngine == nil {
		s.graphEngine = codegraph.NewEngine(nil, nil)
	}
	return s.graphEngine
}

// Close releases resources held by the MCP server, including any lazily-launched headless browser
// and the cached CodeGraph engine.
func (s *Server) Close() error {
	if s == nil {
		return nil
	}
	s.graphEngineMu.Lock()
	eng := s.graphEngine
	s.graphEngine = nil
	s.graphEngineMu.Unlock()
	if eng != nil {
		eng.Close()
	}

	s.mu.RLock()
	mgr := s.browser
	s.mu.RUnlock()
	if mgr == nil {
		return nil
	}
	return mgr.Close()
}

// WorkspaceID returns the resolved workspace identifier used for store queries.
func (s *Server) WorkspaceID() string {
	return s.workspaceID
}

// WorkspacePath returns the resolved workspace root path.
func (s *Server) WorkspacePath() string {
	return s.workspacePath
}

func (s *Server) buildToolsList() toolsListResult {
	tools := make([]mcpTool, len(toolCatalog))
	for i, def := range toolCatalog {
		tools[i] = mcpTool{
			Name:        def.Info.Name,
			Description: def.Info.Description,
			InputSchema: def.InputSchema,
		}
	}
	return toolsListResult{Tools: tools}
}

func (s *Server) dispatchTool(ctx context.Context, name string, rawArgs json.RawMessage) callToolResult {
	if s.testToolHook != nil {
		if res, handled := s.testToolHook(ctx, name, rawArgs); handled {
			return res
		}
	}
	switch name {
	case "zenit_graph_query":
		return s.toolGraphQuery(rawArgs)
	case "zenit_graph_path":
		return s.toolGraphPath(rawArgs)
	case "zenit_graph_explain":
		return s.toolGraphExplain(rawArgs)
	case "zenit_graph_report":
		return s.toolGraphReport(rawArgs)
	case "zenit_memory_search":
		return s.toolMemorySearch(rawArgs)
	case "zenit_memory_save":
		return s.toolMemorySave(rawArgs)
	case "zenit_handoff_latest":
		return s.toolHandoffLatest()
	case "zenit_tasks_list":
		return s.toolTasksList(rawArgs)
	case "zenit_task_update":
		return s.toolTaskUpdate(rawArgs)
	case "zenit_browser_navigate":
		return s.toolBrowserNavigate(ctx, rawArgs)
	case "zenit_browser_dom":
		return s.toolBrowserDOM(ctx, rawArgs)
	case "zenit_browser_click":
		return s.toolBrowserClick(ctx, rawArgs)
	case "zenit_browser_type":
		return s.toolBrowserType(ctx, rawArgs)
	case "zenit_browser_eval":
		return s.toolBrowserEval(ctx, rawArgs)
	case "zenit_browser_screenshot":
		return s.toolBrowserScreenshot(ctx, rawArgs)
	case "zenit_browser_console":
		return s.toolBrowserConsole(rawArgs)
	case "zenit_browser_test":
		return s.toolBrowserTest(ctx, rawArgs)
	case "zenit_env_analyze":
		return s.toolEnvAnalyze(rawArgs)
	case "zenit_env_status":
		return s.toolEnvStatus(rawArgs)
	case "zenit_migrate_agent":
		return s.toolMigrateAgent(rawArgs)
	case "zenit_service_list":
		return s.toolServiceList(ctx, rawArgs)
	case "zenit_service_logs":
		return s.toolServiceLogs(ctx, rawArgs)
	case "zenit_worktree_list":
		return s.toolWorktreeList(ctx, rawArgs)
	case "zenit_worktree_create":
		return s.toolWorktreeCreate(ctx, rawArgs)
	case "zenit_env_check":
		return s.toolEnvCheck(rawArgs)
	case "zenit_api_routes":
		return s.toolAPIRoutes(rawArgs)
	case "zenit_api_request":
		return s.toolAPIRequest(ctx, rawArgs)
	case "zenit_browser_audit":
		return s.toolBrowserAudit(ctx, rawArgs)
	case "zenit_graph_impact":
		return s.toolGraphImpact(rawArgs)
	case "zenit_graph_diff_impact":
		return s.toolGraphDiffImpact(rawArgs)
	case "zenit_graph_context_pack":
		return s.toolGraphContextPack(rawArgs)
	case "zenit_graph_analytics":
		return s.toolGraphAnalytics(rawArgs)
	case "zenit_graph_symbol":
		return s.toolGraphSymbol(rawArgs)
	case "zenit_graph_hotspots":
		return s.toolGraphHotspots(rawArgs)
	case "zenit_graph_subgraph":
		return s.toolGraphSubgraph(rawArgs)
	case "zenit_graph_arch_check":
		return s.toolGraphArchCheck(rawArgs)
	case "zenit_graph_communities":
		return s.toolGraphCommunities(rawArgs)
	case "zenit_graph_history":
		return s.toolGraphHistory(rawArgs)
	case "zenit_graph_export":
		return s.toolGraphExport(rawArgs)
	case "zenit_graph_gql":
		return s.toolGraphGQL(rawArgs)
	case "zenit_graph_contracts":
		return s.toolGraphContracts(rawArgs)
	case "zenit_graph_plan":
		return s.toolGraphPlan(rawArgs)
	case "zenit_graph_alerts":
		return s.toolGraphAlerts(rawArgs)
	case "zenit_graph_callchain":
		return s.toolGraphCallchain(rawArgs)
	case "zenit_graph_similar":
		return s.toolGraphSimilar(rawArgs)
	case "zenit_graph_git_diff":
		return s.toolGraphGitDiff(rawArgs)
	case "zenit_graph_refactor_preview":
		return s.toolGraphRefactorPreview(rawArgs)
	case "zenit_graph_benchmark":
		return s.toolGraphBenchmark(rawArgs)
	case "zenit_graph_brief":
		return s.toolGraphBrief(rawArgs)
	case "zenit_agents_list":
		return s.toolAgentsList()
	case "zenit_subagent_spawn":
		return s.toolSubagentSpawn(ctx, rawArgs)
	case "zenit_subagent_status":
		return s.toolSubagentStatus(ctx, rawArgs)
	case "zenit_subagent_result":
		return s.toolSubagentResult(ctx, rawArgs)
	case "zenit_subagent_cancel":
		return s.toolSubagentCancel(ctx, rawArgs)
	case "zenit_pipeline_start":
		return s.toolPipelineStart(ctx, rawArgs)
	case "zenit_pipeline_status":
		return s.toolPipelineStatus(ctx, rawArgs)
	case "zenit_pipeline_approve":
		return s.toolPipelineApprove(ctx, rawArgs)
	case "zenit_pipeline_respond":
		return s.toolPipelineRespond(ctx, rawArgs)
	case "zenit_pipeline_retry":
		return s.toolPipelineRetry(ctx, rawArgs)
	case "zenit_pipeline_create_prs":
		return s.toolPipelineCreatePRs(ctx, rawArgs)
	case "zenit_pipeline_artifacts":
		return s.toolPipelineArtifacts(ctx, rawArgs)
	case "zenit_global_search":
		return s.toolGlobalSearch(ctx, rawArgs)
	case "zenit_self_status":
		return s.toolSelfStatus(ctx, rawArgs)
	case "zenit_self_verify":
		return s.toolSelfVerify(ctx, rawArgs)
	case "zenit_self_promote":
		return s.toolSelfPromote(ctx, rawArgs)
	default:
		if res, ok := s.callForgeTool(ctx, name, rawArgs); ok {
			return res
		}
		if res, ok := s.callForgeSyncTool(ctx, name, rawArgs); ok {
			return res
		}
		if res, ok := s.callGitClientTool(ctx, name, rawArgs); ok {
			return res
		}
		if res, ok := s.callWave2Tool(ctx, name, rawArgs); ok {
			return res
		}
		if res, ok := s.callAutopilotTool(ctx, name, rawArgs); ok {
			return res
		}
		if res, ok := s.callEnvironmentTool(ctx, name, rawArgs); ok {
			return res
		}
		if res, ok := s.callK8sTool(ctx, name, rawArgs); ok {
			return res
		}
		return toolError(fmt.Sprintf("Unbekanntes Tool: %s", name))
	}
}
