package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/selfdev"
)

func createFakeZenitOpsRepoForHTTP(t *testing.T, withServices bool) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"go.mod":                             "module github.com/Zenit-Hosting-de/zenit-ops\n\ngo 1.24\n",
		"cmd/zenit-ops/main.go":              "package main\nfunc main() {}\n",
		"frontend/package.json":              `{"name":"zenit-ops"}`,
		"frontend/src/styles.css":            ":root { color: var(--text); background: var(--bg); }\n",
		"frontend/src/app/app.component.css": ".shell { border-color: var(--border); }\n",
	}
	if withServices {
		files[".agent/services.json"] = `{
  "mode": "override",
  "services": [
    {
      "id": "zenit-dev-backend",
      "name": "Dev Backend",
      "category": "backend",
      "command": "sh -c \"sleep 30\"",
      "workingDir": ".",
      "port": 3334
    },
    {
      "id": "zenit-dev-frontend",
      "name": "Dev Frontend",
      "category": "frontend",
      "command": "sh -c \"sleep 30\"",
      "workingDir": ".",
      "port": 4200,
      "dependsOn": ["zenit-dev-backend"]
    }
  ]
}`
	}

	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	return root
}

func addTestWorkspace(t *testing.T, env *integrationEnv, name, path string) config.Workspace {
	t.Helper()
	raw := env.doJSON(t, http.MethodPost, "/api/workspaces", map[string]any{
		"name":            name,
		"path":            path,
		"group":           "Testing",
		"defaultProvider": "claude",
	}, http.StatusCreated)
	return decodeJSON[config.Workspace](t, raw)
}

func TestSelfDevStatusHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "selfdev-status-token")
	t.Cleanup(func() {
		env.srv.getSelfDev().Wait()
	})

	// 1. Unknown workspace -> 404
	env.doJSON(t, http.MethodGet, "/api/workspaces/does-not-exist/self-dev/status", nil, http.StatusNotFound)

	// 2. Non-zenit-ops workspace -> isZenitOpsRepo == false
	otherDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(otherDir, "go.mod"), []byte("module example.com/other\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	otherWS := addTestWorkspace(t, env, "other-repo", otherDir)

	rawOther := env.doJSON(t, http.MethodGet, "/api/workspaces/"+otherWS.ID+"/self-dev/status", nil, http.StatusOK)
	otherStatus := decodeJSON[selfdev.Status](t, rawOther)
	if otherStatus.IsZenitOpsRepo {
		t.Fatalf("expected isZenitOpsRepo == false for non-zenit-ops repo, got true")
	}

	// 3. Fake zenit-ops workspace -> isZenitOpsRepo == true and expected JSON keys present
	zenitDir := createFakeZenitOpsRepoForHTTP(t, false)
	zenitWS := addTestWorkspace(t, env, "zenit-ops", zenitDir)

	rawZenit := env.doJSON(t, http.MethodGet, "/api/workspaces/"+zenitWS.ID+"/self-dev/status", nil, http.StatusOK)
	var rawMap map[string]any
	if err := json.Unmarshal(rawZenit, &rawMap); err != nil {
		t.Fatalf("unmarshal status map: %v", err)
	}
	for _, key := range []string{
		"isZenitOpsRepo",
		"repoPath",
		"currentVersion",
		"changedFiles",
		"targetBinary",
		"backupBinary",
		"hasBackup",
		"harnessReady",
		"missingHarnessFiles",
		"toolchain",
		"devStack",
		"prod",
		"recentRuns",
	} {
		if _, ok := rawMap[key]; !ok {
			t.Fatalf("expected JSON key %q in self-dev status response, got keys=%v", key, rawMap)
		}
	}

	zenitStatus := decodeJSON[selfdev.Status](t, rawZenit)
	if !zenitStatus.IsZenitOpsRepo {
		t.Fatalf("expected isZenitOpsRepo == true for fake zenit-ops repo")
	}
	if zenitStatus.CurrentVersion != "0.9.0-test" {
		t.Fatalf("expected currentVersion == 0.9.0-test, got %q", zenitStatus.CurrentVersion)
	}
	if zenitStatus.RecentRuns == nil {
		t.Fatalf("expected non-nil recentRuns slice")
	}
}

func TestSelfDevVerifyRunsAndCancelHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "selfdev-verify-token")
	t.Cleanup(func() {
		env.srv.getSelfDev().Wait()
	})

	// 1. Non-zenit-ops workspace rejected with 400 on /verify and /promote
	otherDir := t.TempDir()
	otherWS := addTestWorkspace(t, env, "other-repo", otherDir)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+otherWS.ID+"/self-dev/verify", map[string]any{"cssOnly": true}, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+otherWS.ID+"/self-dev/verify", nil, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+otherWS.ID+"/self-dev/promote", nil, http.StatusBadRequest)

	// 2. Fake zenit-ops workspace: initial /runs returns empty JSON array (never null)
	zenitDir := createFakeZenitOpsRepoForHTTP(t, false)
	zenitWS := addTestWorkspace(t, env, "zenit-ops", zenitDir)

	rawEmptyRuns := env.doJSON(t, http.MethodGet, "/api/workspaces/"+zenitWS.ID+"/self-dev/runs", nil, http.StatusOK)
	if strings.Contains(string(rawEmptyRuns), `"runs":null`) {
		t.Fatalf("expected non-null runs array, got %s", string(rawEmptyRuns))
	}

	// 3. POST /self-dev/verify with cssOnly=true -> 202 Accepted -> Wait() -> PASSED CSS step
	rawStart := env.doJSON(t, http.MethodPost, "/api/workspaces/"+zenitWS.ID+"/self-dev/verify", map[string]any{
		"cssOnly": true,
	}, http.StatusAccepted)
	startResp := decodeJSON[struct {
		Run selfdev.Run `json:"run"`
	}](t, rawStart)
	if startResp.Run.ID == "" {
		t.Fatalf("expected non-empty run ID from /self-dev/verify")
	}
	if startResp.Run.Kind != selfdev.KindVerify {
		t.Fatalf("expected run kind %q, got %q", selfdev.KindVerify, startResp.Run.Kind)
	}

	env.srv.getSelfDev().Wait()

	// 4. GET /self-dev/runs returns the completed run
	rawRuns := env.doJSON(t, http.MethodGet, "/api/workspaces/"+zenitWS.ID+"/self-dev/runs", nil, http.StatusOK)
	runsResp := decodeJSON[struct {
		Runs []selfdev.Run `json:"runs"`
	}](t, rawRuns)
	if len(runsResp.Runs) != 1 {
		t.Fatalf("expected 1 run in /self-dev/runs, got %d", len(runsResp.Runs))
	}
	if runsResp.Runs[0].ID != startResp.Run.ID || runsResp.Runs[0].Status != selfdev.StatusPassed {
		t.Fatalf("expected PASSED run %s in list, got %+v", startResp.Run.ID, runsResp.Runs[0])
	}

	// 5. GET /self-dev/runs/{runId} shows PASSED CSS step
	rawGet := env.doJSON(t, http.MethodGet, "/api/workspaces/"+zenitWS.ID+"/self-dev/runs/"+startResp.Run.ID, nil, http.StatusOK)
	getResp := decodeJSON[struct {
		Run selfdev.Run `json:"run"`
	}](t, rawGet)
	if getResp.Run.Status != selfdev.StatusPassed {
		t.Fatalf("expected run status PASSED, got %q (err=%q)", getResp.Run.Status, getResp.Run.Error)
	}
	if len(getResp.Run.Steps) != 1 {
		t.Fatalf("expected 1 step for cssOnly verify, got %d (%+v)", len(getResp.Run.Steps), getResp.Run.Steps)
	}
	if getResp.Run.Steps[0].ID != "css-audit" || getResp.Run.Steps[0].Status != selfdev.StepStatusPassed {
		t.Fatalf("expected PASSED css-audit step, got %+v", getResp.Run.Steps[0])
	}

	// 6. Unknown runId on GET and cancel -> 404 Not Found
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+zenitWS.ID+"/self-dev/runs/sd-nonexistent", nil, http.StatusNotFound)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+zenitWS.ID+"/self-dev/runs/sd-nonexistent/cancel", nil, http.StatusNotFound)
	// Completed (non-active) run cancel -> 404 Not Found
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+zenitWS.ID+"/self-dev/runs/"+startResp.Run.ID+"/cancel", nil, http.StatusNotFound)
}

func TestSelfDevAutoImproveAndRollbackValidation(t *testing.T) {
	env := newIntegrationEnv(t, "selfdev-validation-token")
	t.Cleanup(func() {
		env.srv.getSelfDev().Wait()
	})

	zenitDir := createFakeZenitOpsRepoForHTTP(t, false)
	ws := addTestWorkspace(t, env, "zenit-ops", zenitDir)

	// 1. POST /self-dev/auto-improve with empty or whitespace-only task -> 400 Bad Request
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/self-dev/auto-improve", map[string]any{}, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/self-dev/auto-improve", map[string]any{"task": "   "}, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/self-dev/auto-improve", nil, http.StatusBadRequest)

	// 2. POST /self-dev/auto-improve on non-zenit-ops repo with task -> 400 Bad Request
	otherWS := addTestWorkspace(t, env, "other", t.TempDir())
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+otherWS.ID+"/self-dev/auto-improve", map[string]any{
		"task": "Improve cockpit status banner",
	}, http.StatusBadRequest)

	// The active binary resolves to $HOME/.local/bin/zenit-ops once PATH has no zenit-ops.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("PATH", "")
	targetBin := filepath.Join(home, ".local", "bin", "zenit-ops")
	if err := os.MkdirAll(filepath.Dir(targetBin), 0o755); err != nil {
		t.Fatal(err)
	}

	// 3a. POST /self-dev/promote|rollback with any other targetBinary -> 403 (any local caller could pick it)
	elsewhere := filepath.Join(t.TempDir(), "zenit-ops")
	if err := os.WriteFile(elsewhere+".prev", []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, route := range []string{"promote", "rollback"} {
		env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/self-dev/"+route, map[string]any{
			"targetBinary": elsewhere,
			"noRestart":    true,
		}, http.StatusForbidden)
	}
	if _, err := os.Stat(elsewhere); !os.IsNotExist(err) {
		t.Fatalf("rejected rollback still wrote %s: %v", elsewhere, err)
	}

	// 3b. POST /self-dev/rollback when no backup (.prev) exists -> 404 Not Found
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/self-dev/rollback", map[string]any{
		"noRestart": true,
	}, http.StatusNotFound)

	// 4. POST /self-dev/rollback with valid .prev backup and noRestart=true -> 200 OK
	if err := os.WriteFile(targetBin, []byte("broken-v2"), 0o755); err != nil {
		t.Fatalf("write target binary: %v", err)
	}
	if err := os.WriteFile(targetBin+".prev", []byte("healthy-v1"), 0o755); err != nil {
		t.Fatalf("write backup binary: %v", err)
	}
	// The active binary named through a symlink (e.g. /usr/local/bin/zenit-ops) is accepted and uses the real backup.
	alias := filepath.Join(t.TempDir(), "zenit-ops")
	if err := os.Symlink(targetBin, alias); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	rawRollback := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/self-dev/rollback", map[string]any{
		"targetBinary": alias,
		"noRestart":    true,
	}, http.StatusOK)
	rbResp := decodeJSON[struct {
		Run selfdev.Run `json:"run"`
	}](t, rawRollback)
	if rbResp.Run.Status != selfdev.StatusPassed || !rbResp.Run.RolledBack {
		t.Fatalf("expected PASSED rolledBack run, got %+v", rbResp.Run)
	}
	restored, err := os.ReadFile(targetBin)
	if err != nil {
		t.Fatalf("read restored binary: %v", err)
	}
	if string(restored) != "healthy-v1" {
		t.Fatalf("expected restored binary content 'healthy-v1', got %q", string(restored))
	}
}

func TestSelfDevDevStackStartStopHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "selfdev-devstack-token")
	t.Cleanup(func() {
		env.srv.getSelfDev().Wait()
	})

	// 1. Non-zenit-ops workspace -> 400 Bad Request
	otherWS := addTestWorkspace(t, env, "other", t.TempDir())
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+otherWS.ID+"/self-dev/devstack/start", nil, http.StatusBadRequest)

	// 2. Fake zenit-ops workspace with lightweight .agent/services.json -> start & stop cleanly
	zenitDir := createFakeZenitOpsRepoForHTTP(t, true)
	ws := addTestWorkspace(t, env, "zenit-ops", zenitDir)

	rawStart := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/self-dev/devstack/start", nil, http.StatusOK)
	startResp := decodeJSON[struct {
		Status  selfdev.Status `json:"status"`
		Started []string       `json:"started"`
	}](t, rawStart)
	if !startResp.Status.IsZenitOpsRepo {
		t.Fatalf("expected status.isZenitOpsRepo == true")
	}
	if len(startResp.Started) != 2 || startResp.Started[0] != "zenit-dev-backend" || startResp.Started[1] != "zenit-dev-frontend" {
		t.Fatalf("expected started [zenit-dev-backend zenit-dev-frontend], got %v", startResp.Started)
	}

	rawStop := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/self-dev/devstack/stop", nil, http.StatusOK)
	stopResp := decodeJSON[struct {
		Status  selfdev.Status `json:"status"`
		Stopped []string       `json:"stopped"`
	}](t, rawStop)
	if len(stopResp.Stopped) != 2 || stopResp.Stopped[0] != "zenit-dev-frontend" || stopResp.Stopped[1] != "zenit-dev-backend" {
		t.Fatalf("expected stopped [zenit-dev-frontend zenit-dev-backend], got %v", stopResp.Stopped)
	}

	// 3. Stopping again when nothing is active returns empty non-null stopped slice
	rawStopAgain := env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/self-dev/devstack/stop", nil, http.StatusOK)
	if strings.Contains(string(rawStopAgain), `"stopped":null`) {
		t.Fatalf("expected non-null stopped array, got %s", string(rawStopAgain))
	}

	// 4. Nil DevStack manager -> 503 Service Unavailable
	origDevStack := env.srv.deps.DevStack
	env.srv.deps.DevStack = nil
	t.Cleanup(func() { env.srv.deps.DevStack = origDevStack })
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/self-dev/devstack/start", nil, http.StatusServiceUnavailable)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/self-dev/devstack/stop", nil, http.StatusServiceUnavailable)
}
