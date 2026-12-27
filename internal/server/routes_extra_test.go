package server

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

type parsedRoute struct {
	file    string
	method  string
	path    string
	pattern string
}

var (
	extraRouteFiles = []string{
		"routes_core.go",
		"routes_devops.go",
		"routes_git.go",
		"routes_pipeline_graph.go",
	}
	extraRouteWildcardRe = regexp.MustCompile(`\{([^}]+)\}`)
)

func parseRegisteredAPIRoutes(t *testing.T, files []string) []parsedRoute {
	t.Helper()
	fset := token.NewFileSet()
	var routes []parsedRoute

	for _, fname := range files {
		file, err := parser.ParseFile(fset, fname, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", fname, err)
		}
		fileCount := 0
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok || len(call.Args) != 2 {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "HandleFunc" {
				return true
			}
			ident, ok := sel.X.(*ast.Ident)
			if !ok || ident.Name != "api" {
				return true
			}
			lit, ok := call.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				t.Errorf("%s: expected string literal pattern in api.HandleFunc", fname)
				return true
			}
			pattern, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Errorf("%s: unquote pattern %s: %v", fname, lit.Value, err)
				return true
			}
			parts := strings.SplitN(pattern, " ", 2)
			if len(parts) != 2 {
				t.Errorf("%s: pattern %q must include HTTP method and path", fname, pattern)
				return true
			}
			routes = append(routes, parsedRoute{
				file:    fname,
				method:  parts[0],
				path:    parts[1],
				pattern: pattern,
			})
			fileCount++
			return true
		})
		if fileCount == 0 {
			t.Fatalf("%s: parsed 0 api.HandleFunc routes", fname)
		}
	}
	return routes
}

func materializeRoutePath(pathPattern string) string {
	return extraRouteWildcardRe.ReplaceAllString(pathPattern, "sample-$1")
}

func newExtraReq(method, target, remoteAddr, host string) *http.Request {
	req := httptest.NewRequest(method, target, nil)
	req.RemoteAddr = remoteAddr
	req.Host = host
	return req
}

func decodeJSONObject(t *testing.T, body []byte) map[string]any {
	t.Helper()
	var payload map[string]any
	dec := json.NewDecoder(strings.NewReader(string(body)))
	if err := dec.Decode(&payload); err != nil {
		t.Fatalf("body is not valid JSON object (%q): %v", string(body), err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		t.Fatalf("unexpected trailing data in JSON body (%q): %v", string(body), err)
	}
	return payload
}

func assertJSONErrorResponse(t *testing.T, rec *httptest.ResponseRecorder, wantStatus int) map[string]any {
	t.Helper()
	if rec.Code != wantStatus {
		t.Fatalf("status = %d, want %d (body=%q)", rec.Code, wantStatus, rec.Body.String())
	}
	ct := rec.Header().Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json prefix", ct)
	}
	payload := decodeJSONObject(t, rec.Body.Bytes())
	errMsg, ok := payload["error"].(string)
	if !ok || strings.TrimSpace(errMsg) == "" {
		t.Fatalf("expected non-empty JSON error field, got %v", payload)
	}
	return payload
}

func TestRoutesExtraRegistrationAndPrecedence(t *testing.T) {
	env := newIntegrationEnv(t, "test-token-routes-extra-reg")
	routes := parseRegisteredAPIRoutes(t, extraRouteFiles)

	api := http.NewServeMux()
	env.srv.registerCoreRoutes(api)
	env.srv.registerPipelineGraphRoutes(api)
	env.srv.registerGitRoutes(api)
	env.srv.registerDevOpsRoutes(api)

	seen := make(map[string]string, len(routes))
	methodsByPath := make(map[string]map[string]bool)
	for _, rt := range routes {
		if !strings.HasPrefix(rt.path, "/api/") {
			t.Errorf("%s: route %q does not start with /api/", rt.file, rt.pattern)
		}
		switch rt.method {
		case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		default:
			t.Errorf("%s: unexpected method %q in %q", rt.file, rt.method, rt.pattern)
		}
		if prev, exists := seen[rt.pattern]; exists {
			t.Errorf("duplicate route pattern %q in %s and %s", rt.pattern, prev, rt.file)
		}
		seen[rt.pattern] = rt.file

		samplePath := materializeRoutePath(rt.path)
		if methodsByPath[samplePath] == nil {
			methodsByPath[samplePath] = make(map[string]bool)
		}
		methodsByPath[samplePath][rt.method] = true

		req := httptest.NewRequest(rt.method, samplePath, nil)
		h, gotPattern := api.Handler(req)
		if h == nil || gotPattern != rt.pattern {
			t.Errorf("%s: %s %s matched pattern %q, want %q", rt.file, rt.method, samplePath, gotPattern, rt.pattern)
		}
	}

	// Verify static route segments beat sibling wildcard routes in Go ServeMux.
	precedenceCases := []struct {
		method      string
		target      string
		wantPattern string
	}{
		{http.MethodPost, "/api/workspaces/import", "POST /api/workspaces/import"},
		{http.MethodPost, "/api/workspaces/solution", "POST /api/workspaces/solution"},
		{http.MethodPost, "/api/workspaces/ws-1/services/start-all", "POST /api/workspaces/{id}/services/start-all"},
		{http.MethodPost, "/api/workspaces/ws-1/services/stop-all", "POST /api/workspaces/{id}/services/stop-all"},
		{http.MethodPost, "/api/workspaces/ws-1/docker/containers/c-1/exec", "POST /api/workspaces/{id}/docker/containers/{containerId}/exec"},
		{http.MethodGet, "/api/workspaces/ws-1/docker/containers/c-1/inspect", "GET /api/workspaces/{id}/docker/containers/{containerId}/inspect"},
		{http.MethodGet, "/api/workspaces/ws-1/docker/containers/c-1/stats", "GET /api/workspaces/{id}/docker/containers/{containerId}/stats"},
		{http.MethodGet, "/api/workspaces/ws-1/docker/containers/c-1/logs", "GET /api/workspaces/{id}/docker/containers/{containerId}/logs"},
		{http.MethodPost, "/api/workspaces/ws-1/docker/containers/c-1/restart", "POST /api/workspaces/{id}/docker/containers/{containerId}/{action}"},
		{http.MethodGet, "/api/ssh/keys/discover", "GET /api/ssh/keys/discover"},
		{http.MethodGet, "/api/workspaces/ws-1/forge/pipelines/jobs/job-9/log", "GET /api/workspaces/{id}/forge/pipelines/jobs/{jobId}/log"},
		{http.MethodPost, "/api/workspaces/ws-1/environments/preset", "POST /api/workspaces/{id}/environments/preset"},
		{http.MethodGet, "/api/workspaces/ws-1/forge/releases/plan", "GET /api/workspaces/{id}/forge/releases/plan"},
		{http.MethodPost, "/api/workspaces/ws-1/repo-chats/send", "POST /api/workspaces/{id}/repo-chats/send"},
		{http.MethodGet, "/api/workspaces/ws-1/ltm/search", "GET /api/workspaces/{id}/ltm/search"},
		{http.MethodPost, "/api/workspaces/ws-1/tasks/assist", "POST /api/workspaces/{id}/tasks/assist"},
		{http.MethodPost, "/api/workspaces/ws-1/automations/trigger", "POST /api/workspaces/{id}/automations/trigger"},
		{http.MethodPost, "/api/workspaces/ws-1/automations/test-webhook", "POST /api/workspaces/{id}/automations/test-webhook"},
		{http.MethodGet, "/api/workspaces/ws-1/git/client/stashes/diff", "GET /api/workspaces/{id}/git/client/stashes/diff"},
		{http.MethodGet, "/api/workspaces/ws-1/worktrees/diff", "GET /api/workspaces/{id}/worktrees/diff"},
		{http.MethodGet, "/api/workspaces/ws-1/self-dev/runs/run-1", "GET /api/workspaces/{id}/self-dev/runs/{runId}"},
		{http.MethodPost, "/api/workspaces/ws-1/subagents/spawn", "POST /api/workspaces/{id}/subagents/spawn"},
	}
	for _, tc := range precedenceCases {
		req := httptest.NewRequest(tc.method, tc.target, nil)
		_, gotPattern := api.Handler(req)
		if gotPattern != tc.wantPattern {
			t.Errorf("precedence %s %s matched %q, want %q", tc.method, tc.target, gotPattern, tc.wantPattern)
		}
	}

	// Verify an unregistered HTTP method on every materialized path resolves to 405 Method Not Allowed.
	candidateMethods := []string{
		http.MethodDelete,
		http.MethodPatch,
		http.MethodPut,
		http.MethodPost,
		http.MethodGet,
	}
	samplePaths := make([]string, 0, len(methodsByPath))
	for p := range methodsByPath {
		samplePaths = append(samplePaths, p)
	}
	sort.Strings(samplePaths)
	for _, p := range samplePaths {
		registered := methodsByPath[p]
		badMethod := ""
		for _, m := range candidateMethods {
			if !registered[m] {
				badMethod = m
				break
			}
		}
		if badMethod == "" {
			continue
		}
		req := httptest.NewRequest(badMethod, p, nil)
		h, gotPattern := api.Handler(req)
		if gotPattern != "" && strings.Contains(gotPattern, "{") && strings.HasPrefix(gotPattern, badMethod+" ") {
			// A sibling wildcard route (e.g. DELETE /api/ssh/keys/{keyId} or GET /api/workspaces/{id}/pipeline/{runId})
			// legitimately matches this literal path segment for badMethod instead of returning 405.
			continue
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s %s (pattern %q) status = %d, want 405", badMethod, p, gotPattern, rec.Code)
			continue
		}
		allow := rec.Header().Get("Allow")
		for m := range registered {
			if !strings.Contains(allow, m) {
				t.Errorf("%s %s Allow = %q, missing registered method %s", badMethod, p, allow, m)
			}
		}
	}
}

func TestRoutesExtraMethodNotAllowedAndNotFound(t *testing.T) {
	const token = "test-token-routes-extra-405"
	env := newIntegrationEnv(t, token)
	handler := env.srv.Handler()

	disallowedCases := []struct {
		name      string
		method    string
		path      string
		wantAllow string
	}{
		{"core_system_info_delete", http.MethodDelete, "/api/system/info", http.MethodGet},
		{"core_rules_presets_post", http.MethodPost, "/api/rules/presets", http.MethodGet},
		{"core_stream_ticket_get", http.MethodGet, "/api/auth/stream-ticket", http.MethodPost},
		{"core_workspaces_patch", http.MethodPatch, "/api/workspaces", http.MethodGet},
		{"core_workspace_events_post", http.MethodPost, "/api/workspaces/ws-1/events", http.MethodGet},
		{"graph_multi_project_get", http.MethodGet, "/api/graph/multi-project", http.MethodPost},
		{"pipeline_pr_review_settings_delete", http.MethodDelete, "/api/settings/pr-review", http.MethodPut},
		{"pipeline_start_put", http.MethodPut, "/api/workspaces/ws-1/pipeline/start", http.MethodPost},
		{"graph_watcher_status_post", http.MethodPost, "/api/graph/watcher/status", http.MethodGet},
		{"git_forges_delete", http.MethodDelete, "/api/forges", http.MethodGet},
		{"git_clone_get", http.MethodGet, "/api/git/clone", http.MethodPost},
		{"git_status_post", http.MethodPost, "/api/workspaces/ws-1/git/status", http.MethodGet},
		{"git_worktrees_put", http.MethodPut, "/api/workspaces/ws-1/worktrees", http.MethodPost},
		{"devops_browser_presets_post", http.MethodPost, "/api/browser/presets", http.MethodGet},
		{"devops_envarch_catalog_delete", http.MethodDelete, "/api/envarch/catalog", http.MethodGet},
		{"devops_k8s_scale_get", http.MethodGet, "/api/k8s/scale", http.MethodPost},
		{"devops_ssh_hosts_patch", http.MethodPatch, "/api/ssh/hosts", http.MethodGet},
		{"devops_api_studio_execute_delete", http.MethodDelete, "/api/workspaces/ws-1/api-studio/execute", http.MethodPost},
	}

	for _, tc := range disallowedCases {
		t.Run("405_"+tc.name, func(t *testing.T) {
			req := newExtraReq(tc.method, tc.path, "127.0.0.1:54321", "127.0.0.1:3333")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("%s %s (loopback) status = %d, want 405", tc.method, tc.path, rec.Code)
			}
			if allow := rec.Header().Get("Allow"); !strings.Contains(allow, tc.wantAllow) {
				t.Errorf("%s %s Allow = %q, want %q", tc.method, tc.path, allow, tc.wantAllow)
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", got)
			}

			// Authenticated non-loopback caller should receive the same 405 behavior.
			remoteReq := newExtraReq(tc.method, tc.path, "203.0.113.10:54321", "192.168.1.50:3333")
			remoteReq.Header.Set("Authorization", "Bearer "+token)
			remoteRec := httptest.NewRecorder()
			handler.ServeHTTP(remoteRec, remoteReq)
			if remoteRec.Code != http.StatusMethodNotAllowed {
				t.Fatalf("%s %s (remote auth) status = %d, want 405", tc.method, tc.path, remoteRec.Code)
			}
		})
	}

	notFoundCases := []struct {
		name   string
		method string
		path   string
	}{
		{"unknown_root", http.MethodGet, "/api/does-not-exist"},
		{"unknown_workspace_subroute", http.MethodPost, "/api/workspaces/ws-1/nonexistent-endpoint"},
		{"unknown_ssh_subroute", http.MethodGet, "/api/ssh/nonexistent/deep/path"},
		{"unknown_forge_subroute", http.MethodGet, "/api/forges/nonexistent/unknown/subpath"},
		{"public_health_wrong_method_falls_to_api", http.MethodPost, "/api/health"},
	}

	for _, tc := range notFoundCases {
		t.Run("404_"+tc.name, func(t *testing.T) {
			req := newExtraReq(tc.method, tc.path, "127.0.0.1:54321", "127.0.0.1:3333")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusNotFound {
				t.Fatalf("%s %s (loopback) status = %d, want 404 (body=%q)", tc.method, tc.path, rec.Code, rec.Body.String())
			}
			if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", got)
			}

			remoteReq := newExtraReq(tc.method, tc.path, "203.0.113.11:54321", "192.168.1.50:3333")
			remoteReq.Header.Set("Authorization", "Bearer "+token)
			remoteRec := httptest.NewRecorder()
			handler.ServeHTTP(remoteRec, remoteReq)
			if remoteRec.Code != http.StatusNotFound {
				t.Fatalf("%s %s (remote auth) status = %d, want 404", tc.method, tc.path, remoteRec.Code)
			}
		})
	}
}

func TestRoutesExtraAuthEnforcement(t *testing.T) {
	const token = "test-token-routes-extra-auth"
	env := newIntegrationEnv(t, token)
	handler := env.srv.Handler()

	protectedCases := []struct {
		name   string
		method string
		path   string
		ip     string
	}{
		{"core_workspaces", http.MethodGet, "/api/workspaces", "203.0.113.20:40000"},
		{"core_rules_presets", http.MethodGet, "/api/rules/presets", "203.0.113.21:40000"},
		{"core_stream_ticket", http.MethodPost, "/api/auth/stream-ticket", "203.0.113.22:40000"},
		{"core_events_stream", http.MethodGet, "/api/events/stream", "203.0.113.23:40000"},
		{"core_events_ws", http.MethodGet, "/api/events/ws", "203.0.113.24:40000"},
		{"pipeline_pr_review_settings", http.MethodGet, "/api/settings/pr-review", "203.0.113.25:40000"},
		{"graph_watcher_status", http.MethodGet, "/api/graph/watcher/status", "203.0.113.26:40000"},
		{"git_forges", http.MethodGet, "/api/forges", "203.0.113.27:40000"},
		{"git_status", http.MethodGet, "/api/workspaces/ws-1/git/status", "203.0.113.28:40000"},
		{"devops_envarch_catalog", http.MethodGet, "/api/envarch/catalog", "203.0.113.29:40000"},
		{"devops_ssh_hosts", http.MethodGet, "/api/ssh/hosts", "203.0.113.30:40000"},
		{"devops_ssh_ws", http.MethodGet, "/api/ssh/host-1/ws", "203.0.113.31:40000"},
		{"unknown_api_fail_closed", http.MethodGet, "/api/does-not-exist", "203.0.113.32:40000"},
		{"public_health_post_fail_closed", http.MethodPost, "/api/health", "203.0.113.33:40000"},
	}

	for _, tc := range protectedCases {
		t.Run("unauthenticated_remote_"+tc.name, func(t *testing.T) {
			req := newExtraReq(tc.method, tc.path, tc.ip, "192.168.1.50:3333")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assertJSONErrorResponse(t, rec, http.StatusUnauthorized)
		})
	}

	t.Run("wrong_bearer_token_rejected", func(t *testing.T) {
		req := newExtraReq(http.MethodGet, "/api/workspaces", "203.0.113.40:40000", "192.168.1.50:3333")
		req.Header.Set("Authorization", "Bearer wrong-token")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		assertJSONErrorResponse(t, rec, http.StatusUnauthorized)
	})

	t.Run("stream_ticket_rejected_on_non_stream_route", func(t *testing.T) {
		ticket, err := env.srv.deps.Auth.IssueStreamTicket()
		if err != nil {
			t.Fatalf("IssueStreamTicket: %v", err)
		}
		req := newExtraReq(http.MethodGet, "/api/workspaces?ticket="+ticket, "203.0.113.41:40000", "192.168.1.50:3333")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		assertJSONErrorResponse(t, rec, http.StatusUnauthorized)
	})

	t.Run("loopback_with_forwarding_headers_requires_token", func(t *testing.T) {
		proxyHeaders := []struct {
			key string
			val string
		}{
			{"X-Forwarded-For", "198.51.100.7"},
			{"X-Real-IP", "198.51.100.8"},
			{"X-Forwarded-Host", "ops.example.com"},
			{"X-Forwarded-Proto", "https"},
			{"Forwarded", "for=198.51.100.9"},
		}
		for _, hdr := range proxyHeaders {
			req := newExtraReq(http.MethodGet, "/api/rules/presets", "127.0.0.1:40000", "127.0.0.1:3333")
			req.Header.Set(hdr.key, hdr.val)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assertJSONErrorResponse(t, rec, http.StatusUnauthorized)
		}
	})

	t.Run("valid_token_transports_accepted", func(t *testing.T) {
		cases := []struct {
			name   string
			target string
			hdrKey string
			hdrVal string
		}{
			{"bearer", "/api/rules/presets", "Authorization", "Bearer " + token},
			{"x_zenit_token", "/api/settings/pr-review", "X-Zenit-Token", token},
			{"query_token", "/api/ssh/hosts?token=" + token, "", ""},
		}
		for _, tc := range cases {
			req := newExtraReq(http.MethodGet, tc.target, "203.0.113.50:40000", "192.168.1.50:3333")
			if tc.hdrKey != "" {
				req.Header.Set(tc.hdrKey, tc.hdrVal)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s status = %d, want 200 (body=%q)", tc.name, rec.Code, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
				t.Errorf("%s Content-Type = %q, want application/json; charset=utf-8", tc.name, ct)
			}
			_ = decodeJSONObject(t, rec.Body.Bytes())
		}
	})

	t.Run("public_routes_accessible_without_token", func(t *testing.T) {
		for _, path := range []string{"/api/health", "/api/auth/status"} {
			req := newExtraReq(http.MethodGet, path, "203.0.113.51:40000", "192.168.1.50:3333")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s status = %d, want 200 (body=%q)", path, rec.Code, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
				t.Errorf("GET %s Content-Type = %q, want application/json; charset=utf-8", path, ct)
			}
			_ = decodeJSONObject(t, rec.Body.Bytes())
		}
	})
}

func TestRoutesExtraCORSAndCSRF(t *testing.T) {
	const token = "test-token-routes-extra-cors"
	env := newIntegrationEnv(t, token)
	handler := env.srv.Handler()

	allowedOrigins := []string{
		"http://127.0.0.1:3333",
		"http://localhost:3333",
		"http://192.168.1.50:3333",
	}
	protectedPaths := []string{
		"/api/workspaces",
		"/api/settings/pr-review",
		"/api/forges",
		"/api/ssh/hosts",
	}

	for _, origin := range allowedOrigins {
		for _, path := range protectedPaths {
			t.Run("preflight_allowed_"+origin+"_"+path, func(t *testing.T) {
				// Preflight OPTIONS bypasses token auth even from non-loopback.
				req := newExtraReq(http.MethodOptions, path, "203.0.113.60:40000", "192.168.1.50:3333")
				req.Header.Set("Origin", origin)
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)

				if rec.Code != http.StatusNoContent {
					t.Fatalf("OPTIONS %s origin=%s status = %d, want 204", path, origin, rec.Code)
				}
				if got := rec.Header().Get("Access-Control-Allow-Origin"); got != origin {
					t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, origin)
				}
				if got := rec.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(got, "Authorization") || !strings.Contains(got, "X-Zenit-Token") {
					t.Errorf("Access-Control-Allow-Headers = %q, missing auth headers", got)
				}
				if got := rec.Header().Get("Access-Control-Allow-Methods"); !strings.Contains(got, "OPTIONS") || !strings.Contains(got, "DELETE") {
					t.Errorf("Access-Control-Allow-Methods = %q, missing expected methods", got)
				}
				if vary := varyTokenCounts(rec.Header()); vary["origin"] < 1 {
					t.Errorf("Vary = %v, want Origin", rec.Header().Values("Vary"))
				}
			})
		}
	}

	t.Run("allowed_origin_get_echoes_cors_headers", func(t *testing.T) {
		const origin = "http://192.168.1.50:3333"
		req := newExtraReq(http.MethodGet, "/api/rules/presets", "203.0.113.61:40000", "192.168.1.50:3333")
		req.Header.Set("Origin", origin)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != origin {
			t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, origin)
		}
		if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
			t.Errorf("Content-Type = %q, want application/json; charset=utf-8", ct)
		}
	})

	disallowedOrigins := []string{
		"https://evil.example",
		"http://127.0.0.1:9999",
		"http://127.0.0.1:3333.evil.example",
		"http://localhost:4200",
	}

	for _, origin := range disallowedOrigins {
		t.Run("preflight_disallowed_"+origin, func(t *testing.T) {
			req := newExtraReq(http.MethodOptions, "/api/workspaces", "127.0.0.1:40000", "127.0.0.1:3333")
			req.Header.Set("Origin", origin)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			assertJSONErrorResponse(t, rec, http.StatusForbidden)
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
				t.Errorf("Access-Control-Allow-Origin = %q, want empty", got)
			}
		})

		t.Run("get_disallowed_origin_omits_cors_header_"+origin, func(t *testing.T) {
			req := newExtraReq(http.MethodGet, "/api/rules/presets", "127.0.0.1:40000", "127.0.0.1:3333")
			req.Header.Set("Origin", origin)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("GET status = %d, want 200", rec.Code)
			}
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
				t.Errorf("Access-Control-Allow-Origin = %q, want empty", got)
			}
		})
	}

	mutatingTargets := []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/workspaces"},
		{http.MethodPut, "/api/settings/pr-review"},
		{http.MethodPatch, "/api/workspaces/ws-1/meta"},
		{http.MethodDelete, "/api/ssh/hosts/h-1"},
	}

	for _, tc := range mutatingTargets {
		t.Run("csrf_disallowed_origin_blocks_"+tc.method, func(t *testing.T) {
			req := newExtraReq(tc.method, tc.path, "127.0.0.1:40000", "127.0.0.1:3333")
			req.Header.Set("Origin", "https://evil.example")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assertJSONErrorResponse(t, rec, http.StatusForbidden)
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
				t.Errorf("Access-Control-Allow-Origin = %q, want empty", got)
			}
		})

		t.Run("csrf_cross_site_fetch_blocks_"+tc.method, func(t *testing.T) {
			req := newExtraReq(tc.method, tc.path, "127.0.0.1:40000", "127.0.0.1:3333")
			req.Header.Set("Sec-Fetch-Site", "cross-site")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			assertJSONErrorResponse(t, rec, http.StatusForbidden)
		})
	}
}

func TestRoutesExtraJSONContentTypes(t *testing.T) {
	const token = "test-token-routes-extra-json"
	env := newIntegrationEnv(t, token)
	handler := env.srv.Handler()

	cases := []struct {
		name       string
		path       string
		wantStatus int
		wantKey    string
	}{
		{"core_workspaces", "/api/workspaces", http.StatusOK, "workspaces"},
		{"core_subagent_catalog", "/api/subagents/catalog", http.StatusOK, "templates"},
		{"core_rules_presets", "/api/rules/presets", http.StatusOK, "presets"},
		{"core_workflow_templates", "/api/workflows/templates", http.StatusOK, "templates"},
		{"core_mcp_info", "/api/mcp/info", http.StatusOK, ""},
		{"core_missing_workspace_policies_404_json", "/api/workspaces/missing-ws/policies", http.StatusNotFound, "error"},
		{"pipeline_global_pr_review", "/api/settings/pr-review", http.StatusOK, "global"},
		{"graph_watcher_status", "/api/graph/watcher/status", http.StatusOK, ""},
		{"pipeline_missing_workspace_pr_review_404_json", "/api/workspaces/missing-ws/pr-review/config", http.StatusNotFound, "error"},
		{"git_forges_unavailable_json", "/api/forges", http.StatusServiceUnavailable, "error"},
		{"git_missing_workspace_status_404_json", "/api/workspaces/missing-ws/git/status", http.StatusNotFound, "error"},
		{"devops_browser_presets", "/api/browser/presets", http.StatusOK, "scenarios"},
		{"devops_envarch_catalog", "/api/envarch/catalog", http.StatusOK, ""},
		{"devops_ssh_hosts", "/api/ssh/hosts", http.StatusOK, "hosts"},
		{"devops_ssh_keys", "/api/ssh/keys", http.StatusOK, "keys"},
		{"devops_ssh_groups", "/api/ssh/groups", http.StatusOK, "groups"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := newExtraReq(http.MethodGet, tc.path, "203.0.113.70:40000", "192.168.1.50:3333")
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("GET %s status = %d, want %d (body=%q)", tc.path, rec.Code, tc.wantStatus, rec.Body.String())
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
				t.Errorf("GET %s Content-Type = %q, want %q", tc.path, ct, "application/json; charset=utf-8")
			}
			if got := rec.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("GET %s Cache-Control = %q, want no-store", tc.path, got)
			}
			if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
				t.Errorf("GET %s X-Content-Type-Options = %q, want nosniff", tc.path, got)
			}
			payload := decodeJSONObject(t, rec.Body.Bytes())
			if tc.wantKey != "" {
				if _, ok := payload[tc.wantKey]; !ok {
					t.Errorf("GET %s JSON missing key %q: %v", tc.path, tc.wantKey, payload)
				}
			}
		})
	}
}
