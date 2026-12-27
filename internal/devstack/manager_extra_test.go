package devstack

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func closedLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen ephemeral port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func serverPort(t *testing.T, srvURL string) int {
	t.Helper()
	u, err := url.Parse(srvURL)
	if err != nil {
		t.Fatalf("parse url %q: %v", srvURL, err)
	}
	_, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatalf("split host port %q: %v", u.Host, err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatalf("atoi port %q: %v", portStr, err)
	}
	return port
}

func TestDiscoverServices_EmptyMissingTargetsAndIDCollisions(t *testing.T) {
	// Empty workspace produces empty non-nil slice.
	if got := DiscoverServices(config.Workspace{ID: "ws-empty"}); got == nil || len(got) != 0 {
		t.Fatalf("expected empty non-nil slice for empty workspace, got %#v", got)
	}

	// Non-existent path is skipped cleanly.
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	if got := DiscoverServices(config.Workspace{ID: "ws-miss", Path: missingDir}); len(got) != 0 {
		t.Fatalf("expected 0 services for missing dir, got %+v", got)
	}

	// Root target metadata enriched by layer pointing to ".", blank layer path skipped,
	// and three identical explicit IDs collide through -2 and -3.
	root := t.TempDir()
	writeAgentServicesJSON(t, root, `{
  "mode": "override",
  "services": [
    {"id": "dup", "name": "One", "command": "echo 1"},
    {"id": "dup", "name": "Two", "command": "echo 2"},
    {"id": "dup", "name": "Three", "command": "echo 3"}
  ]
}`)
	ws := config.Workspace{
		ID:   "ws-enrich",
		Name: "Root",
		Path: root,
		Layers: []config.LayerConfig{
			{ID: "", Name: "Blank", Path: "   "},
			{ID: "root-layer", Name: "Enriched Root", Path: ".", Role: "backend"},
		},
	}
	services := DiscoverServices(ws)
	if len(services) != 3 {
		t.Fatalf("expected 3 services, got %d: %+v", len(services), services)
	}
	if services[0].ID != "dup" || services[1].ID != "dup-2" || services[2].ID != "dup-3" {
		t.Errorf("unexpected collision IDs: %s, %s, %s", services[0].ID, services[1].ID, services[2].ID)
	}
	if services[0].LayerID != "root-layer" {
		t.Errorf("expected root target enriched with layerID=root-layer, got %q", services[0].LayerID)
	}

	// buildServiceID and cleanAbsPath edge cases.
	if got := buildServiceID("", "   ", "!!!"); got != "svc-service" {
		t.Errorf("buildServiceID fallback = %q, want svc-service", got)
	}
	if got := cleanAbsPath("   "); got != "" {
		t.Errorf("cleanAbsPath blank = %q, want empty", got)
	}
}

func TestDiscoverServices_RepoBundledEdgeCases(t *testing.T) {
	root := t.TempDir()
	writeAgentServicesJSON(t, root, `{
  "mode": "override",
  "services": [
    {
      "id": "only-id",
      "command": "echo from-id",
      "port": -5,
      "restartPolicy": "invalid-policy",
      "maxRestarts": -3,
      "env": {"ZENIT_OPS_HOME": "~/custom-zenit"}
    },
    {
      "command": "echo from-cmd",
      "port": 70000
    }
  ]
}`)
	services := DiscoverServices(config.Workspace{ID: "ws-repo-edge", Path: root})
	if len(services) != 2 {
		t.Fatalf("expected 2 services, got %d: %+v", len(services), services)
	}
	first := services[0]
	if first.Name != "only-id" || first.Port != 0 || first.RestartPolicy != "" || first.MaxRestarts != 0 {
		t.Errorf("unexpected normalized first spec: %+v", first)
	}
	if first.Env["ZENIT_OPS_HOME"] != "~/custom-zenit" {
		t.Errorf("expected tilde ZENIT_OPS_HOME preserved, got %q", first.Env["ZENIT_OPS_HOME"])
	}
	second := services[1]
	if second.Name != "echo from-cmd" || second.Port != 0 {
		t.Errorf("unexpected normalized second spec: %+v", second)
	}

	// collectMonorepoChildSubdirs ignores files and excluded directory names.
	mono := t.TempDir()
	for _, skip := range []string{".hidden", "node_modules", "vendor", "dist", "build"} {
		if err := os.MkdirAll(filepath.Join(mono, "apps", skip), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mustWriteFile(t, filepath.Join(mono, "apps", "README.md"), "ignore file\n")
	if err := os.MkdirAll(filepath.Join(mono, "apps", "valid-app"), 0o755); err != nil {
		t.Fatal(err)
	}
	gotSubdirs := collectMonorepoChildSubdirs(mono, "apps", "missing-parent")
	wantSubdirs := []string{"apps/valid-app"}
	if !reflect.DeepEqual(gotSubdirs, wantSubdirs) {
		t.Errorf("collectMonorepoChildSubdirs = %v, want %v", gotSubdirs, wantSubdirs)
	}
}

func TestDiscoverServices_NodeFrameworksAndPackageManagers(t *testing.T) {
	root := t.TempDir()

	// Invalid JSON and empty scripts and non-runnable scripts are ignored.
	badDir := filepath.Join(root, "apps", "a-invalid")
	mustWriteFile(t, filepath.Join(badDir, "package.json"), "{invalid")

	emptyScriptsDir := filepath.Join(root, "apps", "b-empty")
	mustWriteFile(t, filepath.Join(emptyScriptsDir, "package.json"), `{"name":"empty","scripts":{}}`)

	buildOnlyDir := filepath.Join(root, "apps", "c-buildonly")
	mustWriteFile(t, filepath.Join(buildOnlyDir, "package.json"), `{"name":"lib","scripts":{"build":"tsc"}}`)

	// Yarn + Nuxt.
	yarnNuxt := filepath.Join(root, "apps", "d-nuxt")
	mustWriteFile(t, filepath.Join(yarnNuxt, "yarn.lock"), "")
	mustWriteFile(t, filepath.Join(yarnNuxt, "package.json"), `{"name":"n","scripts":{"dev":"nuxt dev --port=3111"},"dependencies":{"nuxt":"^3.0.0"}}`)

	// npm lockfile + Astro with -p flag.
	npmAstro := filepath.Join(root, "apps", "e-astro")
	mustWriteFile(t, filepath.Join(npmAstro, "package-lock.json"), "{}")
	mustWriteFile(t, filepath.Join(npmAstro, "package.json"), `{"name":"a","scripts":{"dev":"astro dev -p 4333"},"dependencies":{"astro":"^4.0.0"}}`)

	// Svelte.
	svelteDir := filepath.Join(root, "apps", "f-svelte")
	mustWriteFile(t, filepath.Join(svelteDir, "package.json"), `{"name":"s","scripts":{"dev":"vite dev"},"dependencies":{"svelte":"^5.0.0"}}`)

	// Vue CLI with vue-cli-service serve -> port 8080.
	vueDir := filepath.Join(root, "apps", "g-vue")
	mustWriteFile(t, filepath.Join(vueDir, "package.json"), `{"name":"v","scripts":{"serve":"vue-cli-service serve"},"dependencies":{"vue":"^3.0.0"}}`)

	// React.
	reactDir := filepath.Join(root, "apps", "h-react")
	mustWriteFile(t, filepath.Join(reactDir, "package.json"), `{"name":"r","scripts":{"start":"react-scripts start"},"dependencies":{"react":"^19.0.0"}}`)

	// Node API (Express).
	nodeAPIDir := filepath.Join(root, "apps", "i-api")
	mustWriteFile(t, filepath.Join(nodeAPIDir, "package.json"), `{"name":"api","scripts":{"dev":"node server.js"},"dependencies":{"express":"^5.0.0"}}`)

	// Angular detected via angular.json with serve-only script.
	angServeDir := filepath.Join(root, "apps", "j-angular")
	mustWriteFile(t, filepath.Join(angServeDir, "angular.json"), "{}")
	mustWriteFile(t, filepath.Join(angServeDir, "package.json"), `{"name":"ang","scripts":{"serve":"ng serve --port 4205"}}`)

	// Angular detected via dev script containing ng serve.
	angDevDir := filepath.Join(root, "apps", "k-angular-dev")
	mustWriteFile(t, filepath.Join(angDevDir, "package.json"), `{"name":"angdev","scripts":{"dev":"ng serve"}}`)

	// Generic Node fallback layer with backend role and unnamed package.
	genericBackend := filepath.Join(root, "generic-be")
	mustWriteFile(t, filepath.Join(genericBackend, "package.json"), `{"scripts":{"start":"node index.js"}}`)

	// Generic Node fallback with default frontend role.
	genericFrontend := filepath.Join(root, "generic-fe")
	mustWriteFile(t, filepath.Join(genericFrontend, "package.json"), `{"name":"gen-fe","scripts":{"dev":"node dev.js --port 99999"}}`)

	services := DiscoverServices(config.Workspace{
		ID:   "ws-node",
		Path: root,
		Layers: []config.LayerConfig{
			{ID: "be", Path: genericBackend, Role: "service"},
			{ID: "fe", Path: genericFrontend, Role: ""},
		},
	})

	byEvidence := make(map[string]ServiceSpec, len(services))
	for _, s := range services {
		byEvidence[s.Evidence] = s
	}

	checks := []struct {
		evidence string
		cmd      string
		port     int
		cat      string
	}{
		{"apps/d-nuxt/package.json (Nuxt: dev)", "yarn dev", 3111, "frontend"},
		{"apps/e-astro/package.json (Astro: dev)", "npm run dev", 4333, "frontend"},
		{"apps/f-svelte/package.json (Svelte: dev)", "npm run dev", 5173, "frontend"},
		{"apps/g-vue/package.json (Vue: serve)", "npm run serve", 8080, "frontend"},
		{"apps/h-react/package.json (React: start)", "npm start", 3000, "frontend"},
		{"apps/i-api/package.json (Node API: dev)", "npm run dev", 3000, "backend"},
		{"apps/j-angular/package.json (Angular: serve)", "npm run serve", 4205, "frontend"},
		{"apps/k-angular-dev/package.json (Angular: dev)", "npm run dev", 4200, "frontend"},
	}
	for _, c := range checks {
		got, ok := byEvidence[c.evidence]
		if !ok {
			t.Errorf("missing expected service with evidence %q in %+v", c.evidence, services)
			continue
		}
		if got.Command != c.cmd || got.Port != c.port || got.Category != c.cat {
			t.Errorf("%s -> got cmd=%q port=%d cat=%q, want cmd=%q port=%d cat=%q",
				c.evidence, got.Command, got.Port, got.Category, c.cmd, c.port, c.cat)
		}
	}

	// Verify generic backend/frontend fallback roles and out-of-range port fallback.
	var sawBE, sawFE bool
	for _, s := range services {
		if s.LayerID == "be" {
			sawBE = true
			if s.Category != "backend" || s.Command != "npm start" || s.Name != "Node Dev Server" {
				t.Errorf("unexpected generic backend service: %+v", s)
			}
		}
		if s.LayerID == "fe" {
			sawFE = true
			if s.Category != "frontend" || s.Port != 3000 || s.Name != "Node (gen-fe)" {
				t.Errorf("unexpected generic frontend service: %+v", s)
			}
		}
	}
	if !sawBE || !sawFE {
		t.Errorf("expected both generic fallback layers (be=%v, fe=%v)", sawBE, sawFE)
	}

	// Direct check for buildNodeServiceName with layerName and default branches.
	if got := buildNodeServiceName("Vite", "", "Web", "pkg"); got != "Vite (Web)" {
		t.Errorf("buildNodeServiceName layer = %q", got)
	}
	if got := buildNodeServiceName("Vite", "", "", "pkg"); got != "Vite (pkg)" {
		t.Errorf("buildNodeServiceName pkg = %q", got)
	}
	if got := buildNodeServiceName("Vite", "", "", ""); got != "Vite Dev Server" {
		t.Errorf("buildNodeServiceName default = %q", got)
	}
}

func TestDiscoverServices_GoPythonRustMakeEdgeCases(t *testing.T) {
	root := t.TempDir()

	// Go: cmd/.hidden and cmd/nomain skipped, root main.go used, no module line, no port -> 8080.
	goDir := filepath.Join(root, "go-nomod")
	mustWriteFile(t, filepath.Join(goDir, "go.mod"), "go 1.24.0\n")
	if err := os.MkdirAll(filepath.Join(goDir, "cmd", ".hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(goDir, "cmd", "nomain"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(goDir, "main.go"), "package main\nfunc main() { _ = \":999\" }\n")

	// Go: go.mod only (no cmd/*/main.go and no root main.go) -> nothing discovered.
	goLibDir := filepath.Join(root, "go-lib")
	mustWriteFile(t, filepath.Join(goLibDir, "go.mod"), "module example.com/lib\n")

	// Python: Django with .venv/bin/python, uv.lock, poetry.lock, and plain python3.
	djangoPlain := filepath.Join(root, "django-plain")
	mustWriteFile(t, filepath.Join(djangoPlain, "manage.py"), "#!/usr/bin/env python3\n")

	djangoUV := filepath.Join(root, "django-uv")
	mustWriteFile(t, filepath.Join(djangoUV, "manage.py"), "")
	mustWriteFile(t, filepath.Join(djangoUV, "uv.lock"), "")

	djangoPoetry := filepath.Join(root, "django-poetry")
	mustWriteFile(t, filepath.Join(djangoPoetry, "manage.py"), "")
	mustWriteFile(t, filepath.Join(djangoPoetry, "poetry.lock"), "")

	djangoVenv := filepath.Join(root, "django-venv")
	mustWriteFile(t, filepath.Join(djangoVenv, "manage.py"), "")
	binDir := "bin"
	exeExt := ""
	if runtime.GOOS == "windows" {
		binDir = "Scripts"
		exeExt = ".exe"
	}
	mustWriteFile(t, filepath.Join(djangoVenv, "venv", binDir, "python"+exeExt), "")

	// Python: Flask via requirements.txt + app.py.
	flaskDir := filepath.Join(root, "flask-app")
	mustWriteFile(t, filepath.Join(flaskDir, "requirements.txt"), "Flask==3.0.0\n")
	mustWriteFile(t, filepath.Join(flaskDir, "app.py"), "app = None\n")

	// Python: pyproject.toml without known web framework -> skipped.
	pyLibDir := filepath.Join(root, "py-lib")
	mustWriteFile(t, filepath.Join(pyLibDir, "pyproject.toml"), "[project]\nname='lib'\n")

	// Python: ASGI target variants (src/main.py, app.py, fallback main:app).
	asgiSrc := t.TempDir()
	mustWriteFile(t, filepath.Join(asgiSrc, "src", "main.py"), "")
	if got := detectPythonASGITarget(asgiSrc); got != "src.main:app" {
		t.Errorf("detectPythonASGITarget(src/main.py) = %q", got)
	}
	asgiApp := t.TempDir()
	mustWriteFile(t, filepath.Join(asgiApp, "app.py"), "")
	if got := detectPythonASGITarget(asgiApp); got != "app:app" {
		t.Errorf("detectPythonASGITarget(app.py) = %q", got)
	}
	if got := detectPythonASGITarget(t.TempDir()); got != "main:app" {
		t.Errorf("detectPythonASGITarget(empty) = %q", got)
	}

	// Rust: library crate skipped; [[bin]] without web framework gets port 0.
	rustLib := filepath.Join(root, "rust-lib")
	mustWriteFile(t, filepath.Join(rustLib, "Cargo.toml"), "[package]\nname='rlib'\n")
	rustBin := filepath.Join(root, "rust-bin")
	mustWriteFile(t, filepath.Join(rustBin, "Cargo.toml"), "[package]\nname='rbin'\n[[bin]]\nname='rbin'\n")

	// Make: GNUmakefile with comments/assignments and serve target; Makefile with neither dev nor serve.
	makeServe := filepath.Join(root, "make-serve")
	mustWriteFile(t, filepath.Join(makeServe, "GNUmakefile"), "# comment\nFOO := bar\n\t@echo indent\nserve:\n\t@echo serving\n")
	makeNoTarget := filepath.Join(root, "make-none")
	mustWriteFile(t, filepath.Join(makeNoTarget, "Makefile"), "build:\n\t@echo building\n")

	services := DiscoverServices(config.Workspace{
		ID: "ws-poly",
		Layers: []config.LayerConfig{
			{ID: "go-nomod", Path: goDir},
			{ID: "go-lib", Path: goLibDir},
			{ID: "dj-plain", Path: djangoPlain},
			{ID: "dj-uv", Path: djangoUV},
			{ID: "dj-poetry", Path: djangoPoetry},
			{ID: "dj-venv", Path: djangoVenv},
			{ID: "flask", Path: flaskDir},
			{ID: "py-lib", Path: pyLibDir},
			{ID: "rust-lib", Path: rustLib},
			{ID: "rust-bin", Path: rustBin},
			{ID: "mk-serve", Path: makeServe},
			{ID: "mk-none", Path: makeNoTarget},
		},
	})

	byLayer := make(map[string]ServiceSpec, len(services))
	for _, s := range services {
		byLayer[s.LayerID] = s
	}

	if _, ok := byLayer["go-lib"]; ok {
		t.Errorf("go-lib should not be discovered")
	}
	if _, ok := byLayer["py-lib"]; ok {
		t.Errorf("py-lib should not be discovered")
	}
	if _, ok := byLayer["rust-lib"]; ok {
		t.Errorf("rust-lib should not be discovered")
	}
	if _, ok := byLayer["mk-none"]; ok {
		t.Errorf("mk-none should not be discovered")
	}
	if s := byLayer["go-nomod"]; s.Command != "go run ." || s.Port != 8080 || s.Name != "Go: go-nomod" {
		t.Errorf("unexpected go-nomod: %+v", s)
	}
	if s := byLayer["dj-plain"]; s.Command != "python3 manage.py runserver" || s.Port != 8000 || s.Name != "Django Server" {
		t.Errorf("unexpected dj-plain: %+v", s)
	}
	if s := byLayer["dj-uv"]; s.Command != "uv run python manage.py runserver" {
		t.Errorf("unexpected dj-uv: %+v", s)
	}
	if s := byLayer["dj-poetry"]; s.Command != "poetry run python manage.py runserver" {
		t.Errorf("unexpected dj-poetry: %+v", s)
	}
	wantVenvCmd := filepath.ToSlash(filepath.Join("venv", binDir, "python"+exeExt)) + " manage.py runserver"
	if s := byLayer["dj-venv"]; s.Command != wantVenvCmd {
		t.Errorf("dj-venv command = %q, want %q", s.Command, wantVenvCmd)
	}
	if s := byLayer["flask"]; s.Command != "flask run --reload" || s.Port != 5000 || s.Name != "Flask Server" {
		t.Errorf("unexpected flask: %+v", s)
	}
	if s := byLayer["rust-bin"]; s.Command != "cargo run" || s.Port != 0 || s.HealthURL != "" || s.Name != "Rust: rust-bin" {
		t.Errorf("unexpected rust-bin: %+v", s)
	}
	if s := byLayer["mk-serve"]; s.Command != "make serve" || s.Name != "Make: serve" || !strings.Contains(s.Evidence, "GNUmakefile") {
		t.Errorf("unexpected mk-serve: %+v", s)
	}

	// inferGoPort direct check for module zenit-ops and binary fallback.
	if p := inferGoPort("app", "zenit-ops", ""); p != 3333 {
		t.Errorf("inferGoPort(zenit-ops) = %d, want 3333", p)
	}
	if p := inferGoPort("app", "example.com/app", filepath.Join(t.TempDir(), "missing.go")); p != 8080 {
		t.Errorf("inferGoPort(missing) = %d, want 8080", p)
	}
}

func TestProbePortAndHealthURL_ValidationAndEdgeCases(t *testing.T) {
	// Invalid ports never dial.
	for _, p := range []int{-10, 0, 65536, 99999} {
		if ProbePort(p, 50*time.Millisecond) {
			t.Errorf("ProbePort(%d) = true, want false", p)
		}
	}

	// Closed ephemeral port returns false (including default timeout <= 0).
	closedPort := closedLocalPort(t)
	if ProbePort(closedPort, 0) {
		t.Errorf("ProbePort(closed=%d, 0) = true, want false", closedPort)
	}

	// Open ephemeral listener returns true.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if !ProbePort(ln.Addr().(*net.TCPAddr).Port, 0) {
		t.Errorf("expected open listener port to probe true")
	}

	// Empty/invalid/unsupported HealthURL cases.
	for _, raw := range []string{"", "   ", "://bad-url", "file:///etc/passwd"} {
		if ok, _ := ProbeHealthURL(nil, raw); ok {
			t.Errorf("ProbeHealthURL(nil, %q) = true, want false", raw)
		}
	}

	// Local test server returning healthy (200, 302 without Location) and unhealthy (404, 500).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			w.WriteHeader(http.StatusFound)
		case "/notfound":
			w.WriteHeader(http.StatusNotFound)
		case "/error":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	// nil context applies internal default deadline.
	if ok, _ := ProbeHealthURL(nil, srv.URL+"/ok"); !ok {
		t.Errorf("expected /ok to be healthy with nil ctx")
	}
	if ok, _ := ProbeHealthURL(context.Background(), srv.URL+"/redirect"); !ok {
		t.Errorf("expected 302 without Location to be healthy")
	}
	if ok, _ := ProbeHealthURL(context.Background(), srv.URL+"/notfound"); ok {
		t.Errorf("expected 404 to be unhealthy")
	}
	if ok, _ := ProbeHealthURL(context.Background(), srv.URL+"/error"); ok {
		t.Errorf("expected 500 to be unhealthy")
	}
	if ok, _ := ProbeHealthURL(context.Background(), fmt.Sprintf("http://127.0.0.1:%d/health", closedPort)); ok {
		t.Errorf("expected unreachable closed port to be unhealthy")
	}
}

func TestCustomServiceValidationPersistenceAndEdgeCases(t *testing.T) {
	wsDir := t.TempDir()
	ws := config.Workspace{ID: "ws/special:id", Name: "Custom", Path: wsDir}

	// In-memory manager (empty dataDir).
	memMgr := NewManager("", nil)
	rtMem, err := memMgr.SaveCustomService(ws, CreateServiceRequest{
		Name:       "Worker",
		Command:    "echo ok",
		WorkingDir: "sub",
	})
	if err != nil {
		t.Fatalf("in-memory SaveCustomService: %v", err)
	}
	if rtMem.Spec.Category != "custom" {
		t.Errorf("expected default category=custom, got %q", rtMem.Spec.Category)
	}
	wantSub := cleanAbsPath(filepath.Join(wsDir, "sub"))
	if rtMem.Spec.WorkingDir != wantSub {
		t.Errorf("expected relative workingDir resolved to %q, got %q", wantSub, rtMem.Spec.WorkingDir)
	}

	// Validation failures.
	badReqs := []CreateServiceRequest{
		{Name: "A", Command: "echo", Port: -1},
		{Name: "A", Command: "echo", Port: 65536},
		{Name: "A", Command: "echo", RestartPolicy: "sometimes"},
		{Name: "A", Command: "echo", MaxRestarts: -1},
	}
	for _, req := range badReqs {
		if _, err := memMgr.SaveCustomService(ws, req); err == nil {
			t.Errorf("expected validation error for %+v", req)
		}
	}

	// Auto-generated ID collisions: base, -2, -3.
	r2, err := memMgr.SaveCustomService(ws, CreateServiceRequest{Name: "Worker", Command: "echo 2"})
	if err != nil {
		t.Fatal(err)
	}
	r3, err := memMgr.SaveCustomService(ws, CreateServiceRequest{Name: "Worker", Command: "echo 3"})
	if err != nil {
		t.Fatal(err)
	}
	if r2.Spec.ID != rtMem.Spec.ID+"-2" || r3.Spec.ID != rtMem.Spec.ID+"-3" {
		t.Errorf("unexpected colliding IDs: %q, %q, %q", rtMem.Spec.ID, r2.Spec.ID, r3.Spec.ID)
	}

	// mergedSpecs sorts remaining custom services by Name then ID.
	if _, err := memMgr.SaveCustomService(ws, CreateServiceRequest{ID: "z-svc", Name: "Alpha", Command: "echo a"}); err != nil {
		t.Fatal(err)
	}
	if _, err := memMgr.SaveCustomService(ws, CreateServiceRequest{ID: "a-svc", Name: "Alpha", Command: "echo a"}); err != nil {
		t.Fatal(err)
	}
	merged := memMgr.mergedSpecs(ws)
	if merged[0].ID != "a-svc" || merged[1].ID != "z-svc" {
		t.Errorf("expected Alpha services sorted by ID, got %s, %s", merged[0].ID, merged[1].ID)
	}

	// Update spec on an existing entry in m.services.
	memMgr.mu.Lock()
	memMgr.services[serviceKey{wsID: ws.ID, serviceID: "a-svc"}] = &managedService{spec: ServiceSpec{ID: "a-svc", Name: "Old"}}
	memMgr.mu.Unlock()
	if _, err := memMgr.SaveCustomService(ws, CreateServiceRequest{ID: "a-svc", Name: "Alpha New", Command: "echo new"}); err != nil {
		t.Fatal(err)
	}
	memMgr.mu.RLock()
	updatedName := memMgr.services[serviceKey{wsID: ws.ID, serviceID: "a-svc"}].spec.Name
	memMgr.mu.RUnlock()
	if updatedName != "Alpha New" {
		t.Errorf("expected managedService spec updated to Alpha New, got %q", updatedName)
	}

	// DeleteCustomService error paths and partial deletion.
	if err := memMgr.DeleteCustomService(ws, "   "); err == nil {
		t.Errorf("expected error for blank serviceID")
	}
	if err := memMgr.DeleteCustomService(ws, "nonexistent"); err == nil {
		t.Errorf("expected error for nonexistent serviceID")
	}
	if err := memMgr.DeleteCustomService(ws, "z-svc"); err != nil {
		t.Fatalf("delete z-svc: %v", err)
	}

	// Corrupted JSON and JSON null load cleanly as empty slices.
	dataDir := t.TempDir()
	wsBad := config.Workspace{ID: "ws-bad", Path: wsDir}
	mustWriteFile(t, filepath.Join(dataDir, "devstack", "ws-bad.json"), "{broken")
	if got := NewManager(dataDir, nil).Snapshot(wsBad).Services; len(got) != 0 {
		t.Errorf("expected 0 services for corrupt JSON, got %+v", got)
	}
	mustWriteFile(t, filepath.Join(dataDir, "devstack", "ws-bad.json"), "null")
	if got := NewManager(dataDir, nil).Snapshot(wsBad).Services; len(got) != 0 {
		t.Errorf("expected 0 services for null JSON, got %+v", got)
	}

	// Persist error when dataDir is a regular file.
	fileAsDataDir := filepath.Join(t.TempDir(), "not-a-dir")
	mustWriteFile(t, fileAsDataDir, "block")
	errMgr := NewManager(fileAsDataDir, nil)
	if _, err := errMgr.SaveCustomService(wsBad, CreateServiceRequest{Name: "Fail", Command: "echo"}); err == nil {
		t.Errorf("expected persist error when dataDir is a file")
	}

	// Persist error on DeleteCustomService when custom file dir becomes unwritable/replaced.
	delDir := t.TempDir()
	delMgr := NewManager(delDir, nil)
	if _, err := delMgr.SaveCustomService(wsBad, CreateServiceRequest{ID: "svc-del", Name: "Del", Command: "echo"}); err != nil {
		t.Fatal(err)
	}
	delMgr.mu.Lock()
	delMgr.dataDir = fileAsDataDir
	delMgr.mu.Unlock()
	if err := delMgr.DeleteCustomService(wsBad, "svc-del"); err == nil {
		t.Errorf("expected persist error on DeleteCustomService")
	}

	// Utility edge cases.
	if got := sanitizeWorkspaceID("  "); got != "default" {
		t.Errorf("sanitizeWorkspaceID blank = %q, want default", got)
	}
	if got := sanitizeWorkspaceID("a/b:c d"); got != "a_b_c_d" {
		t.Errorf("sanitizeWorkspaceID unsafe = %q, want a_b_c_d", got)
	}
	if got := cleanStringSlice([]string{"  ", ""}); got != nil {
		t.Errorf("cleanStringSlice blank = %v, want nil", got)
	}
	if got := truncateText("  hello  ", 0); got != "hello" {
		t.Errorf("truncateText maxLen=0 = %q, want hello", got)
	}
}

func TestManagerLifecycle_EdgeCasesRestartFailureStopAllAndForceKill(t *testing.T) {
	// Direct proc helper nil/invalid guards.
	if err := terminateProcGroup(nil); err != nil {
		t.Errorf("terminateProcGroup(nil) = %v", err)
	}
	if err := terminateProcGroup(&exec.Cmd{}); err != nil {
		t.Errorf("terminateProcGroup(empty) = %v", err)
	}
	if err := killProcGroup(nil); err != nil {
		t.Errorf("killProcGroup(nil) = %v", err)
	}
	if err := killProcGroup(&exec.Cmd{}); err != nil {
		t.Errorf("killProcGroup(empty) = %v", err)
	}
	if isProcessAlive(0) || isProcessAlive(-1) {
		t.Errorf("expected non-positive PIDs to report not alive")
	}

	// Backoff edge cases (defaults, max < base, attempt <= 0, cap).
	defMgr := NewManager("", nil)
	if d := defMgr.computeRestartBackoff(0); d != defaultRestartBaseDelay {
		t.Errorf("default backoff(0) = %v, want %v", d, defaultRestartBaseDelay)
	}
	if d := defMgr.computeRestartBackoff(20); d != defaultRestartMaxDelay {
		t.Errorf("default backoff(20) = %v, want %v", d, defaultRestartMaxDelay)
	}
	clampMgr := NewManager("", nil)
	clampMgr.restartBaseDelay = 200 * time.Millisecond
	clampMgr.restartMaxDelay = 50 * time.Millisecond
	if d := clampMgr.computeRestartBackoff(3); d != 200*time.Millisecond {
		t.Errorf("clamped backoff(3) = %v, want 200ms", d)
	}

	// Start/Stop edge cases without spawning processes.
	wsDir := t.TempDir()
	ws1 := config.Workspace{ID: "ws-life-1", Path: wsDir}
	ws2 := config.Workspace{ID: "ws-life-2", Path: wsDir}
	mgr := NewManager(t.TempDir(), nil)
	defer mgr.StopAllGlobal()

	if _, err := mgr.Start(ws1, "missing"); err == nil {
		t.Errorf("expected error starting missing service")
	}
	stoppedUnknown, err := mgr.Stop(ws1.ID, "missing")
	if err != nil || stoppedUnknown.Status != "stopped" {
		t.Errorf("Stop missing = %+v, err=%v", stoppedUnknown, err)
	}
	mgr.mu.Lock()
	mgr.services[serviceKey{wsID: ws1.ID, serviceID: "nil-cmd"}] = &managedService{
		spec:   ServiceSpec{ID: "nil-cmd", WorkspaceID: ws1.ID},
		status: "starting",
	}
	mgr.mu.Unlock()
	stoppedNilCmd, err := mgr.Stop(ws1.ID, "nil-cmd")
	if err != nil || stoppedNilCmd.Status != "stopped" {
		t.Errorf("Stop nil cmd = %+v, err=%v", stoppedNilCmd, err)
	}

	if _, err := mgr.SaveCustomService(ws1, CreateServiceRequest{
		ID:         "svc-bad-dir",
		Name:       "Bad Dir",
		Command:    "echo hi",
		WorkingDir: filepath.Join(wsDir, "nope"),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Start(ws1, "svc-bad-dir"); err == nil {
		t.Errorf("expected error starting service with missing workingDir")
	}

	if runtime.GOOS == "windows" {
		t.Skip("shell test scripts use POSIX sh")
	}

	// Port sorting and unhealthy active service in Snapshot.
	unhealthySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer unhealthySrv.Close()
	unhealthyPort := serverPort(t, unhealthySrv.URL)

	_, err = mgr.SaveCustomService(ws1, CreateServiceRequest{
		ID:        "svc-b-port",
		Name:      "B",
		Command:   "sleep 20",
		Port:      unhealthyPort,
		HealthURL: unhealthySrv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = mgr.SaveCustomService(ws1, CreateServiceRequest{
		ID:      "svc-a-port",
		Name:    "A",
		Command: "sleep 20",
		Port:    unhealthyPort,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = mgr.SaveCustomService(ws2, CreateServiceRequest{
		ID:      "svc-ws2",
		Name:    "WS2",
		Command: "sleep 20",
	})
	if err != nil {
		t.Fatal(err)
	}

	rt1, err := mgr.Start(ws1, "svc-b-port")
	if err != nil {
		t.Fatal(err)
	}
	// Starting an already-running service returns existing runtime with same PID.
	rt1Again, err := mgr.Start(ws1, "svc-b-port")
	if err != nil || rt1Again.PID != rt1.PID {
		t.Errorf("expected idempotent Start PID %d, got %+v (err=%v)", rt1.PID, rt1Again, err)
	}
	if _, err := mgr.Start(ws2, "svc-ws2"); err != nil {
		t.Fatal(err)
	}

	snap1 := mgr.Snapshot(ws1)
	if len(snap1.Ports) != 2 || snap1.Ports[0].ServiceID != "svc-a-port" || snap1.Ports[1].ServiceID != "svc-b-port" {
		t.Errorf("expected ports sorted by ServiceID when Port ties, got %+v", snap1.Ports)
	}
	for _, rt := range snap1.Services {
		if rt.Spec.ID == "svc-b-port" && (rt.Status != "running" || rt.HealthOK) {
			t.Errorf("expected unhealthy active service to remain running, got %+v", rt)
		}
	}

	// StopAll stops only ws1; ws2 remains running.
	snapAfterStopAll := mgr.StopAll(ws1)
	if snapAfterStopAll.RunningCount != 0 {
		t.Errorf("expected ws1 RunningCount=0 after StopAll, got %d", snapAfterStopAll.RunningCount)
	}
	if snap2 := mgr.Snapshot(ws2); snap2.RunningCount != 1 {
		t.Errorf("expected ws2 to stay running after StopAll(ws1), got %d", snap2.RunningCount)
	}

	// restartPolicy="never" transitions to crashed on non-zero exit and stopped on clean exit.
	_, err = mgr.SaveCustomService(ws1, CreateServiceRequest{
		ID:            "svc-never-fail",
		Name:          "Never Fail",
		Command:       "exit 2",
		RestartPolicy: "never",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Start(ws1, "svc-never-fail"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		var status string
		for _, rt := range mgr.Snapshot(ws1).Services {
			if rt.Spec.ID == "svc-never-fail" {
				status = rt.Status
			}
		}
		if status == "crashed" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	for _, rt := range mgr.Snapshot(ws1).Services {
		if rt.Spec.ID == "svc-never-fail" && (rt.Status != "crashed" || rt.ExitCode != 2) {
			t.Errorf("expected never-fail crashed exitCode=2, got %+v", rt)
		}
	}

	// scheduleRestart fails cleanly when WorkingDir is removed before restart fires.
	rMgr := NewManager(t.TempDir(), nil)
	rMgr.restartBaseDelay = 80 * time.Millisecond
	rMgr.restartMaxDelay = 80 * time.Millisecond
	rMgr.restartResetWindow = 1 * time.Millisecond
	defer rMgr.StopAllGlobal()

	vanishDir := filepath.Join(t.TempDir(), "vanish")
	if err := os.MkdirAll(vanishDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wsVanish := config.Workspace{ID: "ws-vanish", Path: vanishDir}
	if _, err := rMgr.SaveCustomService(wsVanish, CreateServiceRequest{
		ID:            "svc-vanish",
		Name:          "Vanish",
		Command:       "exit 1",
		WorkingDir:    vanishDir,
		RestartPolicy: "on-failure",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := rMgr.Start(wsVanish, "svc-vanish"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(25 * time.Millisecond)
	_ = os.RemoveAll(vanishDir)
	deadline = time.Now().Add(2 * time.Second)
	var vanishedRT ServiceRuntime
	for time.Now().Before(deadline) {
		for _, rt := range rMgr.Snapshot(wsVanish).Services {
			if rt.Spec.ID == "svc-vanish" {
				vanishedRT = rt
			}
		}
		if vanishedRT.Status == "crashed" && strings.Contains(vanishedRT.LastError, "does not exist") {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if vanishedRT.Status != "crashed" || !strings.Contains(vanishedRT.LastError, "does not exist") {
		t.Errorf("expected scheduleRestart launch failure to mark crashed, got %+v", vanishedRT)
	}

	// scheduleRestart with stale generation is a no-op.
	staleSvc := &managedService{gen: 5, status: "stopped"}
	rMgr.scheduleRestart(context.Background(), ws1, ServiceSpec{ID: "stale"}, staleSvc, 4, 1*time.Millisecond, 1)
	if staleSvc.status != "stopped" {
		t.Errorf("expected stale scheduleRestart to no-op, got status=%q", staleSvc.status)
	}

	// Start cancels an existing pending restart timer and resets restartCount.
	cancelMgr := NewManager(t.TempDir(), nil)
	defer cancelMgr.StopAllGlobal()
	if _, err := cancelMgr.SaveCustomService(ws1, CreateServiceRequest{
		ID:      "svc-restart-cancel",
		Name:    "RestartCancel",
		Command: "sleep 10",
	}); err != nil {
		t.Fatal(err)
	}
	cancelled := false
	cancelMgr.mu.Lock()
	cancelMgr.services[serviceKey{wsID: ws1.ID, serviceID: "svc-restart-cancel"}] = &managedService{
		spec:         ServiceSpec{ID: "svc-restart-cancel", WorkspaceID: ws1.ID},
		status:       "starting",
		restartCount: 3,
		restartCancel: func() {
			cancelled = true
		},
	}
	cancelMgr.mu.Unlock()
	rtCancelled, err := cancelMgr.Start(ws1, "svc-restart-cancel")
	if err != nil {
		t.Fatal(err)
	}
	if !cancelled || rtCancelled.RestartCount != 0 {
		t.Errorf("expected Start to cancel pending restart and reset count, cancelled=%v count=%d", cancelled, rtCancelled.RestartCount)
	}

	// Stop escalates to SIGKILL when a process traps SIGTERM.
	trapMgr := NewManager(t.TempDir(), nil)
	defer trapMgr.StopAllGlobal()
	if _, err := trapMgr.SaveCustomService(ws1, CreateServiceRequest{
		ID:      "svc-trap",
		Name:    "TrapTerm",
		Command: `trap "" TERM; while true; do sleep 1; done`,
	}); err != nil {
		t.Fatal(err)
	}
	trapRT, err := trapMgr.Start(ws1, "svc-trap")
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	stoppedTrap, err := trapMgr.Stop(ws1.ID, "svc-trap")
	if err != nil || stoppedTrap.Status != "stopped" {
		t.Fatalf("expected trap service stopped via SIGKILL, got %+v err=%v", stoppedTrap, err)
	}
	if isProcessAlive(trapRT.PID) {
		t.Errorf("expected SIGTERM-trapping PID %d to be killed", trapRT.PID)
	}
}

func TestTopoSortWaitReadyLogsAndDotEnvEdgeCases(t *testing.T) {
	// topoSortSpecs edge cases: empty, blank/unknown/self/duplicate dependencies.
	if ordered, deps := topoSortSpecs(nil); ordered != nil || len(deps) != 0 {
		t.Errorf("topoSortSpecs(nil) = %v, %v", ordered, deps)
	}
	ordered, hasDeps := topoSortSpecs([]ServiceSpec{
		{ID: "a", Name: "A", DependsOn: []string{"", "unknown", "a", "b", "b"}},
		{ID: "b", Name: "B"},
	})
	if len(ordered) != 2 || ordered[0].ID != "b" || ordered[1].ID != "a" || !hasDeps["b"] {
		t.Errorf("unexpected topoSortSpecs result: %+v, hasDeps=%v", ordered, hasDeps)
	}

	// waitForServiceReady branches.
	waitForServiceReady(ServiceSpec{Port: 1}, 0)
	waitForServiceReady(ServiceSpec{}, 50*time.Millisecond)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	waitForServiceReady(ServiceSpec{HealthURL: srv.URL}, 250*time.Millisecond)
	waitForServiceReady(ServiceSpec{Port: serverPort(t, srv.URL)}, 250*time.Millisecond)

	// Logs, RecentErrorLogs, appendLogLocked buffer shrinking, and buildRuntimeLocked.
	mgr := NewManager("", nil)
	svc := &managedService{spec: ServiceSpec{ID: "s1", WorkspaceID: "ws"}}
	now := time.Now().UTC()
	svc.startedAt = &now
	svc.stoppedAt = &now
	rt := buildRuntimeLocked(svc.spec, svc)
	if rt.Status != "stopped" || rt.StartedAt == nil || rt.StoppedAt == nil {
		t.Errorf("unexpected buildRuntimeLocked output: %+v", rt)
	}

	// Append > maxLogLines*2 to exercise cap-shrinking branch.
	for i := 0; i < maxLogLines*2+200; i++ {
		level := "info"
		if i == 1100 {
			level = "warn"
		} else if i == 1150 {
			level = "error"
		}
		appendLogLocked(svc, LogLine{Text: fmt.Sprintf("line %d", i), Level: level})
	}
	mgr.mu.Lock()
	mgr.services[serviceKey{wsID: "ws", serviceID: "s1"}] = svc
	mgr.mu.Unlock()

	if all := mgr.Logs("ws", "s1", 0); len(all) != maxLogLines {
		t.Errorf("Logs limit=0 len=%d, want %d", len(all), maxLogLines)
	}
	if tail := mgr.Logs("ws", "s1", 5); len(tail) != 5 {
		t.Errorf("Logs limit=5 len=%d, want 5", len(tail))
	}
	if errs := mgr.RecentErrorLogs("ws", "s1", 0); len(errs) != 50 {
		t.Errorf("RecentErrorLogs limit=0 len=%d, want 50", len(errs))
	}
	if one := mgr.RecentErrorLogs("ws", "s1", 1); len(one) != 1 {
		t.Errorf("RecentErrorLogs limit=1 len=%d, want 1", len(one))
	}
	// Small limit with 1 error and 1 warn preserves both plus tail.
	focused := mgr.RecentErrorLogs("ws", "s1", 4)
	hasWarn, hasErr := false, false
	for _, l := range focused {
		if l.Level == "warn" {
			hasWarn = true
		}
		if l.Level == "error" {
			hasErr = true
		}
	}
	if !hasWarn || !hasErr {
		t.Errorf("expected both warn and error preserved in focused logs: %+v", focused)
	}

	// RecentErrorLogs when len(all) <= limit.
	smallSvc := &managedService{logs: []LogLine{{Text: "only", Level: "info"}}}
	mgr.mu.Lock()
	mgr.services[serviceKey{wsID: "ws", serviceID: "small"}] = smallSvc
	mgr.mu.Unlock()
	if got := mgr.RecentErrorLogs("ws", "small", 10); len(got) != 1 {
		t.Errorf("expected 1 line for small service, got %+v", got)
	}

	// parseDotEnvFile comprehensive cases + buildCommandEnv blank key skipping.
	if got := parseDotEnvFile(filepath.Join(t.TempDir(), "missing.env")); got != nil {
		t.Errorf("expected nil for missing .env, got %+v", got)
	}
	emptyEnv := filepath.Join(t.TempDir(), ".env")
	mustWriteFile(t, emptyEnv, "")
	if got := parseDotEnvFile(emptyEnv); got != nil {
		t.Errorf("expected nil for empty .env, got %+v", got)
	}

	envDir := t.TempDir()
	mustWriteFile(t, filepath.Join(envDir, ".env"), strings.Join([]string{
		"# comment",
		"",
		"NO_EQUALS",
		"1INVALID=bad",
		"export EXPORTED=yes",
		"EMPTY=",
		`ESCAPED="a\nb\rc\td\"\\e\x"`,
		"SINGLE='literal\\nvalue'",
		"INLINE=abc # trailing comment",
		"HASH_NO_SPACE=#ff00aa",
		`UNCLOSED="open line 1`,
	}, "\n"))

	envMap := make(map[string]string)
	for _, kv := range buildCommandEnv(envDir, envDir, map[string]string{"   ": "ignored", "ADDED": "1"}) {
		idx := strings.IndexByte(kv, '=')
		if idx > 0 {
			envMap[kv[:idx]] = kv[idx+1:]
		}
	}
	wantEnv := map[string]string{
		"EXPORTED":      "yes",
		"EMPTY":         "",
		"ESCAPED":       "a\nb\rc\td\"\\e\\x",
		"SINGLE":        `literal\nvalue`,
		"INLINE":        "abc",
		"HASH_NO_SPACE": "#ff00aa",
		"UNCLOSED":      "open line 1",
		"ADDED":         "1",
	}
	for k, w := range wantEnv {
		if got := envMap[k]; got != w {
			t.Errorf("env[%q] = %q, want %q", k, got, w)
		}
	}
	if _, exists := envMap["   "]; exists {
		t.Errorf("blank key should not be added to command env")
	}
}
