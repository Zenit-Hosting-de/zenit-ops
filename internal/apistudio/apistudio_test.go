package apistudio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func writeTestFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestDiscoverRoutesMultiFramework(t *testing.T) {
	tmp := t.TempDir()

	// Go net/http + Gin
	writeTestFile(t, tmp, "backend/nethttp.go", `package main
import "net/http"
func register(mux *http.ServeMux) {
	// mux.HandleFunc("GET /api/commented-out", ignored)
	mux.HandleFunc("GET /api/v1/health", handleHealth)
	mux.HandleFunc("POST /api/v1/items", handleCreateItem)
	mux.Handle("/api/v1/static/", staticHandler)
}
`)
	writeTestFile(t, tmp, "backend/gin_routes.go", `package main
import "github.com/gin-gonic/gin"
func setup(r *gin.Engine) {
	r.GET("/gin/users", listUsers)
	r.POST("/gin/users", createUser)
	r.DELETE("/gin/users/:id", deleteUser)
}
`)
	// Should be skipped: *_test.go
	writeTestFile(t, tmp, "backend/routes_test.go", `package main
func testOnly(mux *http.ServeMux) {
	mux.HandleFunc("GET /should-not-appear", noop)
}
`)

	// Express + NestJS
	writeTestFile(t, tmp, "node/server.js", `const express = require('express');
const app = express();
app.get('/express/ping', pingHandler);
router.post("/express/orders", createOrder);
router.patch('/express/orders/:id', updateOrder);
`)
	writeTestFile(t, tmp, "node/users.controller.ts", `import { Controller, Get, Post } from '@nestjs/common';
@Controller('nest/users')
export class UsersController {
  @Get()
  findAll() {}

  @Post(':id/activate')
  async activateUser() {}
}
`)
	// Should be skipped: *.spec.ts and node_modules
	writeTestFile(t, tmp, "node/server.spec.ts", `app.get('/spec-ignored', noop);`)
	writeTestFile(t, tmp, "node_modules/pkg/index.js", `app.get('/node-modules-ignored', noop);`)
	writeTestFile(t, tmp, ".claude/notes.js", `app.get('/claude-ignored', noop);`)
	writeTestFile(t, tmp, "CLAUDE.md", `app.get('/claude-md-ignored', noop);`)

	// Oversized file (> 512 KiB) must be skipped
	bigContent := "package main\n// " + strings.Repeat("a", 520*1024) + "\nfunc x() { mux.HandleFunc(\"GET /too-big\", h) }\n"
	writeTestFile(t, tmp, "backend/huge.go", bigContent)

	// Python FastAPI + Flask
	writeTestFile(t, tmp, "py/main.py", `from fastapi import FastAPI, APIRouter
app = FastAPI()
router = APIRouter()

@app.get("/fastapi/status")
async def get_status():
    return {"ok": True}

@router.post("/fastapi/predict")
def run_predict():
    return {}
`)
	writeTestFile(t, tmp, "py/flask_app.py", `from flask import Flask
app = Flask(__name__)

@app.route("/flask/widgets", methods=["GET", "POST"])
def widgets():
    return "ok"
`)

	// OpenAPI YAML + Swagger JSON
	writeTestFile(t, tmp, "docs/openapi.yaml", `openapi: "3.0.0"
paths:
  /openapi/pets:
    get:
      operationId: listPets
      summary: List all pets
    post:
      operationId: createPet
`)
	writeTestFile(t, tmp, "docs/swagger.json", `{
  "swagger": "2.0",
  "paths": {
    "/swagger/version": {
      "get": {
        "operationId": "getVersion",
        "summary": "Return service version"
      }
    }
  }
}
`)

	ws := config.Workspace{
		ID:   "ws-multi",
		Name: "multi-framework",
		Path: tmp,
	}

	routes := DiscoverRoutes(ws)
	if routes == nil {
		t.Fatal("DiscoverRoutes returned nil slice")
	}

	// Deterministic IDs across repeated invocations
	routes2 := DiscoverRoutes(ws)
	if len(routes) != len(routes2) {
		t.Fatalf("non-deterministic count: %d vs %d", len(routes), len(routes2))
	}
	for i := range routes {
		if routes[i].ID == "" || routes[i].ID != routes2[i].ID {
			t.Fatalf("route %d ID mismatch: %q vs %q", i, routes[i].ID, routes2[i].ID)
		}
		// Verify sorted by Path then Method
		if i > 0 {
			prev, cur := routes[i-1], routes[i]
			if prev.Path > cur.Path || (prev.Path == cur.Path && prev.Method > cur.Method) {
				t.Fatalf("routes not sorted at %d: (%s %s) before (%s %s)", i, prev.Method, prev.Path, cur.Method, cur.Path)
			}
		}
	}

	type expectation struct {
		method    string
		path      string
		framework string
		file      string
		handler   string
	}
	want := []expectation{
		{"GET", "/api/v1/health", "go-net-http", "backend/nethttp.go", "handleHealth"},
		{"POST", "/api/v1/items", "go-net-http", "backend/nethttp.go", "handleCreateItem"},
		{"ANY", "/api/v1/static/", "go-net-http", "backend/nethttp.go", "staticHandler"},
		{"GET", "/gin/users", "gin", "backend/gin_routes.go", "listUsers"},
		{"POST", "/gin/users", "gin", "backend/gin_routes.go", "createUser"},
		{"DELETE", "/gin/users/:id", "gin", "backend/gin_routes.go", "deleteUser"},
		{"GET", "/express/ping", "express", "node/server.js", "pingHandler"},
		{"POST", "/express/orders", "express", "node/server.js", "createOrder"},
		{"PATCH", "/express/orders/:id", "express", "node/server.js", "updateOrder"},
		{"GET", "/nest/users", "nestjs", "node/users.controller.ts", "findAll"},
		{"POST", "/nest/users/:id/activate", "nestjs", "node/users.controller.ts", "activateUser"},
		{"GET", "/fastapi/status", "fastapi", "py/main.py", "get_status"},
		{"POST", "/fastapi/predict", "fastapi", "py/main.py", "run_predict"},
		{"GET", "/flask/widgets", "flask", "py/flask_app.py", "widgets"},
		{"POST", "/flask/widgets", "flask", "py/flask_app.py", "widgets"},
		{"GET", "/openapi/pets", "openapi", "docs/openapi.yaml", "listPets"},
		{"POST", "/openapi/pets", "openapi", "docs/openapi.yaml", "createPet"},
		{"GET", "/swagger/version", "openapi", "docs/swagger.json", "getVersion"},
	}

	for _, w := range want {
		found := false
		for _, r := range routes {
			if r.Method == w.method && r.Path == w.path && r.Framework == w.framework && r.File == w.file {
				found = true
				if r.Line <= 0 {
					t.Errorf("route %s %s has invalid line %d", r.Method, r.Path, r.Line)
				}
				if w.handler != "" && r.Handler != w.handler {
					t.Errorf("route %s %s handler = %q, want %q", r.Method, r.Path, r.Handler, w.handler)
				}
				break
			}
		}
		if !found {
			t.Errorf("expected route not found: %+v (discovered %d routes)", w, len(routes))
		}
	}

	// Ensure skipped paths never appear
	forbidden := []string{"/api/commented-out", "/should-not-appear", "/spec-ignored", "/node-modules-ignored", "/claude-ignored", "/claude-md-ignored", "/too-big"}
	for _, r := range routes {
		for _, bad := range forbidden {
			if r.Path == bad {
				t.Errorf("forbidden route %q was discovered from %s:%d", bad, r.File, r.Line)
			}
		}
	}
}

func TestDiscoverRoutesLiveZenitOps(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("failed to locate test file path")
	}
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", ".."))

	ws := config.Workspace{
		ID:   "ws-zenit-ops",
		Name: "zenit-ops",
		Path: repoRoot,
	}

	if got := InferBaseURL(ws); got != "http://127.0.0.1:3333" {
		t.Fatalf("InferBaseURL(zenit-ops) = %q, want http://127.0.0.1:3333", got)
	}

	routes := DiscoverRoutes(ws)
	if len(routes) < 20 {
		t.Fatalf("expected many discovered routes in zenit-ops, got %d", len(routes))
	}

	mustFind := map[string]bool{
		"GET /api/health":                           false,
		"GET /api/workspaces":                       false,
		"POST /api/workspaces":                      false,
		"GET /api/workspaces/{id}/api-studio/state": false,
	}
	for _, r := range routes {
		key := r.Method + " " + r.Path
		if _, tracked := mustFind[key]; tracked {
			mustFind[key] = true
			if r.Framework != "go-net-http" {
				t.Errorf("%s framework = %q, want go-net-http", key, r.Framework)
			}
			if r.File != "internal/server/server.go" || r.Line <= 0 {
				t.Errorf("%s unexpected source %s:%d", key, r.File, r.Line)
			}
		}
	}
	for k, found := range mustFind {
		if !found {
			t.Errorf("live zenit-ops discovery did not find %q", k)
		}
	}
}

func TestInferBaseURLMarkers(t *testing.T) {
	goDir := t.TempDir()
	writeTestFile(t, goDir, "go.mod", "module example.com/myservice\n")
	if got := InferBaseURL(config.Workspace{Name: "myservice", Path: goDir}); got != "http://127.0.0.1:8080" {
		t.Errorf("Go InferBaseURL = %q, want :8080", got)
	}

	nodeDir := t.TempDir()
	writeTestFile(t, nodeDir, "package.json", `{"name":"web"}`)
	if got := InferBaseURL(config.Workspace{Name: "web", Path: nodeDir}); got != "http://127.0.0.1:3000" {
		t.Errorf("Node InferBaseURL = %q, want :3000", got)
	}

	pyDir := t.TempDir()
	writeTestFile(t, pyDir, "pyproject.toml", "[project]\nname='api'\n")
	if got := InferBaseURL(config.Workspace{Name: "api", Path: pyDir}); got != "http://127.0.0.1:8000" {
		t.Errorf("Python InferBaseURL = %q, want :8000", got)
	}

	emptyRoutes := DiscoverRoutes(config.Workspace{Path: t.TempDir()})
	if emptyRoutes == nil || len(emptyRoutes) != 0 {
		t.Errorf("expected non-nil empty slice, got %#v", emptyRoutes)
	}
}

func TestExecuteAssertionsAndJSONPrettyPrint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/slow" {
			time.Sleep(15 * time.Millisecond)
		}
		if r.Header.Get("X-Client") != "zenit-test" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Custom-Trace", "trace-99")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"status":"ok","data":{"count":42,"active":true},"items":[{"name":"alpha"}]}`))
	}))
	defer srv.Close()

	resp := Execute(context.Background(), ExecuteRequest{
		Method:  "POST",
		URL:     srv.URL + "/api/items",
		Headers: map[string]string{"X-Client": "zenit-test"},
		Body:    `{"title":"demo"}`,
		Assertions: []AssertionSpec{
			{Type: "status_eq", Expected: "201"},
			{Type: "status_2xx"},
			{Type: "body_contains", Expected: "alpha"},
			{Type: "json_field_eq", Target: "status", Expected: "ok"},
			{Type: "json_field_eq", Target: "data.count", Expected: "42"},
			{Type: "json_field_eq", Target: "items.0.name", Expected: "alpha"},
			{Type: "latency_lt_ms", Expected: "5000"},
			{Type: "header_exists", Target: "x-custom-trace"},
		},
	}, true)

	if resp.Error != "" {
		t.Fatalf("unexpected error: %s", resp.Error)
	}
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("statusCode = %d, want 201", resp.StatusCode)
	}
	if !resp.IsJSON {
		t.Fatal("expected IsJSON = true")
	}
	if !strings.Contains(resp.Body, "\n  \"status\": \"ok\"") {
		t.Fatalf("expected pretty-printed JSON body, got:\n%s", resp.Body)
	}
	if !resp.AllPassed {
		t.Fatalf("expected AllPassed = true, assertions: %+v", resp.Assertions)
	}
	if len(resp.Assertions) != 8 {
		t.Fatalf("expected 8 assertions, got %d", len(resp.Assertions))
	}
	for i, a := range resp.Assertions {
		if !a.Passed {
			t.Errorf("assertion %d (%s) failed: %s", i, a.Spec.Type, a.Message)
		}
	}

	// Verify failing assertions set AllPassed = false
	failResp := Execute(context.Background(), ExecuteRequest{
		Method:  "POST",
		URL:     srv.URL + "/api/slow",
		Headers: map[string]string{"X-Client": "zenit-test"},
		Assertions: []AssertionSpec{
			{Type: "status_eq", Expected: "200"},
			{Type: "body_contains", Expected: "missing-token"},
			{Type: "json_field_eq", Target: "data.count", Expected: "99"},
			{Type: "latency_lt_ms", Expected: "5"},
			{Type: "header_exists", Target: "X-Nonexistent"},
		},
	}, true)
	if failResp.Error != "" {
		t.Fatalf("unexpected transport error: %s", failResp.Error)
	}
	if failResp.AllPassed {
		t.Fatal("expected AllPassed = false when assertions fail")
	}
	for i, a := range failResp.Assertions {
		if a.Passed {
			t.Errorf("expected assertion %d (%s) to fail, but it passed (actual=%q msg=%q)", i, a.Spec.Type, a.Actual, a.Message)
		}
	}
}

func TestExecuteLocalOnlySSRFAndValidation(t *testing.T) {
	blockedURLs := []string{
		"http://example.com/api",
		"https://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1:8080/internal",
		"http://0.0.0.0:3333/api/health",
	}
	for _, u := range blockedURLs {
		resp := Execute(context.Background(), ExecuteRequest{
			Method: "GET",
			URL:    u,
		}, true)
		if resp.Error == "" {
			t.Errorf("expected localOnly=true to block %q, but Error was empty", u)
		}
		if resp.AllPassed {
			t.Errorf("expected AllPassed=false for blocked URL %q", u)
		}
		if resp.Headers == nil || resp.Assertions == nil {
			t.Errorf("expected non-nil Headers and Assertions on error response for %q", u)
		}
	}

	// Redirect from loopback to external host must also be blocked when localOnly=true
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://example.com/secret", http.StatusFound)
	}))
	defer redirSrv.Close()

	redirResp := Execute(context.Background(), ExecuteRequest{
		Method: "GET",
		URL:    redirSrv.URL,
	}, true)
	if redirResp.Error == "" || !strings.Contains(redirResp.Error, "localOnly") {
		t.Fatalf("expected redirect SSRF block error, got: %q", redirResp.Error)
	}

	// Invalid method and scheme
	badMethod := Execute(context.Background(), ExecuteRequest{Method: "TRACE", URL: "http://127.0.0.1:8080"}, true)
	if badMethod.Error == "" {
		t.Error("expected error for invalid HTTP method TRACE")
	}
	badScheme := Execute(context.Background(), ExecuteRequest{Method: "GET", URL: "file:///etc/passwd"}, false)
	if badScheme.Error == "" {
		t.Error("expected error for file:// scheme")
	}
}

func TestExecuteCloudMetadataAndSelfSSRFBlocked(t *testing.T) {
	metadataURLs := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://169.254.0.1/link-local",
		"http://[fe80::1]/ipv6-link-local",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://[::ffff:169.254.169.254]/mapped-imds",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://metadata.internal/computeMetadata/v1/",
		"http://100.100.100.200/latest/meta-data/",
	}
	for _, localOnly := range []bool{false, true} {
		for _, u := range metadataURLs {
			resp := Execute(context.Background(), ExecuteRequest{Method: "GET", URL: u}, localOnly)
			if resp.Error == "" {
				t.Errorf("localOnly=%v MUST block cloud metadata URL %q", localOnly, u)
			}
		}
	}

	// When no self listen addr is registered, only default port 3333 is blocked (not 4310).
	RegisterSelfListenAddr("")
	if !isSelfPort("3333") {
		t.Errorf("expected default fallback port 3333 to be blocked when no self listen addr is registered")
	}
	if isSelfPort("4310") {
		t.Errorf("expected unregistered port 4310 NOT to be unconditionally blocked")
	}
	resp3333 := Execute(context.Background(), ExecuteRequest{Method: "GET", URL: "http://127.0.0.1:3333/api/workspaces"}, true)
	if !strings.Contains(resp3333.Error, "self-SSRF") {
		t.Errorf("expected self-SSRF block for default port 3333, got %q", resp3333.Error)
	}

	// Registered self listen address blocks a live httptest server on its ephemeral port
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("secret-admin"))
	}))
	defer srv.Close()

	// Before registering: allowed
	okResp := Execute(context.Background(), ExecuteRequest{Method: "GET", URL: srv.URL}, true)
	if okResp.Error != "" || okResp.StatusCode != http.StatusOK {
		t.Fatalf("expected unregistered ephemeral loopback server to succeed, got err=%q status=%d", okResp.Error, okResp.StatusCode)
	}

	// After registering: blocked (including on redirect!), and default fallback 3333 is no longer forced
	RegisterSelfListenAddr(srv.Listener.Addr().String())
	t.Cleanup(func() { RegisterSelfListenAddr("") })

	if isSelfPort("3333") {
		t.Errorf("expected explicit RegisterSelfListenAddr to replace fallback port 3333")
	}
	blockedResp := Execute(context.Background(), ExecuteRequest{Method: "GET", URL: srv.URL}, true)
	if !strings.Contains(blockedResp.Error, "self-SSRF") {
		t.Fatalf("expected registered self listen addr %q to be blocked by self-SSRF, got %q", srv.URL, blockedResp.Error)
	}

	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/admin", http.StatusFound)
	}))
	defer redirSrv.Close()

	redirBlocked := Execute(context.Background(), ExecuteRequest{Method: "GET", URL: redirSrv.URL}, true)
	if !strings.Contains(redirBlocked.Error, "self-SSRF") {
		t.Fatalf("expected redirect to registered self listen addr %q to be blocked by self-SSRF, got %q", srv.URL, redirBlocked.Error)
	}
}

func TestExecuteTruncation(t *testing.T) {
	payload := strings.Repeat("Z", 300*1024) // > 256 KiB
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	resp := Execute(context.Background(), ExecuteRequest{
		Method: "GET",
		URL:    srv.URL,
	}, true)
	if resp.Error != "" {
		t.Fatalf("unexpected error: %s", resp.Error)
	}
	if !resp.BodyTruncated {
		t.Fatal("expected BodyTruncated = true for 300 KiB response")
	}
	if resp.SizeBytes != maxResponseBodyBytes || len(resp.Body) != maxResponseBodyBytes {
		t.Fatalf("expected body capped at %d bytes, got sizeBytes=%d len=%d", maxResponseBodyBytes, resp.SizeBytes, len(resp.Body))
	}
	if !resp.AllPassed {
		t.Fatal("expected AllPassed = true with no failing assertions")
	}
}

func TestStorePersistenceRedactionAndHistory(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	writeTestFile(t, wsDir, "main.go", `package main
import "net/http"
func main() {
	http.HandleFunc("GET /ping", func(w http.ResponseWriter, r *http.Request) {})
}
`)

	ws := config.Workspace{
		ID:   "ws-store-test",
		Name: "demo-go",
		Path: wsDir,
	}

	store := NewStore(dataDir)

	// Empty state returns non-nil slices
	initial := store.State(ws, "")
	if initial.Routes == nil || initial.Saved == nil || initial.History == nil {
		t.Fatalf("expected non-nil slices in StudioState, got %+v", initial)
	}
	if len(initial.Routes) != 1 || initial.Routes[0].Path != "/ping" {
		t.Fatalf("expected 1 discovered route /ping, got %+v", initial.Routes)
	}

	// Save request with sensitive + non-sensitive headers
	saved, err := store.SaveRequest(ws.ID, SavedRequest{
		Name:   "Auth Health",
		Group:  "Core",
		Method: "post",
		URL:    "http://127.0.0.1:8080/ping",
		Headers: map[string]string{
			"Authorization":    "Bearer super-secret-jwt",
			"Cookie":           "session=abc123",
			"Set-Cookie":       "sid=xyz",
			"X-API-Key":        "live_key_999",
			"X-Zenit-Token":    "ztok_secret",
			"X-Custom-Token":   "custom_tok",
			"X-Webhook-Secret": "whsec_12345",
			"Content-Type":     "application/json",
			"X-Correlation-Id": "corr-42",
		},
		Body: `{"hello":"world"}`,
		Assertions: []AssertionSpec{
			{Type: "status_2xx"},
		},
	})
	if err != nil {
		t.Fatalf("SaveRequest failed: %v", err)
	}
	if saved.ID == "" || saved.Method != "POST" {
		t.Fatalf("unexpected saved request metadata: %+v", saved)
	}

	// Verify redaction on returned struct
	for _, sensitiveKey := range []string{"Authorization", "Cookie", "Set-Cookie", "X-API-Key", "X-Zenit-Token", "X-Custom-Token", "X-Webhook-Secret"} {
		if got := saved.Headers[sensitiveKey]; got != "[REDACTED]" {
			t.Errorf("header %q = %q, want [REDACTED]", sensitiveKey, got)
		}
	}
	if saved.Headers["Content-Type"] != "application/json" || saved.Headers["X-Correlation-Id"] != "corr-42" {
		t.Errorf("non-sensitive headers were altered: %+v", saved.Headers)
	}

	// Verify raw persisted file does NOT contain any leaked secrets and has 0600 permissions
	persistedPath := filepath.Join(dataDir, "apistudio", ws.ID+".json")
	info, err := os.Stat(persistedPath)
	if err != nil {
		t.Fatalf("stat persisted file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("persisted file perm = %o, want 0600", perm)
	}
	rawBytes, err := os.ReadFile(persistedPath)
	if err != nil {
		t.Fatalf("read persisted file: %v", err)
	}
	rawStr := string(rawBytes)
	for _, leaked := range []string{"super-secret-jwt", "session=abc123", "live_key_999", "ztok_secret", "custom_tok", "whsec_12345"} {
		if strings.Contains(rawStr, leaked) {
			t.Errorf("secret %q leaked into persisted JSON file!", leaked)
		}
	}

	// Upsert existing request by ID
	saved.Name = "Auth Health Updated"
	updated, err := store.SaveRequest(ws.ID, saved)
	if err != nil {
		t.Fatalf("upsert SaveRequest failed: %v", err)
	}
	if updated.ID != saved.ID || updated.Name != "Auth Health Updated" {
		t.Fatalf("unexpected updated request: %+v", updated)
	}

	// Reload with a fresh Store instance to confirm disk persistence
	store2 := NewStore(dataDir)
	list := store2.ListSaved(ws.ID)
	if len(list) != 1 || list[0].Name != "Auth Health Updated" {
		t.Fatalf("reloaded ListSaved unexpected: %+v", list)
	}

	// Append 55 history entries and verify cap at 50 (most recent first)
	for i := 1; i <= 55; i++ {
		if err := store2.AppendHistory(ws.ID, ExecuteResponse{
			ID:         fmt.Sprintf("exec-%02d", i),
			Timestamp:  time.Now().UTC(),
			Method:     "GET",
			URL:        fmt.Sprintf("http://127.0.0.1:8080/item/%d", i),
			StatusCode: 200,
			LatencyMs:  int64(i),
			AllPassed:  true,
		}); err != nil {
			t.Fatalf("AppendHistory %d failed: %v", i, err)
		}
	}

	state := store2.State(ws, "http://127.0.0.1:9999")
	if state.BaseURLHint != "http://127.0.0.1:9999" {
		t.Errorf("BaseURLHint = %q, want http://127.0.0.1:9999", state.BaseURLHint)
	}
	if len(state.History) != 50 {
		t.Fatalf("expected history capped at 50, got %d", len(state.History))
	}
	if state.History[0].ID != "exec-55" || state.History[49].ID != "exec-06" {
		t.Errorf("history order/trim wrong: first=%s last=%s", state.History[0].ID, state.History[49].ID)
	}

	// Verify JSON marshaling of StudioState has no nulls for slices
	encoded, err := json.Marshal(state)
	if err != nil {
		t.Fatalf("marshal StudioState: %v", err)
	}
	if strings.Contains(string(encoded), `"routes":null`) ||
		strings.Contains(string(encoded), `"saved":null`) ||
		strings.Contains(string(encoded), `"history":null`) {
		t.Fatalf("StudioState JSON contains null slice: %s", string(encoded))
	}

	// Delete saved request
	if err := store2.DeleteSaved(ws.ID, saved.ID); err != nil {
		t.Fatalf("DeleteSaved failed: %v", err)
	}
	if got := store2.ListSaved(ws.ID); len(got) != 0 {
		t.Fatalf("expected 0 saved requests after delete, got %d", len(got))
	}
	if err := store2.DeleteSaved(ws.ID, "nonexistent"); err == nil {
		t.Fatal("expected error deleting nonexistent saved request")
	}
}

func TestDiscoverRoutes_RelativeLayerPathAndRouterPrefixes(t *testing.T) {
	wsDir := t.TempDir()

	// Relative layer path: services/billing (must be resolved against ws.Path!)
	writeTestFile(t, wsDir, "services/billing/routes.go", `package billing
import "github.com/gin-gonic/gin"
func Register(r *gin.Engine) {
	v1 := r.Group("/api/v1")
	v1.GET("/invoices", listInvoices)
	v1.POST("/invoices", createInvoice)
}
`)

	// Echo group
	writeTestFile(t, wsDir, "echo_routes.go", `package main
import "github.com/labstack/echo/v4"
func initEcho(e *echo.Echo) {
	admin := e.Group("/admin")
	admin.DELETE("/sessions/:id", revokeSession)
}
`)

	// Chi nested route block
	writeTestFile(t, wsDir, "chi_routes.go", `package main
import "github.com/go-chi/chi/v5"
func initChi(r chi.Router) {
	r.Route("/v2", func(r chi.Router) {
		r.Get("/health", chiHealth)
	})
	r.Get("/top", chiTop)
}
`)

	// Express app.use prefix mount
	writeTestFile(t, wsDir, "node/api.js", `const express = require('express');
const app = express();
const apiRouter = express.Router();
apiRouter.get('/items', listItems);
apiRouter.post('/items', createItem);
app.use('/api', apiRouter);
`)

	// FastAPI APIRouter(prefix=...)
	writeTestFile(t, wsDir, "py/ml.py", `from fastapi import APIRouter
router = APIRouter(prefix="/v3/ml")

@router.post("/predict")
async def predict():
    return {}
`)

	ws := config.Workspace{
		ID:   "ws-prefixes",
		Name: "Prefixes",
		Path: wsDir,
		Layers: []config.LayerConfig{
			{ID: "billing", Name: "Billing", Path: "services/billing", Role: "backend"},
		},
	}

	routes := DiscoverRoutes(ws)
	byMethodPath := make(map[string]DiscoveredRoute, len(routes))
	for _, r := range routes {
		byMethodPath[r.Method+" "+r.Path] = r
	}

	wantKeys := []string{
		"GET /api/v1/invoices",
		"POST /api/v1/invoices",
		"DELETE /admin/sessions/:id",
		"GET /v2/health",
		"GET /top",
		"GET /api/items",
		"POST /api/items",
		"POST /v3/ml/predict",
	}
	for _, key := range wantKeys {
		if _, ok := byMethodPath[key]; !ok {
			t.Errorf("missing expected prefixed route %q (got: %+v)", key, routes)
		}
	}
	// Verify relative layer path was tagged with Billing layer name
	if inv, ok := byMethodPath["GET /api/v1/invoices"]; ok && inv.LayerName != "Billing" {
		t.Errorf("expected relative layer route LayerName=Billing, got %q", inv.LayerName)
	}
}

func TestEnvironmentsAuthInterpolationAndTemplateRedaction(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	writeTestFile(t, wsDir, ".env", "WS_FALLBACK=from_dotenv\nSHARED_KEY=from_dotenv\n")

	ws := config.Workspace{
		ID:   "ws-env-auth",
		Name: "EnvAuth",
		Path: wsDir,
	}
	store := NewStore(dataDir)

	// 1. Live echo server verifying headers, query params, auth, and body
	var gotAuth, gotAPIKey, gotCustom, gotQuery, gotBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAPIKey = r.Header.Get("X-Tenant-Key")
		gotCustom = r.Header.Get("X-From-DotEnv")
		gotQuery = r.URL.Query().Get("filter")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	// 2. SaveEnvironment masks secret values in response/list while retaining raw secret on disk/runtime
	rawToken := "tok_super_secret_live_12345"
	savedEnv, err := store.SaveEnvironment(ws.ID, APIEnvironment{
		Name: "Local Dev",
		Variables: map[string]string{
			"BASE_URL":   srv.URL,
			"API_TOKEN":  rawToken,
			"SHARED_KEY": "from_env_override",
		},
	})
	if err != nil {
		t.Fatalf("SaveEnvironment failed: %v", err)
	}
	if savedEnv.ID == "" {
		t.Fatal("expected generated environment ID")
	}
	if savedEnv.Variables["BASE_URL"] != srv.URL {
		t.Errorf("non-secret BASE_URL altered: %q", savedEnv.Variables["BASE_URL"])
	}
	if savedEnv.Variables["API_TOKEN"] != "••••••" {
		t.Errorf("expected secret API_TOKEN masked on SaveEnvironment return, got %q", savedEnv.Variables["API_TOKEN"])
	}

	// ListEnvironments must also mask secrets
	envs := store.ListEnvironments(ws.ID)
	if len(envs) != 1 || envs[0].Variables["API_TOKEN"] == rawToken {
		t.Fatalf("ListEnvironments leaked raw secret or wrong count: %+v", envs)
	}

	// Updating environment sending masked placeholder back must preserve raw stored secret!
	maskedPlaceholder := envs[0].Variables["API_TOKEN"]
	if _, err := store.SaveEnvironment(ws.ID, APIEnvironment{
		ID:   savedEnv.ID,
		Name: "Local Dev Updated",
		Variables: map[string]string{
			"BASE_URL":   srv.URL,
			"API_TOKEN":  maskedPlaceholder,
			"SHARED_KEY": "from_env_override",
			"TENANT_KEY": "tenant_key_777",
		},
	}); err != nil {
		t.Fatalf("update SaveEnvironment failed: %v", err)
	}

	resolved := store.ResolveEnvironmentVariables(ws.ID, savedEnv.ID)
	if resolved["API_TOKEN"] != rawToken {
		t.Fatalf("expected raw secret preserved across masked update, got %q", resolved["API_TOKEN"])
	}

	// A tab opened before the mask format changed sends the old "abc••••yz" form back.
	if _, err := store.SaveEnvironment(ws.ID, APIEnvironment{
		ID:        savedEnv.ID,
		Name:      "Local Dev Updated",
		Variables: map[string]string{"BASE_URL": srv.URL, "API_TOKEN": legacyMaskSecretEnvValue(rawToken), "SHARED_KEY": "from_env_override", "TENANT_KEY": "tenant_key_777"},
	}); err != nil {
		t.Fatalf("legacy-mask SaveEnvironment failed: %v", err)
	}
	if got := store.ResolveEnvironmentVariables(ws.ID, savedEnv.ID)["API_TOKEN"]; got != rawToken {
		t.Fatalf("legacy mask stored as the secret: %q", got)
	}

	// 3. SaveRequest preserves {{var}} templates in Authorization & Auth while still redacting raw literals
	savedReq, err := store.SaveRequest(ws.ID, SavedRequest{
		Name:          "Protected Endpoint",
		Method:        "POST",
		URL:           "{{BASE_URL}}/v1/check",
		EnvironmentID: savedEnv.ID,
		Headers: map[string]string{
			"Authorization": "Bearer {{API_TOKEN}}",
			"X-Raw-Token":   "literal_secret_should_redact",
		},
		Auth: &APIAuthConfig{
			Type:  "bearer",
			Token: "{{API_TOKEN}}",
		},
	})
	if err != nil {
		t.Fatalf("SaveRequest failed: %v", err)
	}
	if savedReq.Headers["Authorization"] != "Bearer {{API_TOKEN}}" {
		t.Errorf("template Authorization header should stay intact, got %q", savedReq.Headers["Authorization"])
	}
	if savedReq.Headers["X-Raw-Token"] != "[REDACTED]" {
		t.Errorf("literal sensitive header should be redacted, got %q", savedReq.Headers["X-Raw-Token"])
	}
	if savedReq.Auth == nil || savedReq.Auth.Token != "{{API_TOKEN}}" {
		t.Errorf("template Auth.Token should stay intact, got %+v", savedReq.Auth)
	}

	// Raw literal auth password must be redacted on save
	rawAuthReq, err := store.SaveRequest(ws.ID, SavedRequest{
		Name:   "Raw Basic",
		Method: "GET",
		URL:    srv.URL,
		Auth: &APIAuthConfig{
			Type:     "basic",
			Username: "admin",
			Password: "plain-password-123",
		},
	})
	if err != nil {
		t.Fatalf("SaveRequest raw basic failed: %v", err)
	}
	if rawAuthReq.Auth.Password != "[REDACTED]" {
		t.Errorf("expected raw basic auth password redacted, got %q", rawAuthReq.Auth.Password)
	}

	// 4. Store.Execute interpolates API Studio env + workspace .env fallback across URL, query, headers, auth, body
	resp := store.Execute(context.Background(), ws, ExecuteRequest{
		Method:        "POST",
		URL:           "{{BASE_URL}}/items",
		EnvironmentID: savedEnv.ID,
		QueryParams:   map[string]string{"filter": "{{SHARED_KEY}}"},
		Headers:       map[string]string{"X-From-DotEnv": "{{WS_FALLBACK}}"},
		Auth:          &APIAuthConfig{Type: "bearer", Token: "{{API_TOKEN}}"},
		Body:          `{"token":"{{API_TOKEN}}","env":"{{SHARED_KEY}}"}`,
	}, true)
	if resp.Error != "" || resp.StatusCode != http.StatusOK {
		t.Fatalf("Store.Execute bearer failed: err=%q status=%d", resp.Error, resp.StatusCode)
	}
	if gotAuth != "Bearer "+rawToken {
		t.Errorf("Authorization header = %q, want Bearer %s", gotAuth, rawToken)
	}
	if gotCustom != "from_dotenv" {
		t.Errorf("X-From-DotEnv = %q, want from_dotenv", gotCustom)
	}
	if gotQuery != "from_env_override" {
		t.Errorf("query filter = %q, want from_env_override (API Studio env overrides .env)", gotQuery)
	}
	if !strings.Contains(gotBody, rawToken) || !strings.Contains(gotBody, "from_env_override") {
		t.Errorf("interpolated body mismatch: %q", gotBody)
	}

	// 5. API Key and Basic Auth execution
	respKey := store.Execute(context.Background(), ws, ExecuteRequest{
		Method:        "GET",
		URL:           "{{BASE_URL}}/key",
		EnvironmentID: savedEnv.ID,
		Auth:          &APIAuthConfig{Type: "api_key", HeaderName: "X-Tenant-Key", Value: "{{TENANT_KEY}}"},
	}, true)
	if respKey.Error != "" || gotAPIKey != "tenant_key_777" {
		t.Fatalf("api_key auth failed: err=%q gotKey=%q", respKey.Error, gotAPIKey)
	}

	respBasic := Execute(context.Background(), ExecuteRequest{
		Method: "GET",
		URL:    srv.URL + "/basic",
		Auth:   &APIAuthConfig{Type: "basic", Username: "alice", Password: "secret"},
	}, true)
	if respBasic.Error != "" || !strings.HasPrefix(gotAuth, "Basic ") {
		t.Fatalf("basic auth failed: err=%q gotAuth=%q", respBasic.Error, gotAuth)
	}

	// 6. DeleteEnvironment
	if err := store.DeleteEnvironment(ws.ID, savedEnv.ID); err != nil {
		t.Fatalf("DeleteEnvironment failed: %v", err)
	}
	if len(store.ListEnvironments(ws.ID)) != 0 {
		t.Errorf("expected 0 environments after delete")
	}
}

func TestRedirectsFollowFalseAndCrossHostAuthStripping(t *testing.T) {
	// Target server (B) recording Authorization and Cookie headers
	var targetAuth, targetCookie string
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetAuth = r.Header.Get("Authorization")
		targetCookie = r.Header.Get("Cookie")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("reached-target"))
	}))
	defer targetSrv.Close()

	// Redirect server (A) redirecting to targetSrv on a different host/port
	// Replace 127.0.0.1 with localhost so hostname differs while still loopback for localOnly=true!
	crossHostURL := strings.Replace(targetSrv.URL, "127.0.0.1", "localhost", 1) + "/final"
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, crossHostURL, http.StatusFound)
	}))
	defer redirSrv.Close()

	// 1. FollowRedirects = false -> returns 302 directly without following
	noFollow := false
	resp302 := Execute(context.Background(), ExecuteRequest{
		Method:          "GET",
		URL:             redirSrv.URL + "/start",
		FollowRedirects: &noFollow,
		Assertions: []AssertionSpec{
			{Type: "status_eq", Expected: "302"},
			{Type: "header_eq", Target: "Location", Expected: crossHostURL},
		},
	}, true)
	if resp302.Error != "" || resp302.StatusCode != http.StatusFound || !resp302.AllPassed {
		t.Fatalf("expected FollowRedirects=false to return 302 with Location header, got %+v", resp302)
	}

	// 2. FollowRedirects = true (default) across hosts -> strips Authorization and Cookie
	respFollow := Execute(context.Background(), ExecuteRequest{
		Method: "GET",
		URL:    redirSrv.URL + "/start",
		Headers: map[string]string{
			"Authorization": "Bearer secret-jwt",
			"Cookie":        "session=abc",
		},
	}, true)
	if respFollow.Error != "" || respFollow.StatusCode != http.StatusOK {
		t.Fatalf("expected cross-host loopback redirect to succeed, got %+v", respFollow)
	}
	if targetAuth != "" {
		t.Errorf("Authorization header leaked across hosts on redirect: %q", targetAuth)
	}
	if targetCookie != "" {
		t.Errorf("Cookie header leaked across hosts on redirect: %q", targetCookie)
	}
}

func TestExportCURLAndExtraAssertions(t *testing.T) {
	noFollow := false
	curlCmd := ExportCURL(ExecuteRequest{
		Method:          "POST",
		URL:             "http://127.0.0.1:8080/api/users",
		QueryParams:     map[string]string{"role": "admin"},
		Headers:         map[string]string{"Content-Type": "application/json"},
		Auth:            &APIAuthConfig{Type: "bearer", Token: "{{API_TOKEN}}"},
		Body:            `{"name":"O'Connor"}`,
		FollowRedirects: &noFollow,
	})
	for _, want := range []string{
		"curl",
		"-X POST",
		"http://127.0.0.1:8080/api/users?role=admin",
		"Authorization: Bearer {{API_TOKEN}}",
		"Content-Type: application/json",
		"--data-raw",
		`O'\''Connor`,
	} {
		if !strings.Contains(curlCmd, want) {
			t.Errorf("ExportCURL missing %q in:\n%s", want, curlCmd)
		}
	}
	if strings.Contains(curlCmd, " -L ") {
		t.Errorf("ExportCURL should not include -L when FollowRedirects=false:\n%s", curlCmd)
	}

	// Extra assertions: json_field_exists, regex_match, header_eq, body_not_contains
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Version", "v2.4.1")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"user":{"id":42,"email":"ada@zenit.de"}}`))
	}))
	defer srv.Close()

	passResp := Execute(context.Background(), ExecuteRequest{
		Method: "GET",
		URL:    srv.URL,
		Assertions: []AssertionSpec{
			{Type: "json_field_exists", Target: "user.email"},
			{Type: "regex_match", Expected: `"email"\s*:\s*"[^"]+@zenit\.de"`},
			{Type: "header_eq", Target: "x-version", Expected: "v2.4.1"},
			{Type: "body_not_contains", Expected: "password"},
		},
	}, true)
	if !passResp.AllPassed {
		t.Fatalf("expected all 4 extra assertions to pass, got %+v", passResp.Assertions)
	}

	failResp := Execute(context.Background(), ExecuteRequest{
		Method: "GET",
		URL:    srv.URL,
		Assertions: []AssertionSpec{
			{Type: "json_field_exists", Target: "user.missingField"},
			{Type: "regex_match", Expected: `NO_MATCH_999`},
			{Type: "header_eq", Target: "x-version", Expected: "v9.9.9"},
			{Type: "body_not_contains", Expected: "ada@zenit.de"},
		},
	}, true)
	if failResp.AllPassed {
		t.Fatalf("expected all 4 extra assertions to fail")
	}
	for i, a := range failResp.Assertions {
		if a.Passed {
			t.Errorf("expected assertion %d (%s) to fail, but passed: %+v", i, a.Spec.Type, a)
		}
	}
}
