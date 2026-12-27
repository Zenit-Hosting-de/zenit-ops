package apistudio

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestDiscoverRoutesEdgeCasesExtra(t *testing.T) {
	t.Run("empty and missing workspace roots", func(t *testing.T) {
		if got := DiscoverRoutes(config.Workspace{}); len(got) != 0 || got == nil {
			t.Fatalf("expected non-nil empty slice for empty workspace, got %#v", got)
		}
		missing := filepath.Join(t.TempDir(), "does-not-exist")
		if got := DiscoverRoutes(config.Workspace{Path: missing}); len(got) != 0 {
			t.Fatalf("expected 0 routes for missing path, got %d", len(got))
		}

		// File instead of directory as layer root, empty layer path, layer ID fallback, duplicate layer root.
		dir := t.TempDir()
		notDir := filepath.Join(dir, "file.go")
		writeTestFile(t, dir, "file.go", `package main`)
		writeTestFile(t, dir, "layer/routes.go", `package layer
import "net/http"
func init() { http.HandleFunc("GET /layered", h) }
`)
		ws := config.Workspace{
			Path: dir,
			Layers: []config.LayerConfig{
				{ID: "empty-path", Path: "   "},
				{ID: "not-a-dir", Path: notDir},
				{ID: "layer-id-fallback", Path: "layer"},
				{ID: "layer-dup", Name: "Duplicate", Path: "layer"},
			},
		}
		routes := DiscoverRoutes(ws)
		if len(routes) != 1 || routes[0].Path != "/layered" || routes[0].LayerName != "layer-id-fallback" {
			t.Fatalf("unexpected layer routes: %+v", routes)
		}
	})

	t.Run("skipped files directories empty and oversized lines", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "empty.go", "")
		writeTestFile(t, dir, "notes.txt", `app.get('/ignored-ext', h)`)
		writeTestFile(t, dir, "a.spec.js", `app.get('/ignored-spec-js', h)`)
		writeTestFile(t, dir, "a.test.ts", `app.get('/ignored-test-ts', h)`)
		writeTestFile(t, dir, "a.test.js", `app.get('/ignored-test-js', h)`)
		writeTestFile(t, dir, "mod_test.py", `@app.get("/ignored-py-suffix")`)
		writeTestFile(t, dir, "test_mod.py", `@app.get("/ignored-py-prefix")`)
		writeTestFile(t, dir, "dist/bundle.js", `app.get('/ignored-dist', h)`)
		writeTestFile(t, dir, "vendor/lib.go", `package v; func f() { http.HandleFunc("GET /ignored-vendor", h) }`)
		writeTestFile(t, dir, "long.go", "package main\n// "+strings.Repeat("x", 4200)+"\nfunc f() { http.HandleFunc(\"GET /ok-after-long\", h) }\n")
		writeTestFile(t, dir, "long_line_route.go", "package main\nfunc f() { "+strings.Repeat(" ", 4200)+"http.HandleFunc(\"GET /ignored-long-line\", h) }\n")
		writeTestFile(t, dir, "long.js", strings.Repeat(" ", 4200)+"app.use('/x', r)\n"+strings.Repeat(" ", 4200)+"app.get('/ignored-long-js', h)\napp.get('/ok-js', okHandler)\n")
		writeTestFile(t, dir, "long.py", strings.Repeat(" ", 4200)+"r = APIRouter(prefix='/a')\n"+strings.Repeat(" ", 4200)+"app.include_router(r, prefix='/b')\n"+strings.Repeat(" ", 4200)+"@app.get('/ignored-long-py')\n@app.get('/ok-py')\ndef ok_py(): pass\n")

		// Non-regular symlink should be skipped without error.
		_ = os.Symlink(filepath.Join(dir, "long.go"), filepath.Join(dir, "link.go"))

		routes := DiscoverRoutes(config.Workspace{Path: dir})
		gotPaths := make(map[string]bool, len(routes))
		for _, r := range routes {
			gotPaths[r.Path] = true
		}
		for _, want := range []string{"/ok-after-long", "/ok-js", "/ok-py"} {
			if !gotPaths[want] {
				t.Errorf("expected route %q to be discovered; got %+v", want, routes)
			}
		}
		for _, bad := range []string{
			"/ignored-ext", "/ignored-spec-js", "/ignored-test-ts", "/ignored-test-js",
			"/ignored-py-suffix", "/ignored-py-prefix", "/ignored-dist", "/ignored-vendor",
			"/ignored-long-line", "/ignored-long-js", "/ignored-long-py",
		} {
			if gotPaths[bad] {
				t.Errorf("route %q should have been skipped", bad)
			}
		}
	})

	t.Run("Go frameworks Handle groups chi scopes and brace tracking", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "fiber.go", `package main
import "github.com/gofiber/fiber/v2"
func setupFiber(app *fiber.App) {
	/* block comment */
	* star comment
	api := app.Group("/fiber")
	v1 := api.Group("/v1")
	v1.Get("", listRoot)
	v1.Post("/items", func(c *fiber.Ctx) error { return nil })
	header.Get("/excluded-header", ignored)
	app.Handle("PUT", "/direct", putHandler)
	v1.Handle("PATCH", "/patched", patchHandler)
	client.Handle("GET", "/excluded-client", ignored)
}
`)
		writeTestFile(t, dir, "no_fw.go", `package main
func setupPlain(r any) {
	r.GET("/upper-gin", h1)
	r.Get("/mixed-chi", h2)
	r.Handle("DELETE", "/plain-handle", h3)
	r.GET("", hEmptyNoPrefix)
	http.HandleFunc("GET /only-pattern")
	http.HandleFunc("invalid-pattern", hBad)
	http.HandleFunc("GET no-leading-slash", hBad2)
	http.HandleFunc("FOO /bad-method", hBad3)
	http.HandleFunc("", hEmpty)
	mux.HandleFunc("GET /inline-func", func(w http.ResponseWriter, r *http.Request) {})
}
`)
		writeTestFile(t, dir, "chi_nested.go", `package main
import "github.com/go-chi/chi/v5"
func setupChi(r chi.Router) {
	r.Route("/api", func(sub chi.Router) {
		s := "{not a brace} \"\\\"}\" '\\'}{' `+"`}`"+` // { ignored
		_ = s
		sub.Route("/v2", func(v2 chi.Router) {
			v2.Get("/users", listUsers)
			g := v2.Group("/nested")
			g.Post("/roles", addRole)
		})
		sub.Get("/meta", getMeta)
	})
	r.Route("/open-next", func(nx chi.Router)
	{
		nx.Get("/x", nextLineHandler)
	})
	}
	}
	r.Get("/root", getRoot)
}
`)
		writeTestFile(t, dir, "chi_multiline.go", `package main
import "github.com/go-chi/chi/v5"
func setupChiMultiline(r chi.Router) {
	r.Route("/open-comment", func(oc chi.Router)
	// comment before opening brace
	{
		oc.Post("/y", ocHandler)
	})
	func() {
		r.Route("/never-opened", func(r chi.Router)
	}
	r.Get("/after-unclosed", afterHandler)
}
`)
		routes := DiscoverRoutes(config.Workspace{Path: dir})
		find := func(method, path string) (DiscoveredRoute, bool) {
			for _, r := range routes {
				if r.Method == method && r.Path == path {
					return r, true
				}
			}
			return DiscoveredRoute{}, false
		}

		checks := []struct {
			method, path, fw, handler string
		}{
			{"GET", "/fiber/v1", "fiber", "listRoot"},
			{"POST", "/fiber/v1/items", "fiber", "inline"},
			{"PUT", "/direct", "fiber", "putHandler"},
			{"PATCH", "/fiber/v1/patched", "fiber", "patchHandler"},
			{"GET", "/upper-gin", "gin", "h1"},
			{"GET", "/mixed-chi", "chi", "h2"},
			{"DELETE", "/plain-handle", "gin", "h3"},
			{"GET", "/only-pattern", "go-net-http", ""},
			{"GET", "/inline-func", "go-net-http", "inline"},
			{"GET", "/api/v2/users", "chi", "listUsers"},
			{"POST", "/api/v2/nested/roles", "chi", "addRole"},
			{"GET", "/api/meta", "chi", "getMeta"},
			{"GET", "/open-next/x", "chi", "nextLineHandler"},
			{"POST", "/open-comment/y", "chi", "ocHandler"},
			{"GET", "/after-unclosed", "chi", "afterHandler"},
			{"GET", "/root", "chi", "getRoot"},
		}
		for _, c := range checks {
			got, ok := find(c.method, c.path)
			if !ok {
				t.Errorf("missing Go route %s %s (got: %+v)", c.method, c.path, routes)
				continue
			}
			if got.Framework != c.fw || got.Handler != c.handler {
				t.Errorf("Go route %s %s = (fw=%q, handler=%q), want (%q, %q)", c.method, c.path, got.Framework, got.Handler, c.fw, c.handler)
			}
		}
		for _, excluded := range []string{"/excluded-header", "/excluded-client", "/bad-method", "no-leading-slash"} {
			for _, r := range routes {
				if r.Path == excluded {
					t.Errorf("excluded Go route %q discovered: %+v", excluded, r)
				}
			}
		}
	})

	t.Run("JS TS Fastify NestJS Express mounts and exclusions", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "server.mjs", `// mount comment
/* block comment */
* star comment
import Fastify from 'fastify';
const fastify = Fastify();
const v1 = {};
const users = {};
fastify.use('/api', authMw, v1);
v1.use('/v1', users);
users.get('/list', async (req, res) => {});
fastify.all('/catch', catchAll);
axios.get('/ignored-axios', cb);
this.http.get('/ignored-angular', cb);
`)
		writeTestFile(t, dir, "nest.tsx", `
@Controller()
export class RootCtrl {
  @Get('health')
  // comment before handler
  @CustomDec()

  public async checkHealth() {}

  @Post('no-handler')
  const x = 1;

  @All('any-route')
  handleAny() {}
}
`)
		writeTestFile(t, dir, "dup.jsx", `app.get('/same', h1);`)
		routes := DiscoverRoutes(config.Workspace{Path: dir})
		byKey := make(map[string]DiscoveredRoute, len(routes))
		for _, r := range routes {
			byKey[r.Method+" "+r.Path] = r
		}

		for _, tc := range []struct {
			key, fw, handler string
		}{
			{"GET /api/v1/list", "fastify", "inline"},
			{"ANY /catch", "fastify", "catchAll"},
			{"GET /health", "nestjs", "checkHealth"},
			{"POST /no-handler", "nestjs", ""},
			{"ANY /any-route", "nestjs", "handleAny"},
			{"GET /same", "express", "h1"},
		} {
			got, ok := byKey[tc.key]
			if !ok {
				t.Errorf("missing JS/TS route %q (got: %+v)", tc.key, routes)
				continue
			}
			if got.Framework != tc.fw || got.Handler != tc.handler {
				t.Errorf("JS/TS route %q = (fw=%q, handler=%q), want (%q, %q)", tc.key, got.Framework, got.Handler, tc.fw, tc.handler)
			}
		}
		if _, bad := byKey["GET /ignored-axios"]; bad {
			t.Errorf("axios.get should be excluded")
		}
		if _, bad := byKey["GET /ignored-angular"]; bad {
			t.Errorf("this.http.get should be excluded")
		}
	})

	t.Run("Python Flask Blueprint FastAPI include_router and method parsing", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "bp.py", `# comment
from flask import Flask, Blueprint
app = Flask(__name__)
bp = Blueprint("bp", __name__, url_prefix="/bp")
bp2 = Blueprint("bp2", __name__, url_prefix="/inner")
app.register_blueprint(bp2, url_prefix="/outer")

@bp.route("/items")
@other_decorator

# comment
def default_get():
    pass

@bp2.route("sub", methods=["POST", "TRACE", "DELETE"])
not_a_def = True

@app.route("/tuple-fallback", methods=("POST", "PUT"))
def tuple_fallback():
    pass

@app.route("/tuple-single", methods=("PATCH",)) # note (extra)
def tuple_single():
    pass

@app.route("no-prefix-no-slash", methods=["GET"])
def skipped1():
    pass

@app.route("/empty-methods", methods=[])
def fallback_get():
    pass

@app.route("/invalid-methods", methods=["TRACE", "CONNECT"])
def fallback_get2():
    pass

@app.route("/dup-methods", methods=["GET", "GET"])
def dup_get():
    pass

@bp.get("rel-get")
def rel_get():
    pass

@app.get("no-slash-skipped")
def skipped2():
    pass
`)
		writeTestFile(t, dir, "inc.py", `from fastapi import FastAPI, APIRouter
app = FastAPI()
r = APIRouter()
app.include_router(r, prefix="/inc")

@r.post("/run")
async def run_job():
    return {}
`)
		routes := DiscoverRoutes(config.Workspace{Path: dir})
		byKey := make(map[string]DiscoveredRoute, len(routes))
		for _, r := range routes {
			byKey[r.Method+" "+r.Path] = r
		}
		for _, want := range []string{
			"GET /bp/items",
			"POST /outer/inner/sub",
			"DELETE /outer/inner/sub",
			"POST /tuple-fallback",
			"PUT /tuple-fallback",
			"PATCH /tuple-single",
			"GET /empty-methods",
			"GET /invalid-methods",
			"GET /dup-methods",
			"GET /bp/rel-get",
			"POST /inc/run",
		} {
			if _, ok := byKey[want]; !ok {
				t.Errorf("missing Python route %q (got: %+v)", want, routes)
			}
		}
		if r := byKey["POST /tuple-fallback"]; r.Handler != "tuple_fallback" || r.Framework != "flask" {
			t.Errorf("unexpected tuple POST route: %+v", r)
		}
		if r := byKey["PATCH /tuple-single"]; r.Handler != "tuple_single" || r.Framework != "flask" {
			t.Errorf("unexpected tuple PATCH route: %+v", r)
		}
		if r := byKey["GET /bp/items"]; r.Handler != "default_get" || r.Framework != "flask" {
			t.Errorf("unexpected flask blueprint route: %+v", r)
		}
		if r := byKey["POST /outer/inner/sub"]; r.Handler != "" {
			t.Errorf("expected empty handler when non-def follows decorator, got %q", r.Handler)
		}
		for _, bad := range []string{"TRACE /outer/inner/sub", "GET /tuple-fallback", "GET /tuple-single", "GET /no-prefix-no-slash", "GET /no-slash-skipped"} {
			if _, ok := byKey[bad]; ok {
				t.Errorf("unexpected Python route %q", bad)
			}
		}
	})

	t.Run("OpenAPI YAML and JSON edge cases", func(t *testing.T) {
		dir := t.TempDir()
		writeTestFile(t, dir, "bad_openapi.yaml", "paths: [unclosed")
		writeTestFile(t, dir, "empty_openapi.yaml", "")
		writeTestFile(t, dir, "list_openapi.yaml", "- item1\n- item2\n")
		writeTestFile(t, dir, "nopaths_openapi.yaml", "openapi: 3.0.0\ninfo:\n  title: x\n")
		writeTestFile(t, dir, "desc_openapi.yml", `openapi: "3.0.0"
paths:
  no-slash:
    get: {}
  /not-map: "str"
  /items:
    parameters: []
    trace: {}
    get:
      description: Desc fallback
    delete: scalar-op
`)
		writeTestFile(t, dir, "bad_swagger.json", `{invalid`)
		writeTestFile(t, dir, "empty_swagger.json", `{"paths":{}}`)
		writeTestFile(t, dir, "desc_swagger.json", `{"paths":{"no-slash":{"get":{}},"/v1/desc":{"parameters":[],"put":{"operationId":"updateDesc","description":"JSON desc"}}}}`)

		routes := DiscoverRoutes(config.Workspace{Path: dir})
		byKey := make(map[string]DiscoveredRoute, len(routes))
		for _, r := range routes {
			byKey[r.Method+" "+r.Path] = r
		}
		if got, ok := byKey["GET /items"]; !ok || got.Description != "Desc fallback" {
			t.Errorf("unexpected YAML description fallback route: %+v ok=%v", got, ok)
		}
		if _, ok := byKey["DELETE /items"]; !ok {
			t.Errorf("expected DELETE /items from scalar op mapping")
		}
		if got, ok := byKey["PUT /v1/desc"]; !ok || got.Description != "JSON desc" || got.Handler != "updateDesc" {
			t.Errorf("unexpected JSON description fallback route: %+v ok=%v", got, ok)
		}
		for _, bad := range []string{"TRACE /items", "GET /no-slash", "GET /not-map"} {
			if _, ok := byKey[bad]; ok {
				t.Errorf("unexpected OpenAPI route %q", bad)
			}
		}

		// Direct helper edge cases.
		if extractRoutesFromFile("a.txt", "a.txt", []byte("hi"), "") != nil {
			t.Error("expected nil for unsupported file extension")
		}
		if yamlMappingLookup(nil, "paths") != nil {
			t.Error("expected nil for nil yaml node")
		}
		if yamlMappingLookup(&yaml.Node{Kind: yaml.SequenceNode}, "paths") != nil {
			t.Error("expected nil for non-mapping yaml node")
		}
		if got := findJSONKeyLine([]string{`{"a":1}`}, "missing", -5); got != 1 {
			t.Errorf("findJSONKeyLine missing = %d, want 1", got)
		}
		if got := joinRoutePaths("", ""); got != "/" {
			t.Errorf("joinRoutePaths('','') = %q, want /", got)
		}
		if got := joinRoutePaths("", "/sub/"); got != "/sub" {
			t.Errorf("joinRoutePaths('','/sub/') = %q, want /sub", got)
		}
		if got := joinRoutePaths("/pfx/", ""); got != "/pfx" {
			t.Errorf("joinRoutePaths('/pfx/','') = %q, want /pfx", got)
		}
		if got := cleanHandlerName("  func (x int)  "); got != "inline" {
			t.Errorf("cleanHandlerName func( = %q", got)
		}
		if got := cleanHandlerName("handlerFn(arg);"); got != "handlerFn" {
			t.Errorf("cleanHandlerName call = %q", got)
		}
		if got := normalizeDiscoveredMethod("all"); got != "ANY" {
			t.Errorf("normalizeDiscoveredMethod(all) = %q", got)
		}
		if got := normalizeDiscoveredMethod(""); got != "ANY" {
			t.Errorf("normalizeDiscoveredMethod('') = %q", got)
		}
	})

	t.Run("InferBaseURL additional markers", func(t *testing.T) {
		zenitMod := t.TempDir()
		writeTestFile(t, zenitMod, "go.mod", "module github.com/Zenit-Hosting-de/zenit-ops\n")
		if got := InferBaseURL(config.Workspace{Name: "custom", Path: zenitMod}); got != "http://127.0.0.1:3333" {
			t.Errorf("zenit-ops go.mod InferBaseURL = %q, want :3333", got)
		}

		for _, marker := range []string{"requirements.txt", "Pipfile", "setup.py", "main.py", "app.py"} {
			d := t.TempDir()
			writeTestFile(t, d, marker, "x")
			if got := InferBaseURL(config.Workspace{Name: "svc", Path: d}); got != "http://127.0.0.1:8000" {
				t.Errorf("marker %s InferBaseURL = %q, want :8000", marker, got)
			}
		}

		empty := t.TempDir()
		if got := InferBaseURL(config.Workspace{Name: "empty", Path: empty}); got != "http://127.0.0.1:8080" {
			t.Errorf("default InferBaseURL = %q, want :8080", got)
		}
	})
}

func TestInterpolationDotEnvAndCURL(t *testing.T) {
	t.Run("interpolateVars edge cases", func(t *testing.T) {
		vars := map[string]string{
			"host":         "127.0.0.1",
			"api.base-url": "http://127.0.0.1:8080",
			"empty":        "",
		}
		if got := interpolateVars("", vars); got != "" {
			t.Errorf("empty input = %q", got)
		}
		if got := interpolateVars("{{host}}", nil); got != "{{host}}" {
			t.Errorf("nil vars = %q", got)
		}
		if got := interpolateVars("no braces", vars); got != "no braces" {
			t.Errorf("plain string = %q", got)
		}
		got := interpolateVars("{{ api.base-url }}/{{host}}/{{missing}}/{{empty}}/{{123}}", vars)
		want := "http://127.0.0.1:8080/127.0.0.1/{{missing}}//{{123}}"
		if got != want {
			t.Errorf("interpolateVars = %q, want %q", got, want)
		}
	})

	t.Run("resolveExecuteRequest skips blank interpolated keys", func(t *testing.T) {
		method, finalURL, body, headers, auth := resolveExecuteRequest(ExecuteRequest{
			Method: "  post ",
			URL:    "{{base}}/path?existing=1",
			QueryParams: map[string]string{
				"{{blank}}": "skip",
				"{{qkey}}":  "{{qval}}",
				"   ":       "skip2",
			},
			Headers: map[string]string{
				"{{blank}}": "skip",
				"{{hkey}}":  "{{hval}}",
			},
			Body: `{"k":"{{qval}}"}`,
			Auth: &APIAuthConfig{
				Type:       " API_KEY ",
				HeaderName: "{{hdr}}",
				Value:      "{{tok}}",
				Username:   "{{user}}",
				Password:   "{{pass}}",
				Token:      "{{tok}}",
			},
			Variables: map[string]string{
				"base":  "http://127.0.0.1:9000",
				"blank": "   ",
				"qkey":  "mode",
				"qval":  "fast",
				"hkey":  "X-Test",
				"hval":  "yes",
				"hdr":   "X-Api",
				"tok":   "t123",
				"user":  "u1",
				"pass":  "p1",
			},
		})
		if method != "POST" || !strings.Contains(finalURL, "existing=1") || !strings.Contains(finalURL, "mode=fast") {
			t.Fatalf("unexpected resolved method=%q url=%q", method, finalURL)
		}
		if body != `{"k":"fast"}` || len(headers) != 1 || headers["X-Test"] != "yes" {
			t.Fatalf("unexpected body=%q headers=%+v", body, headers)
		}
		if auth == nil || auth.Type != "api_key" || auth.HeaderName != "X-Api" || auth.Value != "t123" || auth.Username != "u1" || auth.Password != "p1" || auth.Token != "t123" {
			t.Fatalf("unexpected auth=%+v", auth)
		}
	})

	t.Run("applyAuthToHeaders all branches", func(t *testing.T) {
		h := http.Header{}
		applyAuthToHeaders(h, nil)
		applyAuthToHeaders(h, &APIAuthConfig{Type: "none"})
		applyAuthToHeaders(h, &APIAuthConfig{Type: "bearer", Token: ""})
		applyAuthToHeaders(h, &APIAuthConfig{Type: "basic"})
		applyAuthToHeaders(h, &APIAuthConfig{Type: "api_key", Value: ""})
		if len(h) != 0 {
			t.Fatalf("expected no headers set, got %+v", h)
		}

		applyAuthToHeaders(h, &APIAuthConfig{Type: "bearer", Token: "abc"})
		if h.Get("Authorization") != "Bearer abc" {
			t.Errorf("bearer header = %q", h.Get("Authorization"))
		}
		applyAuthToHeaders(h, &APIAuthConfig{Type: "basic", Username: "u"})
		wantBasic := "Basic " + base64.StdEncoding.EncodeToString([]byte("u:"))
		if h.Get("Authorization") != wantBasic {
			t.Errorf("basic header = %q, want %q", h.Get("Authorization"), wantBasic)
		}
		applyAuthToHeaders(h, &APIAuthConfig{Type: "api_key", Value: "k1"})
		if h.Get("X-API-Key") != "k1" {
			t.Errorf("default api_key header = %q", h.Get("X-API-Key"))
		}
		applyAuthToHeaders(h, &APIAuthConfig{Type: "api_key", HeaderName: "X-Custom", Value: "k2"})
		if h.Get("X-Custom") != "k2" {
			t.Errorf("custom api_key header = %q", h.Get("X-Custom"))
		}
	})

	t.Run("ExportCURL auth and JSON Content-Type inference", func(t *testing.T) {
		cBasic := ExportCURL(ExecuteRequest{
			URL:  "http://127.0.0.1:8080/items",
			Auth: &APIAuthConfig{Type: "basic", Username: "bob", Password: "pw"},
			Body: `[1,2,3]`,
		})
		for _, want := range []string{"-L", "-X GET", "-u 'bob:pw'", "Content-Type: application/json", "--data-raw '[1,2,3]'"} {
			if !strings.Contains(cBasic, want) {
				t.Errorf("ExportCURL basic missing %q in %s", want, cBasic)
			}
		}

		cKey := ExportCURL(ExecuteRequest{
			Method: "POST",
			URL:    "http://127.0.0.1:8080/key",
			Auth:   &APIAuthConfig{Type: "api_key", Value: "secret"},
			Body:   "plain text",
		})
		if !strings.Contains(cKey, "X-API-Key: secret") || strings.Contains(cKey, "Content-Type: application/json") {
			t.Errorf("unexpected ExportCURL api_key: %s", cKey)
		}
	})

	t.Run("loadWorkspaceDotEnvFallback parsing edge cases", func(t *testing.T) {
		if got := loadWorkspaceDotEnvFallback(""); len(got) != 0 {
			t.Errorf("expected empty map for empty path, got %+v", got)
		}
		dir := t.TempDir()
		writeTestFile(t, dir, ".env", strings.Join([]string{
			"# full line comment",
			"",
			"export QUOTED=\"hello world\"",
			"SINGLE='single val'",
			"INLINE=value # trailing comment",
			"HASHNO_SPACE=a#b",
			"NO_EQUALS_LINE",
			"123INVALID=skip",
			"OVERRIDDEN=base",
		}, "\r\n"))
		writeTestFile(t, dir, ".env.local", "OVERRIDDEN=local\n")
		// Empty file skipped
		writeTestFile(t, t.TempDir(), ".env", "")

		got := loadWorkspaceDotEnvFallback(dir)
		want := map[string]string{
			"QUOTED":       "hello world",
			"SINGLE":       "single val",
			"INLINE":       "value",
			"HASHNO_SPACE": "a#b",
			"OVERRIDDEN":   "local",
		}
		for k, w := range want {
			if got[k] != w {
				t.Errorf("dotenv[%q] = %q, want %q", k, got[k], w)
			}
		}
		if _, exists := got["123INVALID"]; exists {
			t.Error("invalid dotenv key should be skipped")
		}
	})
}

func TestExecuteMethodsSSRFRedirectsTruncationAndErrors(t *testing.T) {
	t.Run("method validation and IsSelfTarget", func(t *testing.T) {
		for _, bad := range []string{"", "TRACE", "CONNECT", "PROPFIND", "INVALID"} {
			resp := Execute(context.Background(), ExecuteRequest{Method: bad, URL: "http://127.0.0.1:8080"}, true)
			if resp.Error == "" || !strings.Contains(resp.Error, "invalid HTTP method") {
				t.Errorf("method %q error = %q, want invalid HTTP method", bad, resp.Error)
			}
		}

		RegisterSelfListenAddr("127.0.0.1:4567")
		t.Cleanup(func() { RegisterSelfListenAddr("") })
		selfURL, _ := url.Parse("http://127.0.0.1:4567/api/health")
		otherURL, _ := url.Parse("http://127.0.0.1:9999/api/health")
		if !IsSelfTarget(selfURL) {
			t.Error("expected IsSelfTarget true for registered addr")
		}
		if IsSelfTarget(otherURL) {
			t.Error("expected IsSelfTarget false for unregistered addr")
		}
	})

	t.Run("isLoopbackHost edge cases", func(t *testing.T) {
		for host, want := range map[string]bool{
			"localhost":        true,
			"LOCALHOST.":       true,
			"api.localhost":    true,
			"127.0.0.1":        true,
			"127.0.0.2":        true,
			"::1":              true,
			"[::1]":            true,
			"::ffff:127.0.0.1": true,
			"10.0.0.1":         false,
			"192.168.1.1":      false,
			"example.com":      false,
			"":                 false,
		} {
			if got := isLoopbackHost(host); got != want {
				t.Errorf("isLoopbackHost(%q) = %v, want %v", host, got, want)
			}
		}
	})

	t.Run("nil ctx timeout capping nonstandard status and auto Content-Type", func(t *testing.T) {
		var ctMu sync.Mutex
		var gotCT string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctMu.Lock()
			gotCT = r.Header.Get("Content-Type")
			ctMu.Unlock()
			switch r.URL.Path {
			case "/slow":
				time.Sleep(150 * time.Millisecond)
				w.WriteHeader(http.StatusOK)
			case "/custom-status":
				w.WriteHeader(299)
				_, _ = w.Write([]byte(`{"sniffed":true}`))
			case "/bad-json":
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{not-json`))
			case "/loop":
				http.Redirect(w, r, "/loop", http.StatusFound)
			case "/trunc-json":
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"pad":"` + strings.Repeat("a", maxResponseBodyBytes+1024) + `"}`))
			case "/broken-body":
				hj, ok := w.(http.Hijacker)
				if !ok {
					w.WriteHeader(http.StatusInternalServerError)
					return
				}
				conn, buf, err := hj.Hijack()
				if err != nil {
					return
				}
				_, _ = buf.WriteString("HTTP/1.1 200 OK\r\nContent-Length: 100\r\n\r\nshort")
				_ = buf.Flush()
				_ = conn.Close()
			}
		}))
		defer srv.Close()

		// nil ctx + TimeoutMs > maxExecuteTimeout + JSON auto Content-Type + non-standard status text + sniffed JSON
		resp := Execute(nil, ExecuteRequest{
			Method:    "POST",
			URL:       srv.URL + "/custom-status",
			Body:      `{"hello":"world"}`,
			TimeoutMs: 60000,
		}, true)
		if resp.Error != "" || resp.StatusCode != 299 || !strings.Contains(resp.StatusText, "299") {
			t.Fatalf("unexpected custom-status resp: %+v", resp)
		}
		ctMu.Lock()
		actualCT := gotCT
		ctMu.Unlock()
		if actualCT != "application/json" {
			t.Errorf("expected inferred Content-Type application/json, got %q", actualCT)
		}
		if !resp.IsJSON || !strings.Contains(resp.Body, "\n  \"sniffed\": true") {
			t.Errorf("expected sniffed pretty JSON, got isJSON=%v body=%q", resp.IsJSON, resp.Body)
		}

		// Invalid JSON with application/json header
		badJSON := Execute(context.Background(), ExecuteRequest{Method: "GET", URL: srv.URL + "/bad-json"}, true)
		if badJSON.Error != "" || badJSON.IsJSON || badJSON.Body != "{not-json" {
			t.Errorf("unexpected bad-json resp: %+v", badJSON)
		}

		// Truncated JSON sets both BodyTruncated and IsJSON
		truncJSON := Execute(context.Background(), ExecuteRequest{Method: "GET", URL: srv.URL + "/trunc-json"}, true)
		if truncJSON.Error != "" || !truncJSON.BodyTruncated || !truncJSON.IsJSON || truncJSON.SizeBytes != maxResponseBodyBytes {
			t.Errorf("unexpected trunc-json resp: err=%q trunc=%v isJSON=%v size=%d", truncJSON.Error, truncJSON.BodyTruncated, truncJSON.IsJSON, truncJSON.SizeBytes)
		}

		// Timeout triggered by small TimeoutMs
		timeoutResp := Execute(context.Background(), ExecuteRequest{Method: "GET", URL: srv.URL + "/slow", TimeoutMs: 30}, true)
		if timeoutResp.Error == "" {
			t.Error("expected timeout error for slow endpoint")
		}

		// Too many redirects
		loopResp := Execute(context.Background(), ExecuteRequest{Method: "GET", URL: srv.URL + "/loop"}, true)
		if loopResp.Error == "" {
			t.Error("expected redirect loop error")
		}

		// Truncated TCP stream causes body read error
		brokenResp := Execute(context.Background(), ExecuteRequest{Method: "GET", URL: srv.URL + "/broken-body"}, true)
		if brokenResp.Error == "" || !strings.Contains(brokenResp.Error, "read response body") {
			t.Errorf("expected read response body error, got %q", brokenResp.Error)
		}

		// Exact boundary (256 KiB) must NOT truncate
		exactSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/plain")
			_, _ = w.Write([]byte(strings.Repeat("B", maxResponseBodyBytes)))
		}))
		defer exactSrv.Close()
		exactResp := Execute(context.Background(), ExecuteRequest{Method: "GET", URL: exactSrv.URL}, true)
		if exactResp.Error != "" || exactResp.BodyTruncated || exactResp.SizeBytes != maxResponseBodyBytes {
			t.Errorf("exact max size response should not truncate: err=%q trunc=%v size=%d", exactResp.Error, exactResp.BodyTruncated, exactResp.SizeBytes)
		}
	})
}

func TestEvaluateAssertionsAndJSONHelpersExtra(t *testing.T) {
	parsed := map[string]any{
		"name":  "zenit",
		"count": json.Number("7"),
		"flag":  true,
		"ratio": float64(1.5),
		"empty": nil,
		"arr":   []any{"x", "y"},
		"obj":   map[string]any{"inner": "val"},
	}
	headers := http.Header{"X-Multi": {"a", "b"}}
	prettyResp := ExecuteResponse{
		StatusCode: 404,
		LatencyMs:  50,
		Body:       "{\n  \"name\": \"zenit\"\n}",
	}
	rawStr := `{"name":"zenit"}`

	cases := []struct {
		name      string
		spec      AssertionSpec
		parsed    any
		hasJSON   bool
		wantPass  bool
		wantMsgIn string
	}{
		{"status_eq invalid", AssertionSpec{Type: "status_eq", Expected: "abc"}, parsed, true, false, "invalid expected status"},
		{"status_2xx fail", AssertionSpec{Type: "status_2xx"}, parsed, true, false, "expected 2xx"},
		{"json_field_eq no json", AssertionSpec{Type: "json_field_eq", Target: "name", Expected: "zenit"}, nil, false, false, "not valid JSON"},
		{"json_field_eq missing", AssertionSpec{Type: "json_field_eq", Target: "missing", Expected: "1"}, parsed, true, false, "not found"},
		{"json_field_eq bool", AssertionSpec{Type: "json_field_eq", Target: "flag", Expected: "true"}, parsed, true, true, "equals"},
		{"json_field_eq null", AssertionSpec{Type: "json_field_eq", Target: "empty", Expected: "null"}, parsed, true, true, "equals"},
		{"json_field_eq float", AssertionSpec{Type: "json_field_eq", Target: "ratio", Expected: "1.5"}, parsed, true, true, "equals"},
		{"json_field_eq object", AssertionSpec{Type: "json_field_eq", Target: "obj", Expected: `{"inner":"val"}`}, parsed, true, true, "equals"},
		{"json_field_exists no json", AssertionSpec{Type: "json_field_exists", Target: "name"}, nil, false, false, "not valid JSON"},
		{"json_field_exists expected fallback", AssertionSpec{Type: "json_field_exists", Expected: "arr.1"}, parsed, true, true, "exists"},
		{"json_field_exists null value", AssertionSpec{Type: "json_field_exists", Target: "empty"}, parsed, true, true, "exists"},
		{"regex empty", AssertionSpec{Type: "regex_match", Expected: ""}, parsed, true, false, "required"},
		{"regex invalid", AssertionSpec{Type: "regex_match", Expected: "["}, parsed, true, false, "invalid regex"},
		{"regex targeted no json", AssertionSpec{Type: "regex_match", Target: "name", Expected: "zen"}, nil, false, false, "not valid JSON"},
		{"regex targeted missing", AssertionSpec{Type: "regex_match", Target: "nope", Expected: "zen"}, parsed, true, false, "not found"},
		{"regex targeted pass", AssertionSpec{Type: "regex_match", Target: "name", Expected: "^zen"}, parsed, true, true, "matched"},
		{"regex targeted fail", AssertionSpec{Type: "regex_match", Target: "name", Expected: "^foo"}, parsed, true, false, "did not match"},
		{"regex pretty body fallback", AssertionSpec{Type: "regex_match", Expected: `\n  "name": "zenit"`}, parsed, true, true, "matched"},
		{"regex zero length match", AssertionSpec{Type: "regex_match", Expected: `^`}, parsed, true, true, "matched"},
		{"latency invalid", AssertionSpec{Type: "latency_lt_ms", Expected: "fast"}, parsed, true, false, "invalid latency"},
		{"header_exists expected fallback", AssertionSpec{Type: "header_exists", Expected: "x-multi"}, parsed, true, true, "is present"},
		{"header_exists empty", AssertionSpec{Type: "header_exists"}, parsed, true, false, "required"},
		{"header_eq empty", AssertionSpec{Type: "header_eq", Expected: "a"}, parsed, true, false, "required"},
		{"header_eq multi pass", AssertionSpec{Type: "header_eq", Target: "X-Multi", Expected: "a, b"}, parsed, true, true, "equals"},
		{"header_eq missing", AssertionSpec{Type: "header_eq", Target: "X-Missing", Expected: "a"}, parsed, true, false, "not found"},
		{"unsupported", AssertionSpec{Type: "unknown_check"}, parsed, true, false, "unsupported"},
	}
	for _, tc := range cases {
		res := evaluateAssertion(tc.spec, prettyResp, rawStr, headers, tc.parsed, tc.hasJSON)
		if res.Passed != tc.wantPass {
			t.Errorf("%s: passed=%v, want %v (msg=%q actual=%q)", tc.name, res.Passed, tc.wantPass, res.Message, res.Actual)
		}
		if !strings.Contains(res.Message, tc.wantMsgIn) {
			t.Errorf("%s: msg=%q missing %q", tc.name, res.Message, tc.wantMsgIn)
		}
	}

	// lookupJSONPath edge cases
	for _, path := range []string{"", "a..b", "arr.-1", "arr.9", "arr.abc", "name.sub"} {
		if _, ok := lookupJSONPath(parsed, path); ok {
			t.Errorf("lookupJSONPath(%q) unexpectedly succeeded", path)
		}
	}
	// stringifyJSONValue fallback for unmarshalable Go type
	if got := stringifyJSONValue(make(chan int)); !strings.HasPrefix(got, "0x") {
		t.Errorf("stringifyJSONValue(chan) = %q, want pointer format", got)
	}
}

func TestStoreEdgeCasesAndRedactionExtra(t *testing.T) {
	t.Run("validation and unconfigured store", func(t *testing.T) {
		// Both zero-value &Store{} and NewStore with blank dataDir leave dir empty and reject writes.
		unconf := &Store{}
		if _, err := unconf.SaveRequest("ws1", SavedRequest{URL: "http://127.0.0.1"}); err == nil {
			t.Error("expected error saving with unconfigured store dir")
		}

		t.Chdir(t.TempDir())
		for _, blank := range []string{"", "   \t  "} {
			blankStore := NewStore(blank)
			if blankStore.dir != "" {
				t.Errorf("NewStore(%q).dir = %q, want empty", blank, blankStore.dir)
			}
			if _, err := blankStore.SaveRequest("ws1", SavedRequest{URL: "http://127.0.0.1"}); err == nil {
				t.Errorf("expected error saving request with NewStore(%q)", blank)
			}
			if _, err := blankStore.SaveEnvironment("ws1", APIEnvironment{Name: "dev"}); err == nil {
				t.Errorf("expected error saving env with NewStore(%q)", blank)
			}
			if err := blankStore.AppendHistory("ws1", ExecuteResponse{Method: "GET", URL: "http://127.0.0.1"}); err == nil {
				t.Errorf("expected error appending history with NewStore(%q)", blank)
			}
			if _, err := os.Stat("apistudio"); !os.IsNotExist(err) {
				t.Errorf("NewStore(%q) must not create relative apistudio directory (stat err=%v)", blank, err)
			}
		}

		store := NewStore(t.TempDir())
		if _, err := store.SaveRequest("", SavedRequest{URL: "http://127.0.0.1"}); err == nil {
			t.Error("expected error for empty wsID")
		}
		if _, err := store.SaveRequest("ws", SavedRequest{}); err == nil {
			t.Error("expected error for empty URL")
		}
		if _, err := store.SaveRequest("ws", SavedRequest{URL: "http://127.0.0.1", Method: "TRACE"}); err == nil {
			t.Error("expected error for invalid method")
		}
		if _, err := store.SaveRequest("..", SavedRequest{URL: "http://127.0.0.1"}); err == nil {
			t.Error("expected error for traversal wsID")
		}
		if err := store.DeleteSaved("", "id"); err == nil {
			t.Error("expected error deleting with empty wsID")
		}
		if _, err := store.SaveEnvironment("", APIEnvironment{Name: "dev"}); err == nil {
			t.Error("expected error saving env with empty wsID")
		}
		if _, err := store.SaveEnvironment("ws", APIEnvironment{}); err == nil {
			t.Error("expected error saving env with empty name")
		}
		if _, err := store.SaveEnvironment("ws", APIEnvironment{Name: "dev", Variables: map[string]string{"BAD": "a\x00b"}}); err == nil {
			t.Error("expected error for NUL byte in env var")
		}
		if err := store.DeleteEnvironment("", "e1"); err == nil {
			t.Error("expected error deleting env with empty wsID")
		}
		if err := store.DeleteEnvironment("ws", "missing"); err == nil {
			t.Error("expected error deleting missing env")
		}
		if err := store.AppendHistory("", ExecuteResponse{}); err == nil {
			t.Error("expected error appending history with empty wsID")
		}
	})

	t.Run("defaults cloning redaction templates and corrupt JSON load", func(t *testing.T) {
		dataDir := t.TempDir()
		store := NewStore(dataDir)
		noFollow := false
		saved, err := store.SaveRequest("ws/clean", SavedRequest{
			URL:             "http://127.0.0.1:8080/x",
			QueryParams:     map[string]string{"a": "1"},
			Assertions:      []AssertionSpec{{Type: "status_2xx"}},
			FollowRedirects: &noFollow,
			Headers: map[string]string{
				"Proxy-Authorization": "Basic raw",
				"API-Key":             "rawkey",
				"X-User-Apikey":       "raw2",
				"X-User-Password":     "pw",
				"Cookie":              "session={{SID}}; csrf={{CSRF}}",
				"Accept":              "application/json",
				"":                    "empty-key",
			},
			Auth: &APIAuthConfig{
				Type:  "api_key",
				Value: "literal-key",
			},
		})
		if err != nil {
			t.Fatalf("SaveRequest failed: %v", err)
		}
		if saved.Method != "GET" || saved.Name != "GET http://127.0.0.1:8080/x" {
			t.Errorf("unexpected defaults: method=%q name=%q", saved.Method, saved.Name)
		}
		for _, k := range []string{"Proxy-Authorization", "API-Key", "X-User-Apikey", "X-User-Password"} {
			if saved.Headers[k] != redactedValue {
				t.Errorf("header %q = %q, want %q", k, saved.Headers[k], redactedValue)
			}
		}
		if saved.Headers["Cookie"] != "session={{SID}}; csrf={{CSRF}}" {
			t.Errorf("template cookie should be preserved, got %q", saved.Headers["Cookie"])
		}
		if saved.Auth == nil || saved.Auth.Value != redactedValue {
			t.Errorf("raw api_key auth value should be redacted, got %+v", saved.Auth)
		}

		// Corrupt JSON and null slice JSON should load gracefully as empty lists.
		corruptPath := filepath.Join(dataDir, "apistudio", "corrupt.json")
		_ = os.WriteFile(corruptPath, []byte("{bad"), 0o600)
		if got := store.ListSaved("corrupt"); len(got) != 0 {
			t.Errorf("corrupt file should yield empty list, got %+v", got)
		}
		nullPath := filepath.Join(dataDir, "apistudio", "nulls.json")
		_ = os.WriteFile(nullPath, []byte(`{"saved":null,"history":null,"environments":null}`), 0o600)
		st := store.State(config.Workspace{ID: "nulls"}, "")
		if st.Saved == nil || st.History == nil || st.Environments == nil {
			t.Errorf("expected non-nil slices from nulls.json: %+v", st)
		}

		// AppendHistory generates ID and timestamp when omitted.
		if err := store.AppendHistory("nulls", ExecuteResponse{Method: "get", URL: "http://127.0.0.1"}); err != nil {
			t.Fatalf("AppendHistory failed: %v", err)
		}
		st = store.State(config.Workspace{ID: "nulls"}, "")
		if len(st.History) != 1 || !strings.HasPrefix(st.History[0].ID, "exec-") || st.History[0].Timestamp.IsZero() {
			t.Errorf("unexpected generated history entry: %+v", st.History)
		}

		// Environment masking, [REDACTED] preservation, blank key skip, name lookup, nil store lookup.
		env, err := store.SaveEnvironment("ws-env", APIEnvironment{
			Name: "Staging",
			Variables: map[string]string{
				"   ":       "ignored",
				"SHORT_KEY": "abc",
				"URI_VAL":   "postgres://admin:secret@db.local/app",
				"GH_PAT":    "ghp_1234567890123456789012345",
				"EMPTY_KEY": "",
				"PLAIN":     "hello",
			},
		})
		if err != nil {
			t.Fatalf("SaveEnvironment failed: %v", err)
		}
		if env.Variables["SHORT_KEY"] != "••••" || env.Variables["EMPTY_KEY"] != "" || env.Variables["PLAIN"] != "hello" {
			t.Errorf("unexpected masking: %+v", env.Variables)
		}
		if !strings.Contains(env.Variables["URI_VAL"], "••••") || !strings.Contains(env.Variables["GH_PAT"], "••••") {
			t.Errorf("expected high-signal values masked: %+v", env.Variables)
		}
		// Sending "[REDACTED]" preserves original secret.
		if _, err := store.SaveEnvironment("ws-env", APIEnvironment{
			ID:        env.ID,
			Name:      "Staging",
			Variables: map[string]string{"SHORT_KEY": redactedValue},
		}); err != nil {
			t.Fatalf("SaveEnvironment preserve failed: %v", err)
		}
		if got := store.ResolveEnvironmentVariables("ws-env", "staging"); got["SHORT_KEY"] != "abc" {
			t.Errorf("case-insensitive name lookup / redacted preserve failed: %+v", got)
		}
		if got := (*Store)(nil).ResolveEnvironmentVariables("ws-env", "staging"); len(got) != 0 {
			t.Errorf("nil store ResolveEnvironmentVariables = %+v", got)
		}
		if got := store.ResolveEnvironmentVariables("ws-env", ""); len(got) != 0 {
			t.Errorf("empty envID ResolveEnvironmentVariables = %+v", got)
		}
		if got := store.ResolveEnvironmentVariables("ws-env", "missing"); len(got) != 0 {
			t.Errorf("missing envID ResolveEnvironmentVariables = %+v", got)
		}

		// Explicit req.Variables override env vars in Store.Execute.
		var gotHeader string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotHeader = r.Header.Get("X-Val")
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()
		execResp := store.Execute(context.Background(), config.Workspace{ID: "ws-env"}, ExecuteRequest{
			Method:        "GET",
			URL:           srv.URL,
			EnvironmentID: env.ID,
			Headers:       map[string]string{"X-Val": "{{SHORT_KEY}}"},
			Variables:     map[string]string{"SHORT_KEY": "override"},
		}, true)
		if execResp.Error != "" || gotHeader != "override" {
			t.Errorf("Store.Execute override failed: err=%q header=%q", execResp.Error, gotHeader)
		}

		// Helper checks
		if isTemplateOnlyValue("") || isTemplateOnlyValue("plain") || isTemplateOnlyValue("Bearer {{TOK}} extra") {
			t.Error("expected false for non-template-only values")
		}
		if !isTemplateOnlyValue("Bearer {{TOK}}") {
			t.Error("expected true for Bearer {{TOK}}")
		}
		if sanitizeWorkspaceID("") != "" || sanitizeWorkspaceID(".") != "" || sanitizeWorkspaceID("a..b") != "" {
			t.Error("sanitizeWorkspaceID failed traversal checks")
		}
	})

	t.Run("unconfigured store never reads from CWD", func(t *testing.T) {
		cwd := t.TempDir()
		t.Chdir(cwd)

		// Place a workspace JSON file directly in CWD matching wsID.
		seed := `{
  "saved": [{"id":"sr-cwd","name":"Leaked","method":"GET","url":"http://127.0.0.1:9000/cwd"}],
  "history": [{"id":"exec-cwd","method":"GET","url":"http://127.0.0.1:9000/cwd","statusCode":200,"allPassed":true}],
  "environments": [{"id":"env-cwd","name":"cwd-env","variables":{"API_TOKEN":"secret-from-cwd"}}]
}`
		if err := os.WriteFile(filepath.Join(cwd, "ws1.json"), []byte(seed), 0o600); err != nil {
			t.Fatalf("seed ws1.json: %v", err)
		}

		for _, tc := range []struct {
			name  string
			store *Store
		}{
			{"nil", (*Store)(nil)},
			{"zero-value", &Store{}},
			{"whitespace-dir", &Store{dir: "   "}},
			{"new-store-blank", NewStore("   ")},
		} {
			if path, err := tc.store.filePathForWorkspace("ws1"); err == nil || path != "" {
				t.Errorf("%s: filePathForWorkspace(ws1) = (%q, %v), want (\"\", error)", tc.name, path, err)
			}
			if tc.store == nil {
				continue
			}
			if got := tc.store.ListSaved("ws1"); len(got) != 0 {
				t.Errorf("%s: ListSaved leaked CWD data: %+v", tc.name, got)
			}
			if got := tc.store.ListEnvironments("ws1"); len(got) != 0 {
				t.Errorf("%s: ListEnvironments leaked CWD data: %+v", tc.name, got)
			}
			if got := tc.store.ResolveEnvironmentVariables("ws1", "env-cwd"); len(got) != 0 {
				t.Errorf("%s: ResolveEnvironmentVariables leaked CWD data: %+v", tc.name, got)
			}
			st := tc.store.State(config.Workspace{ID: "ws1"}, "")
			if len(st.Saved) != 0 || len(st.History) != 0 || len(st.Environments) != 0 {
				t.Errorf("%s: State leaked CWD data: %+v", tc.name, st)
			}
			if err := tc.store.DeleteSaved("ws1", "sr-cwd"); err == nil || !strings.Contains(err.Error(), "not found") {
				t.Errorf("%s: DeleteSaved err = %v, want not found (without reading CWD)", tc.name, err)
			}
			if err := tc.store.DeleteEnvironment("ws1", "env-cwd"); err == nil || !strings.Contains(err.Error(), "not found") {
				t.Errorf("%s: DeleteEnvironment err = %v, want not found (without reading CWD)", tc.name, err)
			}
			if _, err := tc.store.SaveRequest("ws1", SavedRequest{URL: "http://127.0.0.1"}); err == nil {
				t.Errorf("%s: SaveRequest unexpectedly succeeded", tc.name)
			}
		}
	})
}

func TestExecuteRedirectStripsCustomAndSensitiveHeadersExtra(t *testing.T) {
	var targetHeaders http.Header
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("target"))
	}))
	defer targetSrv.Close()

	crossHostURL := strings.Replace(targetSrv.URL, "127.0.0.1", "localhost", 1) + "/final"
	var sameOriginHeaders http.Header
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cross":
			http.Redirect(w, r, crossHostURL, http.StatusFound)
		case "/same":
			http.Redirect(w, r, "/same-final", http.StatusFound)
		case "/same-final":
			sameOriginHeaders = r.Header.Clone()
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("same"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer redirSrv.Close()

	// Cross-host redirect must strip custom api_key auth header and apistudio-sensitive headers, while keeping benign headers.
	crossResp := Execute(context.Background(), ExecuteRequest{
		Method: "GET",
		URL:    redirSrv.URL + "/cross",
		Headers: map[string]string{
			"X-Webhook-Secret": "whsec-123",
			"X-Custom-Token":   "tok-456",
			"X-Safe-Header":    "keep-me",
		},
		Auth: &APIAuthConfig{
			Type:       "api_key",
			HeaderName: "X-Tenant-Auth",
			Value:      "tenant-secret",
		},
	}, true)
	if crossResp.Error != "" || crossResp.StatusCode != http.StatusOK {
		t.Fatalf("cross-host redirect failed: err=%q status=%d", crossResp.Error, crossResp.StatusCode)
	}
	for _, hdr := range []string{"X-Tenant-Auth", "X-Webhook-Secret", "X-Custom-Token"} {
		if got := targetHeaders.Get(hdr); got != "" {
			t.Errorf("header %q leaked on cross-host redirect: %q", hdr, got)
		}
	}
	if got := targetHeaders.Get("X-Safe-Header"); got != "keep-me" {
		t.Errorf("benign header X-Safe-Header = %q, want keep-me", got)
	}

	// Same-origin redirect must preserve custom api_key and sensitive headers.
	sameResp := Execute(context.Background(), ExecuteRequest{
		Method: "GET",
		URL:    redirSrv.URL + "/same",
		Headers: map[string]string{
			"X-Webhook-Secret": "whsec-123",
			"X-Safe-Header":    "keep-me",
		},
		Auth: &APIAuthConfig{
			Type:       "api_key",
			HeaderName: "X-Tenant-Auth",
			Value:      "tenant-secret",
		},
	}, true)
	if sameResp.Error != "" || sameResp.StatusCode != http.StatusOK {
		t.Fatalf("same-origin redirect failed: err=%q status=%d", sameResp.Error, sameResp.StatusCode)
	}
	if got := sameOriginHeaders.Get("X-Tenant-Auth"); got != "tenant-secret" {
		t.Errorf("same-origin X-Tenant-Auth = %q, want tenant-secret", got)
	}
	if got := sameOriginHeaders.Get("X-Webhook-Secret"); got != "whsec-123" {
		t.Errorf("same-origin X-Webhook-Secret = %q, want whsec-123", got)
	}
	if got := sameOriginHeaders.Get("X-Safe-Header"); got != "keep-me" {
		t.Errorf("same-origin X-Safe-Header = %q, want keep-me", got)
	}
}
