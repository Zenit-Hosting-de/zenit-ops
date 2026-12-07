package server

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/autopilot"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/environments"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/k8s"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/releases"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/repochats"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scheduler"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/selfdev"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/updater"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/webui"
)

// Dependencies bundles all core services wired into the HTTP server.
type Dependencies struct {
	Version      string
	DataDir      string
	Port         int
	LocalURL     string
	LANURL       string
	Auth         *Authenticator
	Store        *config.Store
	Bus          *bus.Bus
	Registry     *providers.Registry
	Runner       *runner.Runner
	Pipeline     *pipeline.Engine
	Autopilot    *autopilot.Engine
	RepoChats    *repochats.Manager
	SelfDev      *selfdev.Manager
	Tracker      *telemetry.Tracker
	Guardian     *telemetry.Guardian
	Releases     releases.Planner
	Kubernetes   k8s.Inspector
	SSH          *sshclient.Store
	Environments *environments.Store
	Memory       *memory.Store
	Tasks        *tasks.Store
	Handoff      *handoff.Store
	Scheduler    *scheduler.Engine
	Browser      *browser.Manager
	DevStack     *devstack.Manager
	GraphEngine  *codegraph.Engine
	Forge        *gitforge.Service
	Updater      *updater.Updater
}

// Server exposes the Zenit Ops REST API, WebSocket/SSE streams, and embedded Angular SPA.
type Server struct {
	deps      Dependencies
	mux       *http.ServeMux
	dxMu      sync.Mutex
	dxStore   *config.DXStore
	repoChats *repochats.Manager
	selfDev   *selfdev.Manager
	// triageInFlight holds "<wsID>/<taskID>" keys of running triage AI runs.
	triageInFlight sync.Map
}

const maxAPIBodyBytes = 10 << 20 // 10 MiB

var eventWSUpgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 4096,
	CheckOrigin:     checkWebSocketOrigin,
}

// New constructs the configured HTTP handler tree.
func New(deps Dependencies) *Server {
	dataDir := strings.TrimSpace(deps.DataDir)
	if dataDir == "" && deps.Store != nil {
		dataDir = strings.TrimSpace(deps.Store.DataDir())
	}
	rcMgr := deps.RepoChats
	if rcMgr == nil {
		rcMgr = repochats.NewManager(dataDir, deps.Registry, deps.Bus, deps.Tracker, deps.Guardian)
	}
	if deps.Autopilot == nil && dataDir != "" && deps.Store != nil && deps.Tasks != nil {
		if ap, err := autopilot.NewEngine(dataDir, deps.Store, deps.Tasks, deps.Pipeline, deps.Bus); err == nil {
			deps.Autopilot = ap
		}
	}
	if deps.Environments == nil && dataDir != "" {
		if envStore, err := environments.NewStore(dataDir); err == nil {
			deps.Environments = envStore
		}
	}
	sdMgr := deps.SelfDev
	if sdMgr == nil {
		sdMgr = selfdev.NewManager(selfdev.ManagerOptions{
			DataDir:  dataDir,
			Version:  deps.Version,
			Port:     deps.Port,
			Bus:      deps.Bus,
			Registry: deps.Registry,
			DevStack: deps.DevStack,
			Browser:  deps.Browser,
			Tracker:  deps.Tracker,
			Guardian: deps.Guardian,
		})
	}
	s := &Server{
		deps:      deps,
		mux:       http.NewServeMux(),
		dxStore:   config.NewDXStore(dataDir),
		repoChats: rcMgr,
		selfDev:   sdMgr,
	}
	s.registerRoutes()
	return s
}

func (s *Server) getDXStore() *config.DXStore {
	s.dxMu.Lock()
	defer s.dxMu.Unlock()
	if s.dxStore == nil {
		dataDir := strings.TrimSpace(s.deps.DataDir)
		if dataDir == "" && s.deps.Store != nil {
			dataDir = strings.TrimSpace(s.deps.Store.DataDir())
		}
		s.dxStore = config.NewDXStore(dataDir)
	}
	return s.dxStore
}

func (s *Server) getRepoChats() *repochats.Manager {
	s.dxMu.Lock()
	defer s.dxMu.Unlock()
	if s.repoChats == nil {
		dataDir := strings.TrimSpace(s.deps.DataDir)
		if dataDir == "" && s.deps.Store != nil {
			dataDir = strings.TrimSpace(s.deps.Store.DataDir())
		}
		s.repoChats = repochats.NewManager(dataDir, s.deps.Registry, s.deps.Bus, s.deps.Tracker, s.deps.Guardian)
	}
	return s.repoChats
}

func (s *Server) getSelfDev() *selfdev.Manager {
	s.dxMu.Lock()
	defer s.dxMu.Unlock()
	if s.selfDev == nil {
		dataDir := strings.TrimSpace(s.deps.DataDir)
		if dataDir == "" && s.deps.Store != nil {
			dataDir = strings.TrimSpace(s.deps.Store.DataDir())
		}
		s.selfDev = selfdev.NewManager(selfdev.ManagerOptions{
			DataDir:  dataDir,
			Version:  s.deps.Version,
			Port:     s.deps.Port,
			Bus:      s.deps.Bus,
			Registry: s.deps.Registry,
			DevStack: s.deps.DevStack,
			Browser:  s.deps.Browser,
			Tracker:  s.deps.Tracker,
			Guardian: s.deps.Guardian,
		})
	}
	return s.selfDev
}

func (s *Server) isAllowedOrigin(r *http.Request, origin string) bool {
	if s == nil {
		return isAllowedOrigin(r, origin)
	}
	return isAllowedOriginWithConfig(r, origin, s.deps.Port, s.deps.LocalURL, s.deps.LANURL)
}

func (s *Server) checkWebSocketOrigin(r *http.Request) bool {
	if s == nil {
		return checkWebSocketOrigin(r)
	}
	return checkWebSocketOriginWithConfig(r, s.deps.Port, s.deps.LocalURL, s.deps.LANURL)
}

// isAllowedHost rejects Host headers that do not name this machine (DNS rebinding).
// ZENIT_ALLOWED_HOSTS: comma-separated extra hostnames, e.g. a reverse-proxy domain.
func (s *Server) isAllowedHost(r *http.Request) bool {
	host, _, _ := parseHostPort(r.Host, false)
	if host == "" {
		return false
	}
	if isLoopbackHost(host) || isAllowedLANHost(host, s.deps.LANURL) {
		return true
	}
	if u, err := url.Parse(strings.TrimSpace(s.deps.LocalURL)); err == nil && strings.EqualFold(u.Hostname(), host) {
		return true
	}
	if hn, err := os.Hostname(); err == nil {
		hn = strings.ToLower(hn)
		if host == hn || host == hn+".local" {
			return true
		}
	}
	for _, h := range strings.Split(os.Getenv("ZENIT_ALLOWED_HOSTS"), ",") {
		if strings.EqualFold(strings.TrimSpace(h), host) {
			return true
		}
	}
	if trustProxyEnv() && isTrustedReverseProxy(r) {
		if _, _, ok := parseValidForwardedHost(r.Header.Get("X-Forwarded-Host"), false); ok {
			return true
		}
	}
	return false
}

const inboundWebhookPattern = "POST /api/workspaces/{id}/webhooks/{provider}"

func (s *Server) isInboundWebhookRoute(r *http.Request) bool {
	_, pattern := s.mux.Handler(r)
	return pattern == inboundWebhookPattern
}

// Handler returns the root http.Handler with panic recovery, strict CORS/CSRF protection,
// API request body limits, and security headers.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[zenit-ops] HTTP panic recovered on %s %s: %v\n%s", r.Method, r.URL.Path, rec, string(debug.Stack()))
				writeErr(w, http.StatusInternalServerError, "Interner Serverfehler abgefangen (Auto-Recovery)")
			}
		}()
		// Inbound webhooks authenticate by their secret and arrive via tunnels (ngrok, cloudflared) that keep the public Host.
		if !s.isAllowedHost(r) && !s.isInboundWebhookRoute(r) {
			writeErr(w, http.StatusForbidden, "forbidden: host not allowed (add it to ZENIT_ALLOWED_HOSTS)")
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Add("Vary", "Origin")

		origin := strings.TrimSpace(r.Header.Get("Origin"))
		originAllowed := origin != "" && s.isAllowedOrigin(r, origin)
		if originAllowed {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Zenit-Token, Last-Event-ID")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			if origin != "" && !originAllowed {
				writeErr(w, http.StatusForbidden, "forbidden: origin not allowed")
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}

		// CSRF defense for mutating requests (including loopback sessions where token auth is bypassed).
		if isMutatingMethod(r.Method) {
			if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
				writeErr(w, http.StatusForbidden, "forbidden: cross-site request blocked")
				return
			}
			if origin != "" && !originAllowed {
				writeErr(w, http.StatusForbidden, "forbidden: origin not allowed")
				return
			}
		}

		// Enforce global 10 MiB request body limit for all /api/ endpoints.
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if r.ContentLength > maxAPIBodyBytes {
				writeErr(w, http.StatusRequestEntityTooLarge, "request body exceeds maximum allowed size (10 MiB)")
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, maxAPIBodyBytes)
			}
		}

		s.mux.ServeHTTP(w, r)
	})
}

func (s *Server) registerRoutes() {
	// Public endpoints
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("POST /api/auth/verify", s.handleAuthVerify)
	s.mux.HandleFunc(inboundWebhookPattern, s.handleInboundWebhook)

	// Protected API router
	api := http.NewServeMux()

	// System, Daemon, Updates, Doctor & Providers
	api.HandleFunc("GET /api/system/info", s.handleSystemInfo)
	api.HandleFunc("GET /api/system/doctor", s.handleSystemDoctor)
	api.HandleFunc("GET /api/system/daemon", s.handleDaemonStatus)
	api.HandleFunc("GET /api/system/daemon/logs", s.handleDaemonLogs)
	api.HandleFunc("POST /api/system/autostart/enable", s.handleEnableAutostart)
	api.HandleFunc("POST /api/system/autostart/disable", s.handleDisableAutostart)
	api.HandleFunc("GET /api/system/update", s.handleCheckUpdate)
	api.HandleFunc("POST /api/system/update/apply", s.handleApplyUpdate)
	api.HandleFunc("GET /api/providers", s.handleListProviders)
	api.HandleFunc("POST /api/providers/discover", s.handleDiscoverProviders)
	api.HandleFunc("PUT /api/providers/default", s.handleSetDefaultProvider)
	api.HandleFunc("PUT /api/providers/custom", s.handleSetCustomProvider)

	// Global Search, Saved Templates, Favorites & Recents (v1.15.0 DX)
	api.HandleFunc("GET /api/search", s.handleGlobalSearch)
	api.HandleFunc("GET /api/templates", s.handleListTemplates)
	api.HandleFunc("POST /api/templates", s.handleSaveTemplate)
	api.HandleFunc("DELETE /api/templates/{tplId}", s.handleDeleteTemplate)
	api.HandleFunc("GET /api/user/favorites", s.handleListFavorites)
	api.HandleFunc("POST /api/user/favorites", s.handleAddFavorite)
	api.HandleFunc("DELETE /api/user/favorites/{favId}", s.handleRemoveFavorite)
	api.HandleFunc("GET /api/user/recents", s.handleListRecents)
	api.HandleFunc("POST /api/user/recents", s.handleRecordRecent)

	// Local Filesystem Browser & Git Repo Scanner (Guided Setup)
	api.HandleFunc("GET /api/fs/browse", s.handleFSBrowse)
	api.HandleFunc("GET /api/fs/scan-repos", s.handleFSScanRepos)

	// Subagent Catalog & Multi-Project Graph (Cross-Workspace)
	api.HandleFunc("GET /api/subagents/catalog", s.handleSubagentCatalog)
	api.HandleFunc("POST /api/graph/multi-project", s.handleMultiProjectGraph)
	api.HandleFunc("POST /api/graph/multi-project/impact", s.handleMultiProjectImpact)

	// Workspaces, Harness, Docs, Subagents, Runner & Queue
	api.HandleFunc("GET /api/workspaces", s.handleListWorkspaces)
	api.HandleFunc("POST /api/workspaces", s.handleAddWorkspace)
	api.HandleFunc("PUT /api/workspaces/{id}", s.handleUpdateWorkspace)
	api.HandleFunc("DELETE /api/workspaces/{id}", s.handleDeleteWorkspace)
	api.HandleFunc("POST /api/workspaces/{id}/harness", s.handleSetupHarness)
	api.HandleFunc("POST /api/workspaces/{id}/agent/migrate", s.handleMigrateAgentDir)
	api.HandleFunc("GET /api/workspaces/{id}/docs/{name}", s.handleReadDoc)
	api.HandleFunc("PUT /api/workspaces/{id}/docs/{name}", s.handleWriteDoc)
	api.HandleFunc("GET /api/workspaces/{id}/agents", s.handleListSubagents)
	api.HandleFunc("POST /api/workspaces/{id}/agents/install", s.handleInstallSubagentTemplates)
	api.HandleFunc("PUT /api/workspaces/{id}/agents/{name}", s.handleSaveSubagent)
	api.HandleFunc("PUT /api/workspaces/{id}/agents/{name}/spec", s.handleSaveSubagentSpec)
	api.HandleFunc("DELETE /api/workspaces/{id}/agents/{name}", s.handleDeleteSubagent)
	api.HandleFunc("POST /api/workspaces/{id}/subagents/spawn", s.handleSpawnSubagent)
	api.HandleFunc("GET /api/workspaces/{id}/subagents/runs", s.handleListSubagentRuns)
	api.HandleFunc("GET /api/workspaces/{id}/subagents/runs/{runId}", s.handleGetSubagentRun)
	api.HandleFunc("POST /api/workspaces/{id}/subagents/runs/{runId}/cancel", s.handleCancelSubagentRun)
	api.HandleFunc("GET /api/workspaces/{id}/subagents/runs/{runId}/diff", s.handleDiffSubagentWorktree)
	api.HandleFunc("POST /api/workspaces/{id}/subagents/runs/{runId}/merge", s.handleMergeSubagentWorktree)
	api.HandleFunc("POST /api/workspaces/{id}/subagents/runs/{runId}/cleanup", s.handleCleanupSubagentWorktree)
	api.HandleFunc("POST /api/workspaces/{id}/run", s.handleRunJob)
	api.HandleFunc("POST /api/workspaces/{id}/jobs/{jobId}/rerun", s.handleRerunJob)
	api.HandleFunc("POST /api/workspaces/{id}/stop", s.handleStopWorkspace)
	api.HandleFunc("DELETE /api/workspaces/{id}/queue/{jobId}", s.handleCancelQueuedJob)
	api.HandleFunc("GET /api/workspaces/{id}/events", s.handleWorkspaceEvents)

	// Persistent Multi-Repo Chats & 1-Click Local Terminal Continue
	api.HandleFunc("GET /api/workspaces/{id}/repo-chats", s.handleListRepoChats)
	api.HandleFunc("POST /api/workspaces/{id}/repo-chats/send", s.handleSendRepoChatMessage)
	api.HandleFunc("POST /api/workspaces/{id}/repo-chats/answer-batch", s.handleAnswerRepoChatQuestionsBatch)
	api.HandleFunc("POST /api/workspaces/{id}/repo-chats/stop-all", s.handleStopAllRepoChats)
	api.HandleFunc("POST /api/workspaces/{id}/repo-chats/open-terminals", s.handleOpenRepoChatTerminals)
	api.HandleFunc("POST /api/workspaces/{id}/repo-chats/{layerId}/answer", s.handleAnswerRepoChatQuestions)
	api.HandleFunc("POST /api/workspaces/{id}/repo-chats/{layerId}/stop", s.handleStopRepoChat)
	api.HandleFunc("POST /api/workspaces/{id}/repo-chats/{layerId}/reset", s.handleResetRepoChat)
	api.HandleFunc("POST /api/workspaces/{id}/repo-chats/{layerId}/open-terminal", s.handleOpenRepoChatTerminal)

	// Self-Development Control Center (Zenit Ops developing Zenit Ops)
	api.HandleFunc("GET /api/workspaces/{id}/self-dev/status", s.handleSelfDevStatus)
	api.HandleFunc("POST /api/workspaces/{id}/self-dev/devstack/start", s.handleSelfDevStartDevStack)
	api.HandleFunc("POST /api/workspaces/{id}/self-dev/devstack/stop", s.handleSelfDevStopDevStack)
	api.HandleFunc("POST /api/workspaces/{id}/self-dev/verify", s.handleSelfDevVerify)
	api.HandleFunc("POST /api/workspaces/{id}/self-dev/auto-improve", s.handleSelfDevAutoImprove)
	api.HandleFunc("POST /api/workspaces/{id}/self-dev/promote", s.handleSelfDevPromote)
	api.HandleFunc("POST /api/workspaces/{id}/self-dev/rollback", s.handleSelfDevRollback)
	api.HandleFunc("GET /api/workspaces/{id}/self-dev/runs", s.handleSelfDevListRuns)
	api.HandleFunc("GET /api/workspaces/{id}/self-dev/runs/{runId}", s.handleSelfDevGetRun)
	api.HandleFunc("POST /api/workspaces/{id}/self-dev/runs/{runId}/cancel", s.handleSelfDevCancelRun)

	// Rules & Policies
	api.HandleFunc("GET /api/rules/presets", s.handleListRulePresets)
	api.HandleFunc("GET /api/workspaces/{id}/policies", s.handleGetPolicies)
	api.HandleFunc("PUT /api/workspaces/{id}/policies", s.handleSetPolicies)
	api.HandleFunc("GET /api/workspaces/{id}/rules", s.handleListRuleFiles)
	api.HandleFunc("PUT /api/workspaces/{id}/rules/{name}", s.handleSaveRuleFile)
	api.HandleFunc("DELETE /api/workspaces/{id}/rules/{name}", s.handleDeleteRuleFile)

	// Multi-Repo Solutions & Multi-Layer Pipeline Engine
	api.HandleFunc("POST /api/workspaces/solution", s.handleCreateSolution)
	api.HandleFunc("GET /api/workspaces/{id}/multi-git", s.handleMultiGitStatus)
	api.HandleFunc("GET /api/workspaces/{id}/layers", s.handleGetLayers)
	api.HandleFunc("PUT /api/workspaces/{id}/layers", s.handleSetLayers)
	api.HandleFunc("POST /api/workspaces/{id}/layers/{layerId}/harness", s.handleLayerHarness)
	api.HandleFunc("POST /api/workspaces/{id}/layers/{layerId}/run", s.handleRunLayerJob)
	api.HandleFunc("GET /api/workspaces/{id}/pipeline/runs", s.handleListPipelineRuns)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/preplan", s.handlePipelinePrePlan)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/start", s.handleStartPipeline)
	api.HandleFunc("GET /api/workspaces/{id}/pipeline/{runId}", s.handleGetPipelineRun)
	api.HandleFunc("DELETE /api/workspaces/{id}/pipeline/{runId}", s.handleDeletePipelineRun)
	api.HandleFunc("GET /api/workspaces/{id}/pipeline/{runId}/artifacts", s.handleGetPipelineArtifacts)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/{runId}/approve", s.handleApprovePipeline)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/{runId}/respond", s.handleRespondPipeline)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/{runId}/retry", s.handleRetryPipeline)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/{runId}/retry-hook", s.handleRetryPipelineHook)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/{runId}/skip-hook", s.handleSkipPipelineHook)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/{runId}/resume", s.handleResumePipeline)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/{runId}/clone", s.handleClonePipeline)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/{runId}/merge", s.handleMergePipelineWorktrees)
	api.HandleFunc("GET /api/workspaces/{id}/pipeline/{runId}/live", s.handleGetPipelineLive)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/{runId}/abort", s.handleAbortPipeline)
	api.HandleFunc("GET /api/workspaces/{id}/pipeline/{runId}/review", s.handleReviewPipeline)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/{runId}/prs", s.handleCreateLinkedPRs)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/{runId}/deploy", s.handleDeployPipeline)
	api.HandleFunc("POST /api/workspaces/{id}/pipeline/{runId}/cleanup", s.handleCleanupPipelineWorktrees)

	// Automatic & Team GitLab MR / GitHub PR AI Review Workflows (Global + Per-Workspace)
	api.HandleFunc("GET /api/settings/pr-review", s.handleGetGlobalPRReviewConfig)
	api.HandleFunc("PUT /api/settings/pr-review", s.handleUpdateGlobalPRReviewConfig)
	api.HandleFunc("GET /api/workspaces/{id}/pr-review/config", s.handleGetWorkspacePRReviewConfig)
	api.HandleFunc("PUT /api/workspaces/{id}/pr-review/config", s.handleUpdateWorkspacePRReviewConfig)
	api.HandleFunc("GET /api/workspaces/{id}/pr-review/open", s.handleListWorkspaceOpenPRs)
	api.HandleFunc("GET /api/workspaces/{id}/pr-review/history", s.handleListWorkspacePRReviews)
	api.HandleFunc("POST /api/workspaces/{id}/pr-review/run", s.handleRunWorkspacePRReview)
	api.HandleFunc("POST /api/workspaces/{id}/pr-review/run-all", s.handleRunWorkspaceBatchPRReview)

	// Git Operations & GitHub Issues/CI Diagnostics
	api.HandleFunc("GET /api/workspaces/{id}/git/status", s.handleGitStatus)
	api.HandleFunc("GET /api/workspaces/{id}/git/diff", s.handleGitDiff)
	api.HandleFunc("POST /api/workspaces/{id}/git/wip", s.handleGitWIP)
	api.HandleFunc("POST /api/workspaces/{id}/git/pull", s.handleGitPull)
	api.HandleFunc("POST /api/workspaces/{id}/git/push", s.handleGitPush)
	api.HandleFunc("GET /api/workspaces/{id}/github/issues", s.handleListGitHubIssues)
	api.HandleFunc("GET /api/workspaces/{id}/github/runs", s.handleListGitHubRuns)
	api.HandleFunc("POST /api/workspaces/{id}/github/runs/{runId}/debug", s.handleDebugGitHubRun)

	// Unified GitHub (github.com + Enterprise) & GitLab (gitlab.com + Custom Self-Hosted Instances) Integration
	api.HandleFunc("GET /api/forges", s.handleListForges)
	api.HandleFunc("POST /api/forges", s.handleAddForge)
	api.HandleFunc("PUT /api/forges/{forgeId}", s.handleUpdateForge)
	api.HandleFunc("DELETE /api/forges/{forgeId}", s.handleDeleteForge)
	api.HandleFunc("POST /api/forges/{forgeId}/test", s.handleTestForge)
	api.HandleFunc("GET /api/forges/{forgeId}/repos", s.handleListForgeRepos)
	api.HandleFunc("POST /api/forges/{forgeId}/clone", s.handleCloneForgeRepo)
	api.HandleFunc("GET /api/workspaces/{id}/forge/detect", s.handleWorkspaceForgeDetect)
	api.HandleFunc("GET /api/workspaces/{id}/forge/issues", s.handleWorkspaceForgeIssues)
	api.HandleFunc("POST /api/workspaces/{id}/forge/issues", s.handleWorkspaceForgeCreateIssue)
	api.HandleFunc("POST /api/workspaces/{id}/forge/issues/{number}/comment", s.handleWorkspaceForgeCommentIssue)
	api.HandleFunc("POST /api/workspaces/{id}/forge/issues/{number}/state", s.handleWorkspaceForgeIssueState)
	api.HandleFunc("GET /api/workspaces/{id}/forge/prs", s.handleWorkspaceForgePRs)
	api.HandleFunc("POST /api/workspaces/{id}/forge/prs", s.handleWorkspaceForgeCreatePR)
	api.HandleFunc("GET /api/workspaces/{id}/forge/prs/{number}", s.handleWorkspaceForgePRDetail)
	api.HandleFunc("GET /api/workspaces/{id}/forge/prs/{number}/files", s.handleWorkspaceForgePRFiles)
	api.HandleFunc("GET /api/workspaces/{id}/forge/prs/{number}/comments", s.handleWorkspaceForgePRComments)
	api.HandleFunc("POST /api/workspaces/{id}/forge/prs/{number}/review", s.handleWorkspaceForgePRReview)
	api.HandleFunc("POST /api/workspaces/{id}/forge/prs/{number}/ai-review", s.handleWorkspaceForgePRAIReview)
	api.HandleFunc("POST /api/workspaces/{id}/forge/prs/{number}/ai-fix", s.handleWorkspaceForgePRAIFix)
	api.HandleFunc("POST /api/workspaces/{id}/forge/prs/{number}/merge", s.handleWorkspaceForgeMergePR)
	api.HandleFunc("POST /api/workspaces/{id}/forge/prs/{number}/comment", s.handleWorkspaceForgeCommentPR)
	api.HandleFunc("GET /api/workspaces/{id}/forge/pipelines", s.handleWorkspaceForgePipelines)
	api.HandleFunc("GET /api/workspaces/{id}/forge/pipelines/{pipelineId}/logs", s.handleWorkspaceForgePipelineLogs)
	api.HandleFunc("GET /api/workspaces/{id}/forge/pipelines/jobs/{jobId}/log", s.handleWorkspaceForgeJobLog)
	api.HandleFunc("POST /api/workspaces/{id}/forge/pipelines/{pipelineId}/retry", s.handleWorkspaceForgePipelineRetry)
	api.HandleFunc("POST /api/workspaces/{id}/forge/pipelines/{pipelineId}/cancel", s.handleWorkspaceForgeCancelPipeline)
	api.HandleFunc("POST /api/workspaces/{id}/forge/pipelines/{pipelineId}/debug", s.handleWorkspaceForgeDebugPipeline)
	api.HandleFunc("GET /api/workspaces/{id}/forge/releases", s.handleWorkspaceForgeReleases)
	api.HandleFunc("POST /api/workspaces/{id}/forge/releases", s.handleWorkspaceForgeCreateRelease)
	api.HandleFunc("GET /api/workspaces/{id}/forge/sync/status", s.handleWorkspaceForgeSyncStatus)
	api.HandleFunc("POST /api/workspaces/{id}/forge/sync/fetch", s.handleWorkspaceForgeFetch)
	api.HandleFunc("POST /api/workspaces/{id}/forge/sync/pull", s.handleWorkspaceForgePull)
	api.HandleFunc("POST /api/workspaces/{id}/forge/sync/push", s.handleWorkspaceForgePush)
	api.HandleFunc("GET /api/workspaces/{id}/forge/branches", s.handleWorkspaceForgeBranches)
	api.HandleFunc("POST /api/workspaces/{id}/forge/branches/switch", s.handleWorkspaceForgeSwitchBranch)
	api.HandleFunc("POST /api/workspaces/{id}/forge/tags", s.handleWorkspaceForgeCreateTag)
	api.HandleFunc("POST /api/workspaces/{id}/forge/releases/changelog", s.handleWorkspaceForgeChangelog)
	api.HandleFunc("GET /api/workspaces/{id}/forge/releases/plan", s.handleWorkspaceForgeUnifiedReleasePlan)
	api.HandleFunc("POST /api/workspaces/{id}/forge/releases/plan", s.handleWorkspaceForgeUnifiedReleasePlan)
	api.HandleFunc("POST /api/workspaces/{id}/forge/releases/preflight", s.handleWorkspaceForgeReleasePreflight)
	api.HandleFunc("POST /api/workspaces/{id}/forge/releases/ai-plan", s.handleWorkspaceForgeReleaseAIPlan)
	api.HandleFunc("POST /api/workspaces/{id}/forge/releases/multi-plan", s.handleWorkspaceForgeMultiReleasePlan)
	api.HandleFunc("POST /api/workspaces/{id}/forge/releases/publish", s.handleWorkspaceForgePublishRelease)

	// Full Git Client (Clone, Init, Staging, Hunk Patch, Diff, Commit, History, Blame, Branches, Merge/Rebase, 3-Way Conflicts, Stash, Remotes, Submodules & Tags)
	api.HandleFunc("POST /api/git/clone", s.handleGitCloneAdvanced)
	api.HandleFunc("POST /api/git/init", s.handleGitInitRepo)
	api.HandleFunc("GET /api/workspaces/{id}/git/client/status", s.handleGitClientStatus)
	api.HandleFunc("GET /api/workspaces/{id}/git/client/diff", s.handleGitClientFileDiff)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/stage", s.handleGitClientStage)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/unstage", s.handleGitClientUnstage)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/discard", s.handleGitClientDiscard)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/stage-patch", s.handleGitClientStagePatch)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/unstage-patch", s.handleGitClientUnstagePatch)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/discard-patch", s.handleGitClientDiscardPatch)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/commit", s.handleGitClientCommit)
	api.HandleFunc("GET /api/workspaces/{id}/git/client/conflict/detail", s.handleGitClientConflictDetail)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/conflict/save", s.handleGitClientSaveConflict)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/conflict/resolve", s.handleGitClientResolveConflict)
	api.HandleFunc("GET /api/workspaces/{id}/git/client/log", s.handleGitClientLog)
	api.HandleFunc("GET /api/workspaces/{id}/git/client/commits/{sha}", s.handleGitClientCommitDetail)
	api.HandleFunc("GET /api/workspaces/{id}/git/client/blame", s.handleGitClientBlame)
	api.HandleFunc("GET /api/workspaces/{id}/git/client/file-at-commit", s.handleGitClientFileAtCommit)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/cherry-pick", s.handleGitClientCherryPick)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/revert", s.handleGitClientRevert)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/reset", s.handleGitClientReset)
	api.HandleFunc("GET /api/workspaces/{id}/git/client/branches", s.handleGitClientBranches)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/branches/delete", s.handleGitClientDeleteBranch)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/branches/rename", s.handleGitClientRenameBranch)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/merge", s.handleGitClientMerge)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/rebase", s.handleGitClientRebase)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/op", s.handleGitClientOpControl)
	api.HandleFunc("GET /api/workspaces/{id}/git/client/stashes", s.handleGitClientStashes)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/stashes", s.handleGitClientCreateStash)
	api.HandleFunc("GET /api/workspaces/{id}/git/client/stashes/diff", s.handleGitClientStashDiff)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/stashes/action", s.handleGitClientStashAction)
	api.HandleFunc("GET /api/workspaces/{id}/git/client/remotes", s.handleGitClientRemotes)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/remotes", s.handleGitClientSaveRemote)
	api.HandleFunc("DELETE /api/workspaces/{id}/git/client/remotes/{name}", s.handleGitClientDeleteRemote)
	api.HandleFunc("GET /api/workspaces/{id}/git/client/submodules", s.handleGitClientSubmodules)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/submodules/update", s.handleGitClientUpdateSubmodules)
	api.HandleFunc("POST /api/workspaces/{id}/git/client/tags/delete", s.handleGitClientDeleteTag)

	// Workspace Persistent Memory (.agent/memory.md & LTM), Blueprints, Tasks, Code Search & Scoped Agent SSH Access
	api.HandleFunc("GET /api/workspaces/{id}/export", s.handleExportWorkspace)
	api.HandleFunc("POST /api/workspaces/{id}/export", s.handleExportWorkspace)
	api.HandleFunc("POST /api/workspaces/import", s.handleImportWorkspace)
	api.HandleFunc("PATCH /api/workspaces/{id}/meta", s.handleUpdateWorkspaceMeta)
	api.HandleFunc("GET /api/workspaces/{id}/memory", s.handleGetWorkspaceMemory)
	api.HandleFunc("PUT /api/workspaces/{id}/memory", s.handleSaveWorkspaceMemory)
	api.HandleFunc("POST /api/workspaces/{id}/memory/append", s.handleAppendWorkspaceMemory)
	api.HandleFunc("GET /api/workspaces/{id}/ltm", s.handleListLTM)
	api.HandleFunc("GET /api/workspaces/{id}/ltm/search", s.handleSearchLTM)
	api.HandleFunc("POST /api/workspaces/{id}/ltm", s.handleCreateLTM)
	api.HandleFunc("PUT /api/workspaces/{id}/ltm/{entryId}", s.handleUpdateLTM)
	api.HandleFunc("DELETE /api/workspaces/{id}/ltm/{entryId}", s.handleDeleteLTM)
	api.HandleFunc("POST /api/workspaces/{id}/ltm/extract", s.handleExtractLTM)
	api.HandleFunc("GET /api/workspaces/{id}/tasks", s.handleListTasks)
	api.HandleFunc("POST /api/workspaces/{id}/tasks", s.handleCreateTask)
	api.HandleFunc("POST /api/workspaces/{id}/tasks/assist", s.handleAssistTask)
	api.HandleFunc("PUT /api/workspaces/{id}/tasks/{taskId}", s.handleUpdateTask)
	api.HandleFunc("DELETE /api/workspaces/{id}/tasks/{taskId}", s.handleDeleteTask)
	api.HandleFunc("POST /api/workspaces/{id}/tasks/{taskId}/launch", s.handleLaunchTask)
	api.HandleFunc("POST /api/workspaces/{id}/tasks/{taskId}/triage", s.handleTriageTask)
	api.HandleFunc("POST /api/workspaces/{id}/tasks/{taskId}/fix", s.handleFixTask)

	// Goals & Autopilot Engine
	api.HandleFunc("GET /api/workspaces/{id}/autopilot", s.handleGetAutopilot)
	api.HandleFunc("PUT /api/workspaces/{id}/autopilot", s.handleUpdateAutopilot)
	api.HandleFunc("POST /api/workspaces/{id}/autopilot/tick", s.handleTickAutopilot)
	api.HandleFunc("GET /api/workspaces/{id}/goals", s.handleListGoals)
	api.HandleFunc("POST /api/workspaces/{id}/goals", s.handleCreateGoal)
	api.HandleFunc("PUT /api/workspaces/{id}/goals/{goalId}", s.handleUpdateGoal)
	api.HandleFunc("DELETE /api/workspaces/{id}/goals/{goalId}", s.handleDeleteGoal)
	api.HandleFunc("POST /api/workspaces/{id}/goals/{goalId}/decompose", s.handleDecomposeGoal)
	api.HandleFunc("POST /api/workspaces/{id}/goals/{goalId}/start", s.handleStartGoal)
	api.HandleFunc("POST /api/workspaces/{id}/goals/{goalId}/pause", s.handlePauseGoal)
	api.HandleFunc("GET /api/workspaces/{id}/code/search", s.handleCodeSearch)
	api.HandleFunc("GET /api/workspaces/{id}/code/file", s.handleCodeFilePreview)
	api.HandleFunc("GET /api/workspaces/{id}/code/todos", s.handleCodeTodos)
	api.HandleFunc("GET /api/workspaces/{id}/graph", s.handleGetCodeGraph)
	api.HandleFunc("POST /api/workspaces/{id}/graph/build", s.handleBuildCodeGraph)
	api.HandleFunc("GET /api/workspaces/{id}/graph/query", s.handleQueryCodeGraph)
	api.HandleFunc("GET /api/workspaces/{id}/graph/path", s.handleTraceCodeGraphPath)
	api.HandleFunc("GET /api/workspaces/{id}/graph/explain", s.handleExplainCodeGraphNode)
	api.HandleFunc("GET /api/workspaces/{id}/graph/analytics", s.handleGraphAnalytics)
	api.HandleFunc("POST /api/workspaces/{id}/graph/impact", s.handleGraphImpact)
	api.HandleFunc("POST /api/workspaces/{id}/graph/context-pack", s.handleGraphContextPack)
	api.HandleFunc("GET /api/workspaces/{id}/graph/symbol", s.handleGraphSymbolLookup)
	api.HandleFunc("GET /api/workspaces/{id}/graph/federated", s.handleGraphFederated)
	api.HandleFunc("POST /api/workspaces/{id}/graph/watcher/sync", s.handleGraphWatcherSync)
	api.HandleFunc("POST /api/workspaces/{id}/graph/ai-refactor", s.handleGraphAIRefactor)
	api.HandleFunc("GET /api/workspaces/{id}/graph/communities", s.handleGraphCommunities)
	api.HandleFunc("GET /api/workspaces/{id}/graph/arch-guard", s.handleGraphArchGuard)
	api.HandleFunc("PUT /api/workspaces/{id}/graph/arch-guard/rules", s.handleSaveGraphArchRules)
	api.HandleFunc("GET /api/workspaces/{id}/graph/history", s.handleGraphHistory)
	api.HandleFunc("POST /api/workspaces/{id}/graph/history", s.handleGraphHistory)
	api.HandleFunc("POST /api/workspaces/{id}/graph/subgraph", s.handleGraphSubgraph)
	api.HandleFunc("POST /api/workspaces/{id}/graph/export", s.handleGraphExport)
	api.HandleFunc("POST /api/workspaces/{id}/graph/gql", s.handleGraphGQL)
	api.HandleFunc("GET /api/workspaces/{id}/graph/contracts", s.handleGraphContractDrift)
	api.HandleFunc("GET /api/workspaces/{id}/graph/api-connections", s.handleGraphAPIConnections)
	api.HandleFunc("POST /api/workspaces/{id}/graph/plan", s.handleGraphTaskPlan)
	api.HandleFunc("POST /api/workspaces/{id}/graph/callchain", s.handleGraphCallChain)
	api.HandleFunc("GET /api/workspaces/{id}/graph/intel", s.handleGraphBackgroundIntel)
	api.HandleFunc("POST /api/workspaces/{id}/graph/intel", s.handleGraphBackgroundIntel)
	api.HandleFunc("GET /api/workspaces/{id}/graph/similar", s.handleGraphSimilar)
	api.HandleFunc("GET /api/workspaces/{id}/graph/duplicates", s.handleGraphDuplicates)
	api.HandleFunc("GET /api/workspaces/{id}/graph/git-diff", s.handleGraphGitArchDiff)
	api.HandleFunc("POST /api/workspaces/{id}/graph/refactor-preview", s.handleGraphRefactorPreview)
	api.HandleFunc("POST /api/workspaces/{id}/graph/memory-sync", s.handleGraphMemorySync)
	api.HandleFunc("POST /api/workspaces/{id}/graph/benchmark", s.handleGraphBenchmark)
	api.HandleFunc("GET /api/workspaces/{id}/graph/brief", s.handleGraphBrief)
	api.HandleFunc("POST /api/workspaces/{id}/graph/brief", s.handleGraphBrief)
	api.HandleFunc("GET /api/graph/watcher/status", s.handleGraphWatcherStatus)
	api.HandleFunc("POST /api/graph/watcher/toggle", s.handleGraphWatcherToggle)
	api.HandleFunc("GET /api/workspaces/{id}/repo/audit", s.handleAuditRepoReadiness)
	api.HandleFunc("POST /api/workspaces/{id}/repo/optimize", s.handleOptimizeRepo)
	api.HandleFunc("GET /api/workspaces/{id}/repo/audit-all", s.handleAuditWorkspaceAll)
	api.HandleFunc("POST /api/workspaces/{id}/repo/optimize-all", s.handleOptimizeWorkspaceAll)
	api.HandleFunc("GET /api/workspaces/{id}/context/pressure", s.handleGetContextPressure)
	api.HandleFunc("POST /api/workspaces/{id}/context/preview", s.handlePreviewContext)
	api.HandleFunc("GET /api/workflows/templates", s.handleWorkflowTemplates)
	api.HandleFunc("GET /api/workspaces/{id}/quality/latest", s.handleGetLatestQuality)
	api.HandleFunc("POST /api/workspaces/{id}/quality/run", s.handleRunQualityChecks)
	api.HandleFunc("POST /api/workspaces/{id}/quality/autofix", s.handleAutofixQuality)
	api.HandleFunc("GET /api/mcp/info", s.handleGetMCPInfo)
	api.HandleFunc("GET /api/workspaces/{id}/jobs/history", s.handleGetJobHistory)
	api.HandleFunc("GET /api/workspaces/{id}/automations", s.handleListAutomations)
	api.HandleFunc("POST /api/workspaces/{id}/automations", s.handleCreateAutomation)
	api.HandleFunc("PUT /api/workspaces/{id}/automations/{scheduleId}", s.handleUpdateAutomation)
	api.HandleFunc("DELETE /api/workspaces/{id}/automations/{scheduleId}", s.handleDeleteAutomation)
	api.HandleFunc("POST /api/workspaces/{id}/automations/{scheduleId}/run", s.handleRunAutomationNow)
	api.HandleFunc("POST /api/workspaces/{id}/automations/trigger", s.handleTriggerAutomationEvent)
	api.HandleFunc("POST /api/workspaces/{id}/automations/test-webhook", s.handleTestAutomationWebhook)
	api.HandleFunc("GET /api/workspaces/{id}/review/diff", s.handleScanDiffReview)
	api.HandleFunc("POST /api/workspaces/{id}/review/ai", s.handleLaunchAIDiffReview)
	api.HandleFunc("GET /api/workspaces/{id}/scripts", s.handleListProjectScripts)
	api.HandleFunc("POST /api/workspaces/{id}/scripts/run", s.handleRunProjectScript)
	api.HandleFunc("GET /api/browser/status", s.handleBrowserStatus)
	api.HandleFunc("POST /api/browser/navigate", s.handleBrowserNavigate)
	api.HandleFunc("POST /api/browser/screenshot", s.handleBrowserScreenshot)
	api.HandleFunc("GET /api/browser/dom", s.handleBrowserDOM)
	api.HandleFunc("POST /api/browser/click", s.handleBrowserClick)
	api.HandleFunc("POST /api/browser/type", s.handleBrowserType)
	api.HandleFunc("POST /api/browser/eval", s.handleBrowserEval)
	api.HandleFunc("GET /api/browser/logs", s.handleBrowserLogs)
	api.HandleFunc("POST /api/browser/close", s.handleBrowserClose)
	api.HandleFunc("GET /api/browser/presets", s.handleBrowserPresets)
	api.HandleFunc("GET /api/workspaces/{id}/browser/scenarios", s.handleListBrowserScenarios)
	api.HandleFunc("POST /api/workspaces/{id}/browser/scenarios", s.handleSaveBrowserScenario)
	api.HandleFunc("DELETE /api/workspaces/{id}/browser/scenarios/{scenarioId}", s.handleDeleteBrowserScenario)
	api.HandleFunc("GET /api/workspaces/{id}/browser/tests", s.handleListBrowserTests)
	api.HandleFunc("POST /api/workspaces/{id}/browser/test", s.handleRunBrowserTest)
	api.HandleFunc("POST /api/workspaces/{id}/browser/qa-agent", s.handleLaunchBrowserTestAgent)
	api.HandleFunc("GET /api/envarch/catalog", s.handleEnvArchCatalog)
	api.HandleFunc("POST /api/workspaces/{id}/envarch/analyze", s.handleEnvArchAnalyze)
	api.HandleFunc("POST /api/workspaces/{id}/envarch/apply", s.handleEnvArchApply)
	api.HandleFunc("POST /api/workspaces/{id}/envarch/ai-setup", s.handleEnvArchAISetup)
	api.HandleFunc("POST /api/workspaces/{id}/envarch/mcp-preview", s.handleEnvArchMCPPreview)
	api.HandleFunc("POST /api/workspaces/{id}/mcp/probe", s.handleProbeMCPServers)
	api.HandleFunc("POST /api/workspaces/{id}/mcp/call", s.handleCallMCPTool)
	api.HandleFunc("GET /api/workspaces/{id}/services", s.handleListServices)
	api.HandleFunc("POST /api/workspaces/{id}/services", s.handleCreateService)
	api.HandleFunc("DELETE /api/workspaces/{id}/services/{serviceId}", s.handleDeleteService)
	api.HandleFunc("POST /api/workspaces/{id}/services/start-all", s.handleStartAllServices)
	api.HandleFunc("POST /api/workspaces/{id}/services/stop-all", s.handleStopAllServices)
	api.HandleFunc("POST /api/workspaces/{id}/services/{serviceId}/start", s.handleStartService)
	api.HandleFunc("POST /api/workspaces/{id}/services/{serviceId}/stop", s.handleStopService)
	api.HandleFunc("POST /api/workspaces/{id}/services/{serviceId}/restart", s.handleRestartService)
	api.HandleFunc("GET /api/workspaces/{id}/services/{serviceId}/logs", s.handleGetServiceLogs)
	api.HandleFunc("POST /api/workspaces/{id}/services/{serviceId}/ai-debug", s.handleAIDebugService)
	api.HandleFunc("GET /api/workspaces/{id}/docker/overview", s.handleDockerOverview)
	api.HandleFunc("POST /api/workspaces/{id}/docker/containers/{containerId}/exec", s.handleDockerContainerExec)
	api.HandleFunc("GET /api/workspaces/{id}/docker/containers/{containerId}/inspect", s.handleDockerContainerInspect)
	api.HandleFunc("GET /api/workspaces/{id}/docker/containers/{containerId}/stats", s.handleDockerContainerStats)
	api.HandleFunc("POST /api/workspaces/{id}/docker/containers/{containerId}/{action}", s.handleDockerContainerAction)
	api.HandleFunc("GET /api/workspaces/{id}/docker/containers/{containerId}/logs", s.handleDockerContainerLogs)
	api.HandleFunc("POST /api/workspaces/{id}/docker/compose", s.handleDockerComposeAction)
	api.HandleFunc("GET /api/workspaces/{id}/env/report", s.handleEnvVaultReport)
	api.HandleFunc("POST /api/workspaces/{id}/env/sync", s.handleEnvVaultSync)
	api.HandleFunc("POST /api/workspaces/{id}/env/set", s.handleEnvVaultSet)
	api.HandleFunc("DELETE /api/workspaces/{id}/env/var", s.handleEnvVaultDelete)
	api.HandleFunc("POST /api/workspaces/{id}/env/sync-example", s.handleEnvVaultSyncExample)
	api.HandleFunc("GET /api/workspaces/{id}/worktrees", s.handleListWorktrees)
	api.HandleFunc("POST /api/workspaces/{id}/worktrees", s.handleCreateWorktree)
	api.HandleFunc("GET /api/workspaces/{id}/worktrees/diff", s.handleDiffWorktree)
	api.HandleFunc("POST /api/workspaces/{id}/worktrees/remove", s.handleRemoveWorktree)
	api.HandleFunc("POST /api/workspaces/{id}/worktrees/prune", s.handlePruneWorktrees)
	api.HandleFunc("POST /api/workspaces/{id}/worktrees/merge", s.handleMergeWorktree)
	api.HandleFunc("POST /api/workspaces/{id}/worktrees/lock", s.handleLockWorktree)
	api.HandleFunc("POST /api/workspaces/{id}/worktrees/unlock", s.handleUnlockWorktree)
	api.HandleFunc("POST /api/workspaces/{id}/worktrees/launch-agent", s.handleLaunchWorktreeAgent)
	api.HandleFunc("POST /api/workspaces/{id}/worktrees/pr", s.handleCreateWorktreePR)
	api.HandleFunc("GET /api/workspaces/{id}/api-studio/state", s.handleAPIStudioState)
	api.HandleFunc("POST /api/workspaces/{id}/api-studio/execute", s.handleAPIStudioExecute)
	api.HandleFunc("POST /api/workspaces/{id}/api-studio/saved", s.handleAPIStudioSaveRequest)
	api.HandleFunc("DELETE /api/workspaces/{id}/api-studio/saved/{requestId}", s.handleAPIStudioDeleteSaved)
	api.HandleFunc("POST /api/workspaces/{id}/api-studio/ai-debug", s.handleAPIStudioAIDebug)
	api.HandleFunc("GET /api/workspaces/{id}/api-studio/environments", s.handleAPIStudioListEnvs)
	api.HandleFunc("POST /api/workspaces/{id}/api-studio/environments", s.handleAPIStudioSaveEnv)
	api.HandleFunc("PUT /api/workspaces/{id}/api-studio/environments/{envId}", s.handleAPIStudioSaveEnv)
	api.HandleFunc("DELETE /api/workspaces/{id}/api-studio/environments/{envId}", s.handleAPIStudioDeleteEnv)
	api.HandleFunc("POST /api/workspaces/{id}/api-studio/export-curl", s.handleAPIStudioExportCURL)
	api.HandleFunc("POST /api/browser/audit", s.handleBrowserAudit)
	api.HandleFunc("POST /api/workspaces/{id}/browser/audit-fix", s.handleBrowserAuditFix)
	api.HandleFunc("GET /api/workspaces/{id}/snapshot/export", s.handleSnapshotExport)
	api.HandleFunc("POST /api/workspaces/{id}/snapshot/import", s.handleSnapshotImport)
	api.HandleFunc("GET /api/workspaces/{id}/handoffs", s.handleListHandoffs)
	api.HandleFunc("POST /api/workspaces/{id}/handoffs", s.handleCreateHandoff)
	api.HandleFunc("DELETE /api/workspaces/{id}/handoffs/{handoffId}", s.handleDeleteHandoff)
	api.HandleFunc("POST /api/workspaces/{id}/handoffs/{handoffId}/resume", s.handleResumeFromHandoff)
	api.HandleFunc("PUT /api/workspaces/{id}/ssh-groups", s.handleSetWorkspaceSSHGroups)
	api.HandleFunc("POST /api/workspaces/{id}/ssh-exec", s.handleAgentSSHExec)
	api.HandleFunc("POST /api/workspaces/{id}/layers/{layerId}/ssh-exec", s.handleAgentSSHExec)

	// Workspace Environments (K8s, Browser-QA, Knowledge & PostgreSQL Explorer)
	api.HandleFunc("GET /api/workspaces/{id}/environments", s.handleListEnvironments)
	api.HandleFunc("POST /api/workspaces/{id}/environments", s.handleCreateEnvironment)
	api.HandleFunc("POST /api/workspaces/{id}/environments/preset", s.handleCreateEnvironmentPreset)
	api.HandleFunc("PUT /api/workspaces/{id}/environments/{envId}", s.handleUpdateEnvironment)
	api.HandleFunc("DELETE /api/workspaces/{id}/environments/{envId}", s.handleDeleteEnvironment)
	api.HandleFunc("GET /api/workspaces/{id}/environments/{envId}/k8s", s.handleEnvironmentK8s)
	api.HandleFunc("POST /api/workspaces/{id}/environments/{envId}/knowledge", s.handleAddEnvironmentKnowledge)
	api.HandleFunc("DELETE /api/workspaces/{id}/environments/{envId}/knowledge/{entryId}", s.handleDeleteEnvironmentKnowledge)
	api.HandleFunc("POST /api/workspaces/{id}/environments/{envId}/db/test", s.handleEnvironmentDBTest)
	api.HandleFunc("GET /api/workspaces/{id}/environments/{envId}/db/tables", s.handleEnvironmentDBTables)
	api.HandleFunc("POST /api/workspaces/{id}/environments/{envId}/db/query", s.handleEnvironmentDBQuery)
	api.HandleFunc("POST /api/workspaces/{id}/environments/{envId}/browser-test", s.handleEnvironmentBrowserTest)
	api.HandleFunc("POST /api/workspaces/{id}/environments/{envId}/health", s.handleEnvironmentHealth)
	api.HandleFunc("GET /api/workspaces/{id}/environments/{envId}/k8s/pods/{podName}/logs", s.handleEnvironmentK8sPodLogs)
	api.HandleFunc("GET /api/workspaces/{id}/environments/{envId}/db/snippets", s.handleListEnvironmentDBSnippets)
	api.HandleFunc("POST /api/workspaces/{id}/environments/{envId}/db/snippets", s.handleCreateEnvironmentDBSnippet)
	api.HandleFunc("DELETE /api/workspaces/{id}/environments/{envId}/db/snippets/{snippetId}", s.handleDeleteEnvironmentDBSnippet)

	// Inbound GitHub / GitLab Webhooks configuration
	api.HandleFunc("GET /api/workspaces/{id}/webhooks/config", s.handleGetWebhookConfig)
	api.HandleFunc("PUT /api/workspaces/{id}/webhooks/config", s.handleUpdateWebhookConfig)

	// Live Event Bus Streams (WebSocket + SSE)
	api.HandleFunc("GET /api/events/ws", s.handleEventsWS)
	api.HandleFunc("GET /api/events/stream", s.handleEventsSSE)

	// Telemetry & Budgets
	api.HandleFunc("GET /api/telemetry/summary", s.handleTelemetrySummary)
	api.HandleFunc("GET /api/telemetry/metrics", s.handleSystemMetrics)
	api.HandleFunc("PUT /api/telemetry/budgets/{provider}", s.handleUpdateBudget)

	// DevOps Module 1: Release Planning
	api.HandleFunc("GET /api/releases/{workspaceId}", s.handleReleasePlan)
	api.HandleFunc("PUT /api/releases/{workspaceId}/checklist", s.handleUpdateReleaseChecklist)
	api.HandleFunc("POST /api/releases/{workspaceId}/refine", s.handleRefineReleaseNotes)

	// DevOps Module 2: Kubernetes (Inspector, Workloads, Logs, YAML, Describe & Deep Ops)
	api.HandleFunc("GET /api/k8s/overview", s.handleK8sOverview)
	api.HandleFunc("POST /api/k8s/transport", s.handleK8sSetTransport)
	api.HandleFunc("POST /api/k8s/context", s.handleK8sSwitchContext)
	api.HandleFunc("GET /api/k8s/namespaces", s.handleK8sNamespaces)
	api.HandleFunc("POST /api/k8s/namespaces", s.handleK8sCreateNamespace)
	api.HandleFunc("GET /api/k8s/nodes", s.handleK8sNodes)
	api.HandleFunc("GET /api/k8s/pods", s.handleK8sPods)
	api.HandleFunc("GET /api/k8s/workloads", s.handleK8sWorkloads)
	api.HandleFunc("GET /api/k8s/describe", s.handleK8sDescribe)
	api.HandleFunc("GET /api/k8s/yaml", s.handleK8sYAML)
	api.HandleFunc("GET /api/k8s/logs", s.handleK8sPodLogs)
	api.HandleFunc("POST /api/k8s/rollout-restart", s.handleK8sRolloutRestart)
	api.HandleFunc("POST /api/k8s/scale", s.handleK8sScaleDeployment)
	api.HandleFunc("POST /api/k8s/pods/delete", s.handleK8sDeletePod)
	api.HandleFunc("POST /api/k8s/exec", s.handleK8sExec)
	api.HandleFunc("POST /api/k8s/debug", s.handleK8sDebugPod)

	// DevOps Module 3: SSH Key Vault, SSH Groups, Host Exec & WebSocket Terminal
	api.HandleFunc("GET /api/ssh/hosts", s.handleListSSHHosts)
	api.HandleFunc("POST /api/ssh/hosts", s.handleAddSSHHost)
	api.HandleFunc("PUT /api/ssh/hosts/{hostId}", s.handleUpdateSSHHost)
	api.HandleFunc("DELETE /api/ssh/hosts/{hostId}", s.handleDeleteSSHHost)
	api.HandleFunc("POST /api/ssh/hosts/{hostId}/test", s.handleTestSSHHost)
	api.HandleFunc("POST /api/ssh/hosts/{hostId}/reset-host-key", s.handleResetSSHHostKey)
	api.HandleFunc("POST /api/ssh/hosts/{hostId}/exec", s.handleExecSSHHost)
	api.HandleFunc("GET /api/ssh/{hostId}/ws", s.handleSSHTerminalWS)
	api.HandleFunc("GET /api/ssh/keys", s.handleListSSHKeys)
	api.HandleFunc("GET /api/ssh/keys/discover", s.handleDiscoverSSHKeys)
	api.HandleFunc("POST /api/ssh/keys/generate", s.handleGenerateSSHKey)
	api.HandleFunc("POST /api/ssh/keys/import", s.handleImportSSHKey)
	api.HandleFunc("POST /api/ssh/keys/{keyId}/assign", s.handleAssignSSHKeyToHosts)
	api.HandleFunc("POST /api/ssh/keys/{keyId}/unlock", s.handleUnlockSSHKey)
	api.HandleFunc("POST /api/ssh/keys/{keyId}/lock", s.handleLockSSHKey)
	api.HandleFunc("DELETE /api/ssh/keys/{keyId}/passphrase", s.handleDeleteSSHKeyPassphrase)
	api.HandleFunc("DELETE /api/ssh/keys/{keyId}", s.handleDeleteSSHKey)
	api.HandleFunc("GET /api/ssh/groups", s.handleListSSHGroups)
	api.HandleFunc("POST /api/ssh/groups", s.handleCreateSSHGroup)
	api.HandleFunc("PUT /api/ssh/groups/{groupId}", s.handleUpdateSSHGroup)
	api.HandleFunc("DELETE /api/ssh/groups/{groupId}", s.handleDeleteSSHGroup)
	api.HandleFunc("POST /api/ssh/groups/{groupId}/exec", s.handleExecSSHGroup)

	s.mux.Handle("/api/", s.deps.Auth.Middleware(api))
	s.mux.Handle("/", webui.Handler())
}

// --- Public handlers ---

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"name":    "zenit-ops",
		"version": s.deps.Version,
	})
}

func (s *Server) handleAuthVerify(w http.ResponseWriter, r *http.Request) {
	if IsLocalRequest(r) {
		writeJSON(w, http.StatusOK, map[string]any{"valid": true, "local": true})
		return
	}
	if allowed, retryAfter := s.deps.Auth.CheckRateLimit(r); !allowed {
		s.deps.Auth.WriteRateLimited(w, retryAfter)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	tok := body.Token
	if tok == "" {
		tok = ExtractToken(r)
	}
	if !s.deps.Auth.Verify(tok) {
		if blocked, retryAfter := s.deps.Auth.RecordAuthFailure(r); blocked {
			s.deps.Auth.WriteRateLimited(w, retryAfter)
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]any{"valid": false, "error": "Ungültiger Zugangscode"})
		return
	}
	s.deps.Auth.RecordAuthSuccess(r)
	writeJSON(w, http.StatusOK, map[string]any{"valid": true})
}

// --- System & Providers ---

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	cfg := s.deps.Store.Snapshot()
	local := IsLocalRequest(r)
	info := map[string]any{
		"name":            "Zenit Ops",
		"version":         s.deps.Version,
		"port":            s.deps.Port,
		"localUrl":        s.deps.LocalURL,
		"lanUrl":          s.deps.LANURL,
		"dataDir":         s.deps.Store.DataDir(),
		"tokenPath":       s.deps.Auth.TokenPath(),
		"defaultProvider": cfg.DefaultProvider,
		"customProvider":  maskedCustomProvider(cfg.CustomProvider),
		"localSession":    local,
	}
	// Expose LAN access code in UI only to verified local loopback sessions so user can pair phone/tablet easily
	if local {
		info["lanAccessToken"] = s.deps.Auth.Token()
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleListProviders(w http.ResponseWriter, r *http.Request) {
	cfg := s.deps.Store.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"providers":       s.deps.Registry.Statuses(),
		"defaultProvider": cfg.DefaultProvider,
		"customProvider":  maskedCustomProvider(cfg.CustomProvider),
	})
}

func (s *Server) handleDiscoverProviders(w http.ResponseWriter, r *http.Request) {
	statuses := s.deps.Registry.DiscoverAll(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"providers": statuses,
	})
}

func (s *Server) handleSetDefaultProvider(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Provider) == "" {
		writeErr(w, http.StatusBadRequest, "provider is required")
		return
	}
	if _, ok := s.deps.Registry.Get(body.Provider); !ok {
		writeErr(w, http.StatusBadRequest, "unknown provider")
		return
	}
	if err := s.deps.Store.SetDefaultProvider(body.Provider); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"defaultProvider": body.Provider})
}

func (s *Server) handleSetCustomProvider(w http.ResponseWriter, r *http.Request) {
	var body config.CustomProviderConfig
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	// Keys absent from body.Env are deleted; empty or masked values keep the stored secret.
	// Any value containing "••••" is a mask (older UIs sent "abc••••yz") and must never become the secret.
	stored := s.deps.Store.Snapshot().CustomProvider.Env
	for k, v := range body.Env {
		masked := strings.Contains(v, "••••")
		if old, ok := stored[k]; ok && (v == "" || masked) {
			body.Env[k] = old
		} else if masked {
			writeErr(w, http.StatusBadRequest, "env "+k+": masked value without stored secret")
			return
		}
	}
	if err := s.deps.Store.SetCustomProvider(body); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.deps.Registry.UpdateCustom(body)
	statuses := s.deps.Registry.DiscoverAll(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"customProvider": maskedCustomProvider(body),
		"providers":      statuses,
	})
}

const envValueMask = "••••••"

// maskedCustomProvider returns a copy whose Env values (often API keys) are replaced by envValueMask.
func maskedCustomProvider(c config.CustomProviderConfig) config.CustomProviderConfig {
	if len(c.Env) == 0 {
		return c
	}
	env := make(map[string]string, len(c.Env))
	for k := range c.Env {
		env[k] = envValueMask
	}
	c.Env = env
	return c
}

// --- Workspaces, Harness, Docs, Subagents, Runner ---

type workspaceView struct {
	config.Workspace
	Runtime runner.WorkspaceRuntimeState `json:"runtime"`
}

func (s *Server) handleListWorkspaces(w http.ResponseWriter, r *http.Request) {
	list := s.deps.Store.ListWorkspaces()
	views := make([]workspaceView, len(list))
	for i, ws := range list {
		views[i] = workspaceView{
			Workspace: ws,
			Runtime:   s.deps.Runner.State(ws.ID),
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"workspaces": views})
}

func (s *Server) handleAddWorkspace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name            string `json:"name"`
		Path            string `json:"path"`
		Group           string `json:"group"`
		DefaultProvider string `json:"defaultProvider"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	ws, err := s.deps.Store.AddWorkspace(body.Name, body.Path, body.Group, body.DefaultProvider)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, workspaceView{
		Workspace: ws,
		Runtime:   s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleUpdateWorkspace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Name            string `json:"name"`
		Group           string `json:"group"`
		DefaultProvider string `json:"defaultProvider"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid request payload")
		return
	}
	ws, err := s.deps.Store.UpdateWorkspace(id, body.Name, body.Group, body.DefaultProvider)
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, workspaceView{
		Workspace: ws,
		Runtime:   s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleDeleteWorkspace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, hadWS := s.deps.Store.GetWorkspace(id)
	s.deps.Runner.StopWorkspace(id, true)
	if s.deps.DevStack != nil && hadWS {
		_ = s.deps.DevStack.StopAll(ws)
	}
	if s.repoChats != nil {
		_, _ = s.repoChats.StopAll(id)
	}
	s.getSelfDev().CancelWorkspace(id)
	if s.deps.Pipeline != nil {
		for _, run := range s.deps.Pipeline.ListRuns(id) {
			if run != nil && (run.Status == pipeline.RunRunning || run.Status == pipeline.RunAwaitingApproval || run.Status == pipeline.RunBlocked) {
				_, _ = s.deps.Pipeline.Abort(id, run.ID)
			}
		}
	}
	if s.deps.Scheduler != nil {
		for _, sched := range s.deps.Scheduler.List(id) {
			_ = s.deps.Scheduler.Delete(id, sched.ID)
		}
	}
	if err := s.deps.Store.DeleteWorkspace(id); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": id})
}

func (s *Server) handleSetupHarness(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	res, err := config.SetupHarness(ws.Path)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.deps.Bus.Publish(bus.Event{
		WorkspaceID: ws.ID,
		Provider:    "zenit-ops",
		AgentName:   "harness",
		Type:        bus.EventTask,
		Message:     fmt.Sprintf("1-Klick Harness-Setup (.agent/) abgeschlossen: %d erstellt, %d aktualisiert, %d geschützt/übersprungen.", len(res.Created), len(res.Updated), len(res.Skipped)),
		Data:        map[string]any{"result": res},
	})
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleReadDoc(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	content, err := config.ReadDoc(ws.Path, name)
	if err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "content": content})
}

func (s *Server) handleWriteDoc(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := config.WriteDoc(ws.Path, name, body.Content); err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	s.deps.Bus.Publish(bus.Event{
		WorkspaceID: ws.ID,
		Provider:    "zenit-ops",
		AgentName:   "user",
		Type:        bus.EventHandoff,
		Message:     fmt.Sprintf("%s gespeichert.", name),
	})
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "saved": true})
}

func (s *Server) handleListSubagents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	agents, err := config.ListSubagents(ws.Path)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": agents})
}

func (s *Server) handleSaveSubagent(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := config.SaveSubagent(ws.Path, name, body.Content); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "saved": true})
}

func (s *Server) handleRunJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Provider     string                `json:"provider"`
		Model        string                `json:"model"`
		Effort       string                `json:"effort"`
		Mode         string                `json:"mode"`
		Prompt       string                `json:"prompt"`
		AgentName    string                `json:"agentName"`
		Subagent     string                `json:"subagent"`
		Access       string                `json:"access"`
		TimeoutSec   int                   `json:"timeoutSec"`
		RunID        string                `json:"runId"`
		ParentSpanID string                `json:"parentSpanId"`
		Context      runner.ContextOptions `json:"context"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	job, err := s.deps.Runner.EnqueueWithOptions(ws, runner.EnqueueOptions{
		Provider:     body.Provider,
		Model:        body.Model,
		Effort:       body.Effort,
		Mode:         body.Mode,
		Prompt:       body.Prompt,
		AgentName:    body.AgentName,
		Subagent:     body.Subagent,
		Access:       body.Access,
		TimeoutSec:   body.TimeoutSec,
		RunID:        body.RunID,
		ParentSpanID: body.ParentSpanID,
		TaskSummary:  body.Prompt,
		Context:      body.Context,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func (s *Server) handleStopWorkspace(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, ok := s.deps.Store.GetWorkspace(id); !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		ClearQueue bool `json:"clearQueue"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	stopped, cleared := s.deps.Runner.StopWorkspace(id, body.ClearQueue)
	writeJSON(w, http.StatusOK, map[string]any{
		"stoppedActive": stopped,
		"clearedQueue":  cleared,
		"runtime":       s.deps.Runner.State(id),
	})
}

func (s *Server) handleCancelQueuedJob(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	jobID := r.PathValue("jobId")
	ok := s.deps.Runner.CancelQueuedJob(id, jobID)
	if !ok {
		writeErr(w, http.StatusNotFound, "queued job not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"canceled": jobID,
		"runtime":  s.deps.Runner.State(id),
	})
}

func (s *Server) handleWorkspaceEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 200
	}
	events := s.deps.Bus.History(id, limit)
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

// --- Git Operations ---

func (s *Server) handleGitStatus(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	writeJSON(w, http.StatusOK, gitops.Status(r.Context(), ws.Path))
}

func (s *Server) handleGitDiff(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	file := r.URL.Query().Get("file")
	diff, err := gitops.Diff(r.Context(), ws.Path, file)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"diff": diff, "file": file})
}

func (s *Server) handleGitWIP(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	res, err := gitops.WIPCommit(r.Context(), ws.Path, body.Message)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// gitPullPushResponse provides a single consistent JSON contract for /git/pull and /git/push
// regardless of whether s.deps.Forge is attached, preserving both GitSyncResult and ActionResult fields.
type gitPullPushResponse struct {
	gitforge.GitSyncResult
	Action  string `json:"action"`
	Success bool   `json:"success"`
}

func writeGitPullPushSyncResult(w http.ResponseWriter, operation string, res gitforge.GitSyncResult, err error) {
	if strings.TrimSpace(res.Operation) == "" {
		res.Operation = operation
	}
	failed := err != nil || !res.OK
	if failed {
		res.OK = false
		if strings.TrimSpace(res.Error) == "" {
			if err != nil {
				res.Error = err.Error()
			} else if strings.TrimSpace(res.Output) != "" {
				res.Error = strings.TrimSpace(res.Output)
			} else {
				res.Error = "git " + operation + " failed"
			}
		}
		if strings.TrimSpace(res.Output) == "" {
			res.Output = res.Error
		}
	}
	resp := gitPullPushResponse{
		GitSyncResult: res,
		Action:        res.Operation,
		Success:       res.OK,
	}
	if failed {
		writeJSON(w, http.StatusBadRequest, resp)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) resolveWorkspacePullPushPath(w http.ResponseWriter, r *http.Request, ws config.Workspace, bodyLayerID string) (string, bool) {
	lid := firstNonEmptyTrimmed(bodyLayerID, r.URL.Query().Get("layerId"))
	if lid == "" || lid == "root" {
		return ws.Path, true
	}
	layer, found := findLayer(ws, lid)
	if !found {
		writeErr(w, http.StatusNotFound, "layer not found")
		return "", false
	}
	return resolveWorkspaceLayerPath(ws.Path, layer.Path), true
}

func (s *Server) handleGitPull(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		LayerID       string `json:"layerId"`
		InstanceID    string `json:"instanceId"`
		Remote        string `json:"remote"`
		Branch        string `json:"branch"`
		Rebase        bool   `json:"rebase"`
		Autostash     bool   `json:"autostash"`
		UseTokenHTTPS bool   `json:"useTokenHttps"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	targetPath, ok := s.resolveWorkspacePullPushPath(w, r, ws, body.LayerID)
	if !ok {
		return
	}
	if s.deps.Forge != nil {
		syncRes, err := s.deps.Forge.Pull(r.Context(), targetPath, gitforge.GitPullRequest{
			InstanceID:    body.InstanceID,
			Remote:        body.Remote,
			Branch:        body.Branch,
			Rebase:        body.Rebase,
			Autostash:     body.Autostash,
			UseTokenHTTPS: body.UseTokenHTTPS,
		})
		writeGitPullPushSyncResult(w, "pull", syncRes, err)
		return
	}
	res, err := gitops.Pull(r.Context(), targetPath)
	syncRes := gitforge.GitSyncResult{
		OK:        err == nil && res.Success,
		Operation: "pull",
		Branch:    strings.TrimSpace(body.Branch),
		Remote:    strings.TrimSpace(body.Remote),
		Output:    res.Output,
	}
	if syncRes.Branch == "" {
		if st := gitops.Status(r.Context(), targetPath); st.IsGitRepo {
			syncRes.Branch = st.Branch
		}
	}
	if err != nil {
		syncRes.Error = err.Error()
	}
	writeGitPullPushSyncResult(w, "pull", syncRes, err)
}

func (s *Server) handleGitPush(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		LayerID        string `json:"layerId"`
		InstanceID     string `json:"instanceId"`
		Remote         string `json:"remote"`
		Branch         string `json:"branch"`
		CommitMessage  string `json:"commitMessage"`
		SetUpstream    bool   `json:"setUpstream"`
		PushTags       bool   `json:"pushTags"`
		ForceWithLease bool   `json:"forceWithLease"`
		UseTokenHTTPS  bool   `json:"useTokenHttps"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	targetPath, ok := s.resolveWorkspacePullPushPath(w, r, ws, body.LayerID)
	if !ok {
		return
	}
	if s.deps.Forge != nil {
		syncRes, err := s.deps.Forge.Push(r.Context(), targetPath, gitforge.GitPushRequest{
			InstanceID:     body.InstanceID,
			Remote:         body.Remote,
			Branch:         body.Branch,
			CommitMessage:  body.CommitMessage,
			SetUpstream:    body.SetUpstream,
			PushTags:       body.PushTags,
			ForceWithLease: body.ForceWithLease,
			UseTokenHTTPS:  body.UseTokenHTTPS,
		})
		writeGitPullPushSyncResult(w, "push", syncRes, err)
		return
	}
	res, err := gitops.Push(r.Context(), targetPath)
	syncRes := gitforge.GitSyncResult{
		OK:        err == nil && res.Success,
		Operation: "push",
		Branch:    strings.TrimSpace(body.Branch),
		Remote:    strings.TrimSpace(body.Remote),
		Output:    res.Output,
	}
	if syncRes.Branch == "" {
		if st := gitops.Status(r.Context(), targetPath); st.IsGitRepo {
			syncRes.Branch = st.Branch
		}
	}
	if err != nil {
		syncRes.Error = err.Error()
	}
	writeGitPullPushSyncResult(w, "push", syncRes, err)
}

// --- Live Event Bus Streams (WebSocket + SSE) ---

func parseEventFilter(r *http.Request) bus.EventFilter {
	q := r.URL.Query()
	agent := strings.TrimSpace(q.Get("agent"))
	if agent == "" {
		agent = strings.TrimSpace(q.Get("agentName"))
	}
	return bus.EventFilter{
		WorkspaceID:  strings.TrimSpace(q.Get("workspaceId")),
		RunID:        strings.TrimSpace(q.Get("runId")),
		LayerID:      strings.TrimSpace(q.Get("layerId")),
		Types:        bus.ParseEventTypes(q.Get("types")),
		ExcludeTypes: bus.ParseEventTypes(q.Get("excludeTypes")),
		AgentName:    agent,
	}
}

func (s *Server) handleEventsWS(w http.ResponseWriter, r *http.Request) {
	filter := parseEventFilter(r)
	wsID := filter.WorkspaceID
	upgrader := eventWSUpgrader
	upgrader.CheckOrigin = s.checkWebSocketOrigin
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer conn.Close()

	ch, unsub := s.deps.Bus.Subscribe(wsID)
	defer unsub()

	// Drain client pings / detect disconnect
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-closed:
			return
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if !filter.IsEmpty() && !bus.MatchesFilter(ev, filter) {
				continue
			}
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteJSON(ev); err != nil {
				return
			}
		case <-ticker.C:
			_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if err := conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}

func (s *Server) handleEventsSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	filter := parseEventFilter(r)
	wsID := filter.WorkspaceID

	sinceID := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if sinceID == "" {
		sinceID = strings.TrimSpace(r.URL.Query().Get("lastEventId"))
	}
	if sinceID == "" {
		sinceID = strings.TrimSpace(r.URL.Query().Get("sinceId"))
	}

	tailLimit := 0
	if rawTail := strings.TrimSpace(r.URL.Query().Get("tail")); rawTail != "" {
		if n, err := strconv.Atoi(rawTail); err == nil && n > 0 {
			if n > 500 {
				n = 500
			}
			tailLimit = n
		}
	}

	// Subscribe first so live events published during history replay cannot be missed.
	ch, unsub := s.deps.Bus.Subscribe(wsID)
	defer unsub()

	_, _ = fmt.Fprint(w, "retry: 3000\n\n")
	flusher.Flush()

	writeEvent := func(ev bus.Event) {
		data, err := json.Marshal(ev)
		if err != nil {
			return
		}
		evType := strings.TrimSpace(string(ev.Type))
		if evType == "" {
			evType = "message"
		}
		if ev.ID != "" {
			_, _ = fmt.Fprintf(w, "id: %s\nevent: %s\ndata: %s\n\n", ev.ID, evType, data)
		} else {
			_, _ = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", evType, data)
		}
		flusher.Flush()
	}

	seen := make(map[string]struct{})
	if sinceID != "" || tailLimit > 0 {
		fetchLimit := 500
		if tailLimit > 0 && sinceID == "" {
			fetchLimit = tailLimit
			if !filter.IsEmpty() && fetchLimit < 500 {
				fetchLimit = min(max(tailLimit*4, 200), 500)
			}
		}
		history := s.deps.Bus.HistorySince(wsID, sinceID, fetchLimit)
		matched := make([]bus.Event, 0, len(history))
		for _, ev := range history {
			if !bus.MatchesFilter(ev, filter) {
				continue
			}
			matched = append(matched, ev)
		}
		if tailLimit > 0 && len(matched) > tailLimit {
			matched = matched[len(matched)-tailLimit:]
		}
		for _, ev := range matched {
			if ev.ID != "" {
				seen[ev.ID] = struct{}{}
			}
			writeEvent(ev)
		}
	}

	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if !bus.MatchesFilter(ev, filter) {
				continue
			}
			if ev.ID != "" {
				if _, dup := seen[ev.ID]; dup {
					continue
				}
			}
			writeEvent(ev)
		case <-ticker.C:
			_, _ = fmt.Fprint(w, ": keepalive\n\n")
			flusher.Flush()
		}
	}
}

// --- Telemetry & Budgets ---

func (s *Server) handleTelemetrySummary(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Guardian.Summary())
}

func (s *Server) handleSystemMetrics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Runner.SystemMetrics())
}

func (s *Server) handleUpdateBudget(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	var limit config.BudgetLimit
	if err := json.NewDecoder(r.Body).Decode(&limit); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := s.deps.Store.SetBudget(provider, limit); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.deps.Guardian.Check(provider))
}

// --- DevOps Module 1: Releases ---

func resolveReleaseTarget(ws config.Workspace, layerID string) (string, string, string) {
	layerID = strings.TrimSpace(layerID)
	if layerID != "" {
		for _, l := range ws.Layers {
			if l.ID == layerID {
				resolved := config.ResolveLayerPath(ws.Path, l.Path, l.Role)
				name := strings.TrimSpace(l.Name)
				if name == "" {
					name = l.ID
				}
				return ws.ID + ":" + l.ID, ws.Name + " / " + name, resolved
			}
		}
	}
	return ws.ID, ws.Name, ws.Path
}

func (s *Server) handleReleasePlan(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("workspaceId"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	layerID := strings.TrimSpace(r.URL.Query().Get("layerId"))
	key, name, repoPath := resolveReleaseTarget(ws, layerID)
	plan, err := s.deps.Releases.Plan(r.Context(), key, name, repoPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) handleUpdateReleaseChecklist(w http.ResponseWriter, r *http.Request) {
	wsID := r.PathValue("workspaceId")
	var body struct {
		LayerID   string                   `json:"layerId"`
		Checklist []releases.ChecklistItem `json:"checklist"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	layerID := strings.TrimSpace(body.LayerID)
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layerId"))
	}
	key := wsID
	if layerID != "" {
		key = wsID + ":" + layerID
	}
	updated, err := s.deps.Releases.UpdateChecklist(key, body.Checklist)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"checklist": updated})
}

func (s *Server) handleRefineReleaseNotes(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("workspaceId"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Provider string `json:"provider"`
		LayerID  string `json:"layerId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	layerID := strings.TrimSpace(body.LayerID)
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layerId"))
	}
	key, name, repoPath := resolveReleaseTarget(ws, layerID)
	plan, err := s.deps.Releases.Plan(r.Context(), key, name, repoPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	prompt := s.deps.Releases.BuildRefinePrompt(plan)
	scopedWS := ws
	if repoPath != "" {
		scopedWS.Path = repoPath
	}
	job, err := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:  body.Provider,
		Mode:      "release_notes",
		Prompt:    prompt,
		AgentName: "master->release",
		LayerID:   layerID,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": job})
}

// --- DevOps Module 2: Kubernetes ---

func (s *Server) handleK8sOverview(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Kubernetes.Overview(r.Context()))
}

func (s *Server) handleK8sNamespaces(w http.ResponseWriter, r *http.Request) {
	ctxName := r.URL.Query().Get("context")
	ns, err := s.deps.Kubernetes.Namespaces(r.Context(), ctxName)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"namespaces": ns})
}

func (s *Server) handleK8sPods(w http.ResponseWriter, r *http.Request) {
	ctxName := r.URL.Query().Get("context")
	ns := r.URL.Query().Get("namespace")
	pods, err := s.deps.Kubernetes.Pods(r.Context(), ctxName, ns)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"pods": pods})
}

// --- DevOps Module 3: SSH Client ---

func (s *Server) handleListSSHHosts(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"hosts": s.deps.SSH.List()})
}

func (s *Server) handleAddSSHHost(w http.ResponseWriter, r *http.Request) {
	// Strictly decode only allowed fields (never accept passwords)
	var body struct {
		Name        string   `json:"name"`
		Host        string   `json:"host"`
		Port        int      `json:"port"`
		User        string   `json:"user"`
		KeyID       string   `json:"keyId"`
		KeyPath     string   `json:"keyPath"`
		GroupIDs    []string `json:"groupIds"`
		Description string   `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	h, err := s.deps.SSH.Add(sshclient.Host{
		Name:        body.Name,
		Host:        body.Host,
		Port:        body.Port,
		User:        body.User,
		KeyID:       body.KeyID,
		KeyPath:     body.KeyPath,
		GroupIDs:    body.GroupIDs,
		Description: body.Description,
	})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, h)
}

func (s *Server) handleDeleteSSHHost(w http.ResponseWriter, r *http.Request) {
	hostID := r.PathValue("hostId")
	if err := s.deps.SSH.Delete(hostID); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": hostID})
}

func (s *Server) handleSSHTerminalWS(w http.ResponseWriter, r *http.Request) {
	hostID := r.PathValue("hostId")
	if s.deps.SSH == nil {
		writeErr(w, http.StatusServiceUnavailable, "ssh store not configured")
		return
	}
	// An interactive shell cannot be checked against a command policy, so read-only hosts get no terminal.
	// Same predicate as CheckGroupCommandAllowed: every mode other than read-write is read-only.
	for _, grp := range s.deps.SSH.ListGroups() {
		if grp.AccessMode != sshclient.AccessReadWrite && slices.Contains(grp.HostIDs, hostID) {
			writeErr(w, http.StatusForbidden, fmt.Sprintf("Host gehört zur Read-only-Gruppe %q: kein interaktives Terminal.", grp.Name))
			return
		}
	}
	s.deps.SSH.HandleTerminalWS(w, r, hostID)
}

// --- Helpers ---

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

// StartMetricsLoop periodically broadcasts live system metrics over the central EventBus.
func StartMetricsLoop(ctx context.Context, r *runner.Runner, b *bus.Bus, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m := r.SystemMetrics()
			b.Publish(bus.Event{
				WorkspaceID: "global",
				Provider:    "zenit-ops",
				AgentName:   "metrics",
				Type:        bus.EventMetric,
				Message:     fmt.Sprintf("CPU %.1f%% | RAM %.0fMB | Active %d | Queue %d", m.CPUPercent, m.HostMemUsedMB, m.ActiveProcesses, m.QueueLength),
				Data:        map[string]any{"metrics": m},
			})
		}
	}
}
