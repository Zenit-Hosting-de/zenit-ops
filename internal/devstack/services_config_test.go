package devstack

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func writeRepoFixture(t *testing.T, root string) {
	t.Helper()

	// Go module resembling zenit-ops (heuristic would detect port 3333!)
	cmdDir := filepath.Join(root, "cmd", "zenit-ops")
	if err := os.MkdirAll(cmdDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(root, "go.mod"), "module github.com/Zenit-Hosting-de/zenit-ops\n\ngo 1.24.0\n")
	mustWriteFile(t, filepath.Join(cmdDir, "main.go"), "package main\nfunc main() {}\n")

	// Angular frontend in webui/ (heuristic would detect port 4200!)
	webuiDir := filepath.Join(root, "webui")
	if err := os.MkdirAll(webuiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(webuiDir, "package.json"), `{
  "name": "zenit-webui",
  "scripts": {
    "start": "ng serve"
  },
  "dependencies": {
    "@angular/core": "^19.0.0"
  }
}`)
}

func writeAgentServicesJSON(t *testing.T, dir, content string) {
	t.Helper()
	agentDir := filepath.Join(dir, ".agent")
	if err := os.MkdirAll(agentDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(agentDir, "services.json"), content)
}

func TestDiscoverServices_RepoBundledOverrideModesAndPathResolution(t *testing.T) {
	absCustomHome := filepath.Join(t.TempDir(), "abs-zenit-home")

	cases := []struct {
		name     string
		modeJSON string
	}{
		{name: "default_omitted_mode_overrides", modeJSON: ""},
		{name: "explicit_override_mode", modeJSON: `"mode": "override",`},
		{name: "override_boolean_shorthand", modeJSON: `"override": true,`},
		{name: "override_boolean_precedes_merge_mode", modeJSON: `"mode": "merge", "override": true,`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeRepoFixture(t, root)

			// Separate layer without .agent/services.json should still be discovered.
			pyDir := filepath.Join(root, "ml-service")
			if err := os.MkdirAll(pyDir, 0o755); err != nil {
				t.Fatal(err)
			}
			mustWriteFile(t, filepath.Join(pyDir, "pyproject.toml"), "[project]\ndependencies = [\"fastapi\", \"uvicorn\"]\n")
			mustWriteFile(t, filepath.Join(pyDir, "main.py"), "app = None\n")

			writeAgentServicesJSON(t, root, `{
  `+tc.modeJSON+`
  "services": [
    {
      "id": "zenit-dev-backend",
      "name": "Zenit Ops Dev Backend",
      "category": "backend",
      "command": "go run ./cmd/zenit-ops --port 3334",
      "workingDir": "",
      "port": 3334,
      "healthUrl": "http://127.0.0.1:3334/healthz",
      "env": {
        "ZENIT_OPS_HOME": ".zenit-dev-home",
        "ZENIT_DEV_MODE": "1"
      },
      "restartPolicy": "on-failure",
      "maxRestarts": 3
    },
    {
      "id": "zenit-dev-frontend",
      "name": "Zenit Ops Dev Frontend",
      "category": "frontend",
      "command": "npm run start -- --port 4201",
      "workingDir": "webui",
      "port": 4201,
      "healthUrl": "http://127.0.0.1:4201",
      "env": {
        "ZENIT_OPS_HOME": "./.zenit-dev-home",
        "ABS_CHECK": "ok"
      },
      "dependsOn": ["zenit-dev-backend", "zenit-dev-backend"],
      "disabled": true
    },
    {
      "id": "zenit-abs-worker",
      "name": "Abs Worker",
      "category": "worker",
      "command": "go run ./cmd/worker",
      "workingDir": ".",
      "env": {
        "ZENIT_OPS_HOME": "`+filepath.ToSlash(absCustomHome)+`"
      }
    }
  ]
}`)

			ws := config.Workspace{
				ID:   "ws-zenit",
				Name: "Zenit Ops",
				Path: root,
				Layers: []config.LayerConfig{
					// Layer pointing to webui/ already covered by root override services.json
					{ID: "webui-layer", Name: "WebUI", Path: "webui", Role: "frontend"},
					// Unrelated layer should still be discovered normally
					{ID: "ml-layer", Name: "ML", Path: "ml-service", Role: "backend"},
				},
			}

			services := DiscoverServices(ws)
			if len(services) != 4 {
				t.Fatalf("expected 4 services (3 repo-bundled + 1 separate ml layer), got %d: %+v", len(services), services)
			}

			byID := make(map[string]ServiceSpec, len(services))
			for _, s := range services {
				byID[s.ID] = s
				if s.Port == 3333 {
					t.Errorf("heuristic port 3333 service leaked despite override: %+v", s)
				}
				if s.Port == 4200 {
					t.Errorf("heuristic port 4200 Angular service leaked despite override: %+v", s)
				}
			}

			backend, ok := byID["zenit-dev-backend"]
			if !ok {
				t.Fatalf("expected exact explicit ID zenit-dev-backend in %+v", services)
			}
			expectedHome := cleanAbsPath(filepath.Join(root, ".zenit-dev-home"))
			if backend.WorkingDir != cleanAbsPath(root) {
				t.Errorf("backend.WorkingDir = %q, want %q", backend.WorkingDir, cleanAbsPath(root))
			}
			if backend.Env["ZENIT_OPS_HOME"] != expectedHome {
				t.Errorf("backend ZENIT_OPS_HOME = %q, want %q", backend.Env["ZENIT_OPS_HOME"], expectedHome)
			}
			if backend.Env["ZENIT_DEV_MODE"] != "1" {
				t.Errorf("backend ZENIT_DEV_MODE = %q, want 1", backend.Env["ZENIT_DEV_MODE"])
			}
			if backend.Name != "Zenit Ops Dev Backend" || backend.Category != "backend" || backend.Port != 3334 ||
				backend.HealthURL != "http://127.0.0.1:3334/healthz" || backend.RestartPolicy != "on-failure" ||
				backend.MaxRestarts != 3 || backend.Evidence != ".agent/services.json" || !backend.AutoDiscovered ||
				backend.WorkspaceID != ws.ID {
				t.Errorf("unexpected backend spec: %+v", backend)
			}

			frontend, ok := byID["zenit-dev-frontend"]
			if !ok {
				t.Fatalf("expected exact explicit ID zenit-dev-frontend in %+v", services)
			}
			expectedWebuiDir := cleanAbsPath(filepath.Join(root, "webui"))
			if frontend.WorkingDir != expectedWebuiDir {
				t.Errorf("frontend.WorkingDir = %q, want %q", frontend.WorkingDir, expectedWebuiDir)
			}
			if frontend.Env["ZENIT_OPS_HOME"] != expectedHome {
				t.Errorf("frontend relative ZENIT_OPS_HOME should resolve against repo root %q, got %q", expectedHome, frontend.Env["ZENIT_OPS_HOME"])
			}
			if !reflect.DeepEqual(frontend.DependsOn, []string{"zenit-dev-backend"}) {
				t.Errorf("frontend.DependsOn = %v, want [zenit-dev-backend]", frontend.DependsOn)
			}
			if !frontend.Disabled {
				t.Errorf("expected frontend.Disabled = true")
			}
			if frontend.Evidence != ".agent/services.json" {
				t.Errorf("frontend.Evidence = %q, want .agent/services.json", frontend.Evidence)
			}

			absWorker, ok := byID["zenit-abs-worker"]
			if !ok {
				t.Fatalf("expected zenit-abs-worker in %+v", services)
			}
			if absWorker.Env["ZENIT_OPS_HOME"] != filepath.ToSlash(absCustomHome) {
				t.Errorf("absolute ZENIT_OPS_HOME should remain untouched, got %q", absWorker.Env["ZENIT_OPS_HOME"])
			}

			if _, ok := byID["svc-ml-layer-fastapi"]; !ok {
				t.Errorf("expected separate ml-layer service to still be discovered, got IDs: %+v", byID)
			}
		})
	}
}

func TestDiscoverServices_RepoBundledMergeMode(t *testing.T) {
	root := t.TempDir()
	writeRepoFixture(t, root)

	// Merge mode: defines one extra worker + one service matching Go's exact workDir+cmd (should dedupe heuristic).
	writeAgentServicesJSON(t, root, `{
  "mode": "MERGE",
  "services": [
    {
      "id": "zenit-worker",
      "name": "Queue Worker",
      "category": "worker",
      "command": "go run ./cmd/worker",
      "port": 9091,
      "env": {
        "ZENIT_OPS_HOME": ".zenit-worker-home"
      }
    },
    {
      "id": "zenit-api-custom",
      "name": "Zenit API (Bundled)",
      "category": "backend",
      "command": "go run ./cmd/zenit-ops",
      "port": 3334
    }
  ]
}`)

	ws := config.Workspace{
		ID:   "ws-merge",
		Name: "Merge Repo",
		Path: root,
	}

	services := DiscoverServices(ws)
	if len(services) != 3 {
		t.Fatalf("expected 3 services (2 repo-bundled + 1 auto-discovered Angular, with Go cmd deduped), got %d: %+v", len(services), services)
	}

	byID := make(map[string]ServiceSpec, len(services))
	for _, s := range services {
		byID[s.ID] = s
	}

	if worker, ok := byID["zenit-worker"]; !ok || worker.Evidence != ".agent/services.json" {
		t.Fatalf("expected zenit-worker from .agent/services.json, got %+v", byID)
	}
	if api, ok := byID["zenit-api-custom"]; !ok || api.Port != 3334 || api.Evidence != ".agent/services.json" {
		t.Fatalf("expected bundled zenit-api-custom to take precedence over Go heuristic, got %+v", byID)
	}
	if ang, ok := byID["svc-webui-angular"]; !ok || ang.Port != 4200 {
		t.Fatalf("expected auto-discovered Angular service in merge mode, got %+v", byID)
	}
}

func TestDiscoverServices_RepoBundledIDSanitizationLayerIDAndSameCommandDifferentEnv(t *testing.T) {
	root := t.TempDir()
	layerDir := filepath.Join(root, "backend-layer")
	if err := os.MkdirAll(layerDir, 0o755); err != nil {
		t.Fatal(err)
	}

	writeAgentServicesJSON(t, layerDir, `{
  "mode": "override",
  "services": [
    {
      "id": "clean-explicit_id-1",
      "name": "Primary Instance",
      "category": "backend",
      "command": "go run ./cmd/server",
      "port": 8081,
      "env": {"PORT": "8081"}
    },
    {
      "id": "clean-explicit_id-1",
      "name": "Duplicate Explicit ID",
      "category": "backend",
      "command": "go run ./cmd/server",
      "port": 8082,
      "env": {"PORT": "8082"}
    },
    {
      "id": "../Dirty API / v2!",
      "name": "Dirty ID Service",
      "command": "go run ./cmd/dirty",
      "layerId": "explicit-layer"
    },
    {
      "name": "No ID Service",
      "command": "go run ./cmd/noid"
    },
    {
      "id": "skipped-empty-cmd",
      "name": "Should Skip",
      "command": "   "
    }
  ]
}`)

	ws := config.Workspace{
		ID:   "ws-ids",
		Name: "IDs Workspace",
		Path: root,
		Layers: []config.LayerConfig{
			{ID: "api-layer", Name: "API", Path: "backend-layer", Role: "backend"},
		},
	}

	services := DiscoverServices(ws)
	if len(services) != 4 {
		t.Fatalf("expected 4 valid services, got %d: %+v", len(services), services)
	}

	if services[0].ID != "clean-explicit_id-1" || services[0].LayerID != "api-layer" || services[0].Port != 8081 {
		t.Errorf("unexpected service[0]: %+v", services[0])
	}
	if services[1].ID != "clean-explicit_id-1-2" || services[1].Port != 8082 {
		t.Errorf("expected duplicate explicit ID to get -2 suffix and preserve second instance with same cmd: %+v", services[1])
	}
	if services[2].ID != "svc-dirty-api-v2" || services[2].LayerID != "explicit-layer" || services[2].Category != "custom" {
		t.Errorf("expected dirty explicit ID sanitized via buildServiceID and explicit layerId preserved: %+v", services[2])
	}
	if services[3].ID != "svc-api-layer-no-id-service" || services[3].LayerID != "api-layer" {
		t.Errorf("expected generated ID from layerId + name: %+v", services[3])
	}
}

func TestDiscoverServices_RepoBundledMalformedJSONGracefulFallback(t *testing.T) {
	cases := []struct {
		name    string
		payload string
	}{
		{name: "malformed_json", payload: `{"mode": "override", "services": [`},
		{name: "empty_file", payload: ``},
		{name: "empty_services_array", payload: `{"mode": "override", "services": []}`},
		{name: "only_empty_commands", payload: `{"mode": "override", "services": [{"id": "bad", "command": "  "}]}`},
		{name: "wrong_root_type", payload: `["not", "an", "object"]`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeRepoFixture(t, root)
			writeAgentServicesJSON(t, root, tc.payload)

			ws := config.Workspace{
				ID:   "ws-fallback",
				Name: "Fallback",
				Path: root,
			}

			services := DiscoverServices(ws)
			if len(services) != 2 {
				t.Fatalf("expected graceful fallback to 2 heuristic services (Angular + Go), got %d: %+v", len(services), services)
			}

			seenGo := false
			seenAngular := false
			for _, s := range services {
				if s.Command == "go run ./cmd/zenit-ops" && s.Port == 3333 {
					seenGo = true
				}
				if s.Command == "npm start" && s.Port == 4200 {
					seenAngular = true
				}
			}
			if !seenGo || !seenAngular {
				t.Errorf("expected both Go and Angular heuristic fallback services, got %+v", services)
			}
		})
	}
}

func TestManagerSnapshot_RepoBundledServicesAndCustomOverride(t *testing.T) {
	root := t.TempDir()
	dataDir := t.TempDir()
	writeRepoFixture(t, root)

	writeAgentServicesJSON(t, root, `{
  "mode": "override",
  "services": [
    {
      "id": "zenit-dev-backend",
      "name": "Bundled Backend",
      "category": "backend",
      "command": "echo bundled",
      "port": 3334
    }
  ]
}`)

	ws := config.Workspace{
		ID:   "ws-mgr-repo",
		Name: "Repo Snapshot",
		Path: root,
	}

	mgr := NewManager(dataDir, nil)
	snap := mgr.Snapshot(ws)
	if len(snap.Services) != 1 || snap.Services[0].Spec.ID != "zenit-dev-backend" || snap.Services[0].Spec.Name != "Bundled Backend" {
		t.Fatalf("unexpected initial snapshot: %+v", snap.Services)
	}

	// User custom override with the same ID cleanly overrides repo-bundled service
	if _, err := mgr.SaveCustomService(ws, CreateServiceRequest{
		ID:      "zenit-dev-backend",
		Name:    "User Overridden Backend",
		Command: "echo custom",
		Port:    3335,
	}); err != nil {
		t.Fatalf("SaveCustomService failed: %v", err)
	}

	snapAfter := mgr.Snapshot(ws)
	if len(snapAfter.Services) != 1 || snapAfter.Services[0].Spec.Name != "User Overridden Backend" || snapAfter.Services[0].Spec.Port != 3335 {
		t.Fatalf("expected user custom service to override repo-bundled service, got %+v", snapAfter.Services)
	}
}
