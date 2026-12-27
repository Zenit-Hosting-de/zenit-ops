package server

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"runtime/debug"
	"strings"
	"sync"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/autopilot"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/environments"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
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
	bgWG      sync.WaitGroup
}

// WaitBackground blocks until all server-managed background goroutines
// (such as async task triage) have exited, or until ctx expires.
func (s *Server) WaitBackground(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	done := make(chan struct{})
	go func() {
		s.bgWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

const maxAPIBodyBytes = 10 << 20 // 10 MiB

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
	if deps.SSH != nil {
		deps.SSH.SetOriginChecker(s.checkWebSocketOrigin)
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

type trackedResponseWriter struct {
	http.ResponseWriter
	wroteHeader bool
}

func (tw *trackedResponseWriter) WriteHeader(code int) {
	tw.wroteHeader = true
	tw.ResponseWriter.WriteHeader(code)
}

func (tw *trackedResponseWriter) Write(p []byte) (int, error) {
	tw.wroteHeader = true
	return tw.ResponseWriter.Write(p)
}

func (tw *trackedResponseWriter) Flush() {
	if f, ok := tw.ResponseWriter.(http.Flusher); ok {
		tw.wroteHeader = true
		f.Flush()
	}
}

func (tw *trackedResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hj, ok := tw.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("hijacking not supported")
	}
	conn, brw, err := hj.Hijack()
	if err == nil {
		tw.wroteHeader = true
	}
	return conn, brw, err
}

func (tw *trackedResponseWriter) Unwrap() http.ResponseWriter {
	return tw.ResponseWriter
}

const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self' ws: wss:; worker-src 'self'; object-src 'none'; base-uri 'self'; frame-ancestors 'self'; form-action 'self'"

// Handler returns the root http.Handler with panic recovery, strict CORS/CSRF protection,
// API request body limits, security headers, and gzip response compression.
func (s *Server) Handler() http.Handler {
	gzipMux := GzipMiddleware(s.mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tw := &trackedResponseWriter{ResponseWriter: w}
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("[zenit-ops] HTTP panic recovered on %s %s: %v\n%s", r.Method, r.URL.Path, rec, string(debug.Stack()))
				if !tw.wroteHeader {
					writeErr(tw, http.StatusInternalServerError, "Interner Serverfehler abgefangen (Auto-Recovery)")
				}
			}
		}()
		tw.Header().Set("X-Content-Type-Options", "nosniff")
		tw.Header().Set("X-Frame-Options", "SAMEORIGIN")
		tw.Header().Add("Vary", "Origin")
		tw.Header().Set("Referrer-Policy", "no-referrer")
		tw.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
		tw.Header().Set("Content-Security-Policy", contentSecurityPolicy)
		if r.TLS != nil || (isTrustedReverseProxy(r) && forwardedProto(r) == "https") {
			tw.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			tw.Header().Set("Cache-Control", "no-store")
		}

		origin := strings.TrimSpace(r.Header.Get("Origin"))
		originAllowed := origin != "" && s.isAllowedOrigin(r, origin)
		if originAllowed {
			tw.Header().Set("Access-Control-Allow-Origin", origin)
			tw.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Zenit-Token, Last-Event-ID")
			tw.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, PATCH, DELETE, OPTIONS")
		}
		if r.Method == http.MethodOptions {
			if origin != "" && !originAllowed {
				writeErr(tw, http.StatusForbidden, "forbidden: origin not allowed")
				return
			}
			tw.WriteHeader(http.StatusNoContent)
			return
		}

		// CSRF defense for mutating requests (including loopback sessions where token auth is bypassed).
		if isMutatingMethod(r.Method) {
			if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
				writeErr(tw, http.StatusForbidden, "forbidden: cross-site request blocked")
				return
			}
			if origin != "" && !originAllowed {
				writeErr(tw, http.StatusForbidden, "forbidden: origin not allowed")
				return
			}
		}

		// Enforce global 10 MiB request body limit for all /api/ endpoints.
		if strings.HasPrefix(r.URL.Path, "/api/") {
			if r.ContentLength > maxAPIBodyBytes {
				writeErr(tw, http.StatusRequestEntityTooLarge, "request body exceeds maximum allowed size (10 MiB)")
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(tw, r.Body, maxAPIBodyBytes)
			}
		}

		gzipMux.ServeHTTP(tw, r)
	})
}

func (s *Server) registerRoutes() {
	// Public endpoints
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/auth/status", s.handleAuthStatus)
	s.mux.HandleFunc("POST /api/auth/verify", s.handleAuthVerify)
	s.mux.HandleFunc("POST /api/workspaces/{id}/webhooks/{provider}", s.handleInboundWebhook)

	// Protected API router
	api := http.NewServeMux()
	s.registerCoreRoutes(api)
	s.registerPipelineGraphRoutes(api)
	s.registerGitRoutes(api)
	s.registerDevOpsRoutes(api)

	s.mux.Handle("/api/", s.deps.Auth.Middleware(api))
	s.mux.Handle("/", webui.Handler())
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
