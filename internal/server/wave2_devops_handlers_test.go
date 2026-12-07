package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/apistudio"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codeindex"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/dockerops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/environments"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envvault"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/k8s"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scheduler"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/snapshot"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
)

// Compile-time verification that *k8s.Service satisfies every deep Kubernetes capability interface
// used by internal/server/devops_handlers.go.
var (
	_ k8sPodLogsContextOptions = (*k8s.Service)(nil)
	_ k8sPodLogsOptions        = (*k8s.Service)(nil)
	_ k8sContextSwitcher       = (*k8s.Service)(nil)
	_ k8sWorkloadLister        = (*k8s.Service)(nil)
	_ k8sResourceDescriber     = (*k8s.Service)(nil)
	_ k8sResourceYAMLReader    = (*k8s.Service)(nil)
	_ k8sRolloutRestarter      = (*k8s.Service)(nil)
	_ k8sDeploymentScaler      = (*k8s.Service)(nil)
	_ k8sPodDeleter            = (*k8s.Service)(nil)
)

func doDevOpsMuxJSON(t *testing.T, mux http.Handler, method, target string, payload any, wantStatus int) []byte {
	t.Helper()

	var bodyReader *bytes.Reader
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal payload: %v", err)
		}
		bodyReader = bytes.NewReader(b)
	} else {
		bodyReader = bytes.NewReader(nil)
	}

	req := httptest.NewRequest(method, target, bodyReader)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != wantStatus {
		t.Fatalf("%s %s: expected status %d, got %d (body: %s)", method, target, wantStatus, rec.Code, rec.Body.String())
	}
	return rec.Body.Bytes()
}

func newWave2DevOpsTestMux(s *Server) *http.ServeMux {
	mux := http.NewServeMux()
	// DevStack & Docker
	mux.HandleFunc("POST /api/workspaces/{id}/services", s.handleCreateService)
	mux.HandleFunc("POST /api/workspaces/{id}/services/{serviceId}/ai-debug", s.handleAIDebugService)
	mux.HandleFunc("POST /api/workspaces/{id}/docker/containers/{containerId}/{action}", s.handleDockerContainerAction)
	mux.HandleFunc("POST /api/workspaces/{id}/docker/containers/{containerId}/exec", s.handleDockerContainerExec)
	mux.HandleFunc("GET /api/workspaces/{id}/docker/containers/{containerId}/inspect", s.handleDockerContainerInspect)
	mux.HandleFunc("GET /api/workspaces/{id}/docker/containers/{containerId}/stats", s.handleDockerContainerStats)
	mux.HandleFunc("POST /api/workspaces/{id}/docker/compose", s.handleDockerComposeAction)

	// EnvVault
	mux.HandleFunc("POST /api/workspaces/{id}/env/sync", s.handleEnvVaultSync)
	mux.HandleFunc("POST /api/workspaces/{id}/env/set", s.handleEnvVaultSet)
	mux.HandleFunc("DELETE /api/workspaces/{id}/env/var", s.handleEnvVaultDelete)
	mux.HandleFunc("POST /api/workspaces/{id}/env/sync-example", s.handleEnvVaultSyncExample)

	// API Studio & Snapshot
	mux.HandleFunc("GET /api/workspaces/{id}/api-studio/state", s.handleAPIStudioState)
	mux.HandleFunc("POST /api/workspaces/{id}/api-studio/execute", s.handleAPIStudioExecute)
	mux.HandleFunc("GET /api/workspaces/{id}/api-studio/environments", s.handleAPIStudioListEnvs)
	mux.HandleFunc("POST /api/workspaces/{id}/api-studio/environments", s.handleAPIStudioSaveEnv)
	mux.HandleFunc("PUT /api/workspaces/{id}/api-studio/environments/{envId}", s.handleAPIStudioSaveEnv)
	mux.HandleFunc("DELETE /api/workspaces/{id}/api-studio/environments/{envId}", s.handleAPIStudioDeleteEnv)
	mux.HandleFunc("POST /api/workspaces/{id}/api-studio/export-curl", s.handleAPIStudioExportCURL)
	mux.HandleFunc("POST /api/workspaces/{id}/snapshot/import", s.handleSnapshotImport)

	// Browser Scenarios
	mux.HandleFunc("GET /api/workspaces/{id}/browser/scenarios", s.handleListBrowserScenarios)
	mux.HandleFunc("POST /api/workspaces/{id}/browser/scenarios", s.handleSaveBrowserScenario)
	mux.HandleFunc("DELETE /api/workspaces/{id}/browser/scenarios/{scenarioId}", s.handleDeleteBrowserScenario)

	// SSH Host Key Reset
	mux.HandleFunc("POST /api/ssh/hosts/{hostId}/reset-host-key", s.handleResetSSHHostKey)

	// Kubernetes Deep Ops
	mux.HandleFunc("GET /api/k8s/logs", s.handleK8sPodLogs)
	mux.HandleFunc("POST /api/k8s/context", s.handleK8sSwitchContext)
	mux.HandleFunc("GET /api/k8s/workloads", s.handleK8sWorkloads)
	mux.HandleFunc("GET /api/k8s/describe", s.handleK8sDescribe)
	mux.HandleFunc("GET /api/k8s/yaml", s.handleK8sYAML)
	mux.HandleFunc("POST /api/k8s/rollout-restart", s.handleK8sRolloutRestart)
	mux.HandleFunc("POST /api/k8s/scale", s.handleK8sScaleDeployment)
	mux.HandleFunc("POST /api/k8s/pods/delete", s.handleK8sDeletePod)

	// Legacy GitHub Issues & Runs (Forge preferred)
	mux.HandleFunc("GET /api/workspaces/{id}/github/issues", s.handleListGitHubIssues)
	mux.HandleFunc("GET /api/workspaces/{id}/github/runs", s.handleListGitHubRuns)

	// Code Search & Preview
	mux.HandleFunc("GET /api/workspaces/{id}/code/search", s.handleCodeSearch)
	mux.HandleFunc("GET /api/workspaces/{id}/code/file", s.handleCodeFilePreview)

	// Automations & Diff Review
	mux.HandleFunc("POST /api/workspaces/{id}/automations", s.handleCreateAutomation)
	mux.HandleFunc("PUT /api/workspaces/{id}/automations/{scheduleId}", s.handleUpdateAutomation)
	mux.HandleFunc("GET /api/workspaces/{id}/review/diff", s.handleScanDiffReview)

	return mux
}

func TestWave2DevStackAIDebugFocusAndServiceSpec(t *testing.T) {
	env := newIntegrationEnv(t, "wave2-devstack-token")
	env.srv.deps.Registry.UpdateCustom(config.CustomProviderConfig{
		Label:   "TestEcho",
		Command: "echo",
	})
	repoDir := t.TempDir()
	ws := addV13Workspace(t, env, "wave2-devstack", repoDir)
	mux := newWave2DevOpsTestMux(env.srv)

	// 1. Create custom service with Wave-1 ServiceSpec fields
	rawCreate := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/services", map[string]any{
		"name":          "API Worker",
		"category":      "backend",
		"command":       "echo worker-ready",
		"port":          18080,
		"restartPolicy": "on-failure",
		"maxRestarts":   4,
		"dependsOn":     []string{"db", "redis"},
		"disabled":      true,
	}, http.StatusCreated)

	created := decodeJSON[struct {
		Service devstack.ServiceRuntime `json:"service"`
	}](t, rawCreate)
	spec := created.Service.Spec
	if spec.RestartPolicy != "on-failure" {
		t.Fatalf("expected restartPolicy on-failure, got %q", spec.RestartPolicy)
	}
	if spec.MaxRestarts != 4 {
		t.Fatalf("expected maxRestarts 4, got %d", spec.MaxRestarts)
	}
	if len(spec.DependsOn) != 2 || spec.DependsOn[0] != "db" || spec.DependsOn[1] != "redis" {
		t.Fatalf("expected dependsOn [db redis], got %+v", spec.DependsOn)
	}
	if !spec.Disabled {
		t.Fatalf("expected disabled=true")
	}

	// 2. P0 BUG FIX: handleAIDebugService accepts `focus` when `note` is empty
	rawDebugFocus := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/services/"+spec.ID+"/ai-debug", map[string]any{
		"provider": "custom",
		"focus":    "PANIC: nil pointer dereference in OrderHandler:88",
	}, http.StatusAccepted)
	debugFocusResp := decodeJSON[struct {
		Job runner.Job `json:"job"`
	}](t, rawDebugFocus)
	if !strings.Contains(debugFocusResp.Job.Prompt, "PANIC: nil pointer dereference in OrderHandler:88") {
		t.Fatalf("expected focus context inside AI debug prompt, got:\n%s", debugFocusResp.Job.Prompt)
	}

	// 3. When both `note` and `focus` are sent, `note` takes precedence
	rawDebugNote := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/services/"+spec.ID+"/ai-debug", map[string]any{
		"provider": "custom",
		"note":     "Explicit operator note wins",
		"focus":    "Fallback focus ignored when note present",
	}, http.StatusAccepted)
	debugNoteResp := decodeJSON[struct {
		Job runner.Job `json:"job"`
	}](t, rawDebugNote)
	if !strings.Contains(debugNoteResp.Job.Prompt, "Explicit operator note wins") {
		t.Fatalf("expected note inside AI debug prompt, got:\n%s", debugNoteResp.Job.Prompt)
	}
	if strings.Contains(debugNoteResp.Job.Prompt, "Fallback focus ignored when note present") {
		t.Fatalf("expected note to take precedence over focus, got:\n%s", debugNoteResp.Job.Prompt)
	}
	env.srv.deps.Runner.StopWorkspace(ws.ID, true)
	_, _, _ = env.srv.deps.Runner.WaitJob(context.Background(), debugFocusResp.Job.ID)
	_, _, _ = env.srv.deps.Runner.WaitJob(context.Background(), debugNoteResp.Job.ID)
}

func TestWave2DockerDeepHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "wave2-docker-token")
	repoDir := t.TempDir()
	composePath := filepath.Join(repoDir, "docker-compose.yml")
	if err := os.WriteFile(composePath, []byte("services:\n  api:\n    image: alpine:3.20\n"), 0o644); err != nil {
		t.Fatalf("write compose: %v", err)
	}
	ws := addV13Workspace(t, env, "wave2-docker", repoDir)
	mux := newWave2DevOpsTestMux(env.srv)

	var (
		mu       sync.Mutex
		recorded [][]string
	)
	mockRunner := func(ctx context.Context, dir, name string, args ...string) (string, error) {
		mu.Lock()
		recorded = append(recorded, append([]string{name}, args...))
		mu.Unlock()

		if len(args) > 0 {
			switch args[0] {
			case "rm":
				return "removed-container-1", nil
			case "exec":
				return "hello-from-container", nil
			case "inspect":
				return `[{
					"Id":"abcdef1234567890",
					"Name":"/zenit-api",
					"Created":"2026-01-01T00:00:00Z",
					"RestartCount":2,
					"State":{"Status":"running","StartedAt":"2026-01-01T00:01:00Z","Health":{"Status":"healthy"}},
					"Config":{
						"Image":"zenit/api:latest",
						"Env":["APP_ENV=prod","DB_PASSWORD=super-secret-db-pass"],
						"Entrypoint":["/app/server"],
						"Cmd":["--port","8080"],
						"WorkingDir":"/app"
					},
					"Mounts":[{"Type":"bind","Source":"/host","Destination":"/app","Mode":"rw","RW":true}],
					"NetworkSettings":{
						"Ports":{"8080/tcp":[{"HostIp":"127.0.0.1","HostPort":"8080"}]},
						"Networks":{"zenit-net":{}}
					}
				}]`, nil
			case "stats":
				return "abcdef123456\t/zenit-api\t4.25%\t64MiB / 2GiB\t3.12%\t1.2MB / 800kB\t4MB / 2MB\t18\n", nil
			case "compose":
				return "compose-ok: " + strings.Join(args, " "), nil
			}
		}
		return "ok", nil
	}

	dockerClientFactoryMu.Lock()
	prevFactory := dockerClientFactory
	dockerClientFactory = func() *dockerops.Client { return dockerops.NewClientWithRunner(mockRunner) }
	dockerClientFactoryMu.Unlock()
	t.Cleanup(func() {
		dockerClientFactoryMu.Lock()
		dockerClientFactory = prevFactory
		dockerClientFactoryMu.Unlock()
	})

	// 1. Container rm via query ?force=true
	rawRMQuery := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/docker/containers/zenit-api/rm?force=true", nil, http.StatusOK)
	rmQueryRes := decodeJSON[dockerops.ActionResult](t, rawRMQuery)
	if !rmQueryRes.OK || rmQueryRes.Action != "rm" {
		t.Fatalf("unexpected rm query result: %+v", rmQueryRes)
	}

	// 2. Container rm via body {"force": true}
	rawRMBody := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/docker/containers/zenit-api/rm", map[string]any{
		"force": true,
	}, http.StatusOK)
	rmBodyRes := decodeJSON[dockerops.ActionResult](t, rawRMBody)
	if !rmBodyRes.OK || rmBodyRes.Action != "rm" {
		t.Fatalf("unexpected rm body result: %+v", rmBodyRes)
	}

	// 3. Container exec
	rawExec := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/docker/containers/zenit-api/exec", map[string]any{
		"command": []string{"echo", "hello-from-container"},
	}, http.StatusOK)
	execRes := decodeJSON[dockerops.ActionResult](t, rawExec)
	if !execRes.OK || execRes.Output != "hello-from-container" {
		t.Fatalf("unexpected exec result: %+v", execRes)
	}
	// Reject empty command and bare interactive shell
	doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/docker/containers/zenit-api/exec", map[string]any{
		"command": []string{},
	}, http.StatusBadRequest)
	doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/docker/containers/zenit-api/exec", map[string]any{
		"command": []string{"sh"},
	}, http.StatusBadRequest)

	// 4. Container inspect (secrets redacted!)
	rawInspect := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/docker/containers/zenit-api/inspect", nil, http.StatusOK)
	if strings.Contains(string(rawInspect), "super-secret-db-pass") {
		t.Fatalf("inspect leaked raw DB_PASSWORD secret: %s", string(rawInspect))
	}
	inspectRes := decodeJSON[dockerops.ContainerInspect](t, rawInspect)
	if inspectRes.Name != "zenit-api" || inspectRes.Env["DB_PASSWORD"] != "[REDACTED]" || inspectRes.Env["APP_ENV"] != "prod" {
		t.Fatalf("unexpected inspect response: %+v", inspectRes)
	}

	// 5. Container stats
	rawStats := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/docker/containers/zenit-api/stats", nil, http.StatusOK)
	statsRes := decodeJSON[dockerops.ContainerStatsInfo](t, rawStats)
	if statsRes.CPUPerc != "4.25%" || statsRes.PIDs != "18" {
		t.Fatalf("unexpected stats response: %+v", statsRes)
	}

	// 6. Compose Wave-1 actions: build, pull, logs, down_volumes
	for _, action := range []string{"build", "pull", "logs", "down_volumes"} {
		rawCompose := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/docker/compose", map[string]any{
			"filePath": composePath,
			"action":   action,
		}, http.StatusOK)
		res := decodeJSON[dockerops.ActionResult](t, rawCompose)
		if !res.OK || res.Action != action {
			t.Fatalf("compose action %q failed: %+v", action, res)
		}
	}

	// Verify docker rm -f and compose down -v were actually passed
	mu.Lock()
	defer mu.Unlock()
	foundRMForce := false
	foundDownVol := false
	for _, cmd := range recorded {
		joined := strings.Join(cmd, " ")
		if strings.Contains(joined, "docker rm -f zenit-api") {
			foundRMForce = true
		}
		if strings.Contains(joined, "compose -f") && strings.HasSuffix(joined, "down -v") {
			foundDownVol = true
		}
	}
	if !foundRMForce {
		t.Fatalf("expected docker rm -f invocation, recorded: %+v", recorded)
	}
	if !foundDownVol {
		t.Fatalf("expected docker compose down -v invocation, recorded: %+v", recorded)
	}
}

func TestWave2EnvVaultMultiRepoDeleteAndSyncExample(t *testing.T) {
	env := newIntegrationEnv(t, "wave2-envvault-token")

	parentDir := t.TempDir()
	rootDir := filepath.Join(parentDir, "backend-root")
	layerDir := filepath.Join(parentDir, "frontend-app")
	if err := os.MkdirAll(rootDir, 0o755); err != nil {
		t.Fatalf("mkdir rootDir: %v", err)
	}
	if err := os.MkdirAll(layerDir, 0o755); err != nil {
		t.Fatalf("mkdir layerDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(layerDir, ".env.example"), []byte("FRONTEND_URL=http://localhost:4200\nFRONTEND_API_SECRET=\n"), 0o644); err != nil {
		t.Fatalf("write layer .env.example: %v", err)
	}

	ws := addV13Workspace(t, env, "wave2-envvault", rootDir)
	if _, err := env.store.SetLayers(ws.ID, []config.LayerConfig{
		{ID: "frontend", Name: "Frontend", Role: "frontend", Path: "../frontend-app"},
	}); err != nil {
		t.Fatalf("SetLayers: %v", err)
	}
	mux := newWave2DevOpsTestMux(env.srv)

	// 1. P0 Multi-Repo Sync targets the resolved layer directory, NOT workspace root
	rawSync := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/env/sync", map[string]any{
		"layerId":         "frontend",
		"ensureGitIgnore": true,
	}, http.StatusOK)
	syncRes := decodeJSON[envvault.SyncResult](t, rawSync)
	if len(syncRes.AddedKeys) < 2 {
		t.Fatalf("expected missing keys synced into frontend layer, got %+v", syncRes)
	}
	if _, err := os.Stat(filepath.Join(layerDir, ".env")); err != nil {
		t.Fatalf("expected .env created in layerDir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rootDir, ".env")); err == nil {
		t.Fatalf("workspace root .env should NOT have been created when syncing layerId=frontend")
	}

	// 2. P0 Multi-Repo Set targets the resolved layer directory and never echoes secrets
	secretVal := "top-secret-frontend-key-99999"
	rawSet := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/env/set?layerId=frontend", map[string]any{
		"key":   "FRONTEND_API_SECRET",
		"value": secretVal,
	}, http.StatusOK)
	if strings.Contains(string(rawSet), secretVal) {
		t.Fatalf("handleEnvVaultSet leaked raw secret value: %s", string(rawSet))
	}
	doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/env/set", map[string]any{
		"layerId": "frontend",
		"key":     "NEW_PUBLIC_FLAG",
		"value":   "enabled",
	}, http.StatusOK)

	// 3. Sync-Example appends NEW_PUBLIC_FLAG to layer .env.example with empty value & returns refreshed report
	rawSyncEx := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/env/sync-example", map[string]any{
		"layerId": "frontend",
	}, http.StatusOK)
	syncExResp := decodeJSON[struct {
		Result envvault.SyncResult  `json:"result"`
		Report envvault.VaultReport `json:"report"`
	}](t, rawSyncEx)
	if syncExResp.Report.WorkspaceID != ws.ID {
		t.Fatalf("expected refreshed report in sync-example response, got %+v", syncExResp.Report)
	}
	exBytes, err := os.ReadFile(filepath.Join(layerDir, ".env.example"))
	if err != nil {
		t.Fatalf("read layer .env.example: %v", err)
	}
	if !strings.Contains(string(exBytes), "NEW_PUBLIC_FLAG=") {
		t.Fatalf("expected NEW_PUBLIC_FLAG in .env.example, got:\n%s", string(exBytes))
	}
	if strings.Contains(string(exBytes), secretVal) || strings.Contains(string(exBytes), "NEW_PUBLIC_FLAG=enabled") {
		t.Fatalf(".env.example must never contain local/secret values:\n%s", string(exBytes))
	}

	// 4. Delete variable from layer .env and verify refreshed report returned
	rawDel := doDevOpsMuxJSON(t, mux, http.MethodDelete, "/api/workspaces/"+ws.ID+"/env/var", map[string]any{
		"layerId":  "frontend",
		"fileName": ".env",
		"key":      "NEW_PUBLIC_FLAG",
	}, http.StatusOK)
	delResp := decodeJSON[struct {
		Deleted bool                 `json:"deleted"`
		Key     string               `json:"key"`
		Report  envvault.VaultReport `json:"report"`
	}](t, rawDel)
	if !delResp.Deleted || delResp.Key != "NEW_PUBLIC_FLAG" || delResp.Report.WorkspaceID != ws.ID {
		t.Fatalf("unexpected delete response: %+v", delResp)
	}
	envBytes, err := os.ReadFile(filepath.Join(layerDir, ".env"))
	if err != nil {
		t.Fatalf("read layer .env: %v", err)
	}
	if strings.Contains(string(envBytes), "NEW_PUBLIC_FLAG") {
		t.Fatalf("expected NEW_PUBLIC_FLAG removed from layer .env, got:\n%s", string(envBytes))
	}

	// 5. Unknown layer returns 404
	doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/env/sync-example", map[string]any{
		"layerId": "does-not-exist",
	}, http.StatusNotFound)
}

func TestWave2APIStudioEnvironmentsCURLStateExecuteAndSnapshotLayers(t *testing.T) {
	env := newIntegrationEnv(t, "wave2-apistudio-token")
	fix := createV13FixtureRepo(t, "wave2-studio")
	defer fix.assertClaudeUntouched(t)

	// Write workspace .env fallback variable (not in saved env)
	if err := os.WriteFile(filepath.Join(fix.repoDir, ".env"), []byte("DOTENV_TRACE_ID=trace-from-dotenv\n"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}

	ws := addV13Workspace(t, env, "wave2-apistudio", fix.repoDir)
	mux := newWave2DevOpsTestMux(env.srv)

	// Spin up local API target server supporting auth check, query params, and redirect test
	apiTarget := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/echo":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"auth":  r.Header.Get("Authorization"),
				"trace": r.Header.Get("X-Trace"),
				"mode":  r.URL.Query().Get("mode"),
			})
		case "/redirect":
			http.Redirect(w, r, "/echo", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(apiTarget.Close)

	// 1. Save API Studio environment (secret must be masked in HTTP response)
	rawSecret := "tok_wave2_super_secret_123456"
	rawSaveEnv := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/api-studio/environments", map[string]any{
		"name": "Local Dev",
		"variables": map[string]string{
			"baseUrl":   apiTarget.URL,
			"API_TOKEN": rawSecret,
			"metaUrl":   "http://169.254.169.254",
		},
	}, http.StatusCreated)
	if strings.Contains(string(rawSaveEnv), rawSecret) {
		t.Fatalf("SaveEnvironment leaked raw secret token: %s", string(rawSaveEnv))
	}
	savedEnvWrap := decodeJSON[struct {
		Environment apistudio.APIEnvironment `json:"environment"`
	}](t, rawSaveEnv)
	envID := savedEnvWrap.Environment.ID
	if envID == "" || savedEnvWrap.Environment.Variables["baseUrl"] != apiTarget.URL {
		t.Fatalf("unexpected saved env: %+v", savedEnvWrap.Environment)
	}

	// 2. List environments
	rawListEnvs := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/api-studio/environments", nil, http.StatusOK)
	listEnvs := decodeJSON[struct {
		Environments []apistudio.APIEnvironment `json:"environments"`
	}](t, rawListEnvs)
	if len(listEnvs.Environments) != 1 || listEnvs.Environments[0].ID != envID {
		t.Fatalf("expected 1 environment, got %+v", listEnvs.Environments)
	}

	// 3. Start a live DevStack service and verify handleAPIStudioState exposes environments + live base URL hint
	svcRT, err := env.srv.deps.DevStack.SaveCustomService(ws, devstack.CreateServiceRequest{
		Name:      "Live API Backend",
		Category:  "backend",
		Command:   "sleep 10",
		HealthURL: "http://127.0.0.1:49876/health",
	})
	if err != nil {
		t.Fatalf("SaveCustomService: %v", err)
	}
	if _, err := env.srv.deps.DevStack.Start(ws, svcRT.Spec.ID); err != nil {
		t.Fatalf("DevStack.Start: %v", err)
	}
	t.Cleanup(func() {
		_, _ = env.srv.deps.DevStack.Stop(ws.ID, svcRT.Spec.ID)
	})

	rawState := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/api-studio/state", nil, http.StatusOK)
	state := decodeJSON[apistudio.StudioState](t, rawState)
	if len(state.Environments) != 1 || state.Environments[0].ID != envID {
		t.Fatalf("expected environments in studio state, got %+v", state.Environments)
	}
	if state.BaseURLHint != "http://127.0.0.1:49876" {
		t.Fatalf("expected live DevStack baseUrlHint http://127.0.0.1:49876, got %q", state.BaseURLHint)
	}

	// 4. Execute with {{var}} from saved env + workspace .env fallback + bearer Auth + queryParams
	rawExec := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/api-studio/execute", map[string]any{
		"method":        "GET",
		"url":           "{{baseUrl}}/echo",
		"environmentId": envID,
		"headers": map[string]string{
			"X-Trace": "{{DOTENV_TRACE_ID}}",
		},
		"queryParams": map[string]string{
			"mode": "wave2",
		},
		"auth": map[string]any{
			"type":  "bearer",
			"token": "{{API_TOKEN}}",
		},
		"assertions": []map[string]any{
			{"type": "status_eq", "expected": "200"},
			{"type": "json_field_eq", "target": "auth", "expected": "Bearer " + rawSecret},
			{"type": "json_field_eq", "target": "trace", "expected": "trace-from-dotenv"},
			{"type": "json_field_eq", "target": "mode", "expected": "wave2"},
		},
	}, http.StatusOK)
	execResp := decodeJSON[apistudio.ExecuteResponse](t, rawExec)
	if !execResp.AllPassed || execResp.StatusCode != http.StatusOK {
		t.Fatalf("expected all assertions passing via env+.env+auth interpolation, got status=%d err=%q assertions=%+v body=%s",
			execResp.StatusCode, execResp.Error, execResp.Assertions, execResp.Body)
	}

	// 5. Execute with followRedirects=false stops at 302
	followFalse := false
	rawNoRedir := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/api-studio/execute", map[string]any{
		"method":          "GET",
		"url":             "{{baseUrl}}/redirect",
		"environmentId":   envID,
		"followRedirects": followFalse,
	}, http.StatusOK)
	noRedirResp := decodeJSON[apistudio.ExecuteResponse](t, rawNoRedir)
	if noRedirResp.StatusCode != http.StatusFound {
		t.Fatalf("expected 302 when followRedirects=false, got %d (err=%q)", noRedirResp.StatusCode, noRedirResp.Error)
	}

	// 6. SSRF check blocks templated metadata host even when smuggled via {{metaUrl}}
	doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/api-studio/execute", map[string]any{
		"method":        "GET",
		"url":           "{{metaUrl}}/latest/meta-data/",
		"environmentId": envID,
	}, http.StatusBadRequest)

	// 7. Export cURL
	rawCurl := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/api-studio/export-curl", map[string]any{
		"method": "POST",
		"url":    "https://api.example.com/v1/items",
		"body":   `{"name":"demo"}`,
		"auth": map[string]any{
			"type":  "bearer",
			"token": "{{API_TOKEN}}",
		},
	}, http.StatusOK)
	curlWrap := decodeJSON[struct {
		Curl string `json:"curl"`
	}](t, rawCurl)
	if !strings.Contains(curlWrap.Curl, "curl -L -X POST") || !strings.Contains(curlWrap.Curl, "Authorization: Bearer {{API_TOKEN}}") {
		t.Fatalf("unexpected exported curl: %q", curlWrap.Curl)
	}

	// 8. Delete environment + 404 on second delete
	doDevOpsMuxJSON(t, mux, http.MethodDelete, "/api/workspaces/"+ws.ID+"/api-studio/environments/"+envID, nil, http.StatusOK)
	doDevOpsMuxJSON(t, mux, http.MethodDelete, "/api/workspaces/"+ws.ID+"/api-studio/environments/"+envID, nil, http.StatusNotFound)

	// 9. Snapshot Import accepts optional importLayers: true
	rawImport := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/snapshot/import", map[string]any{
		"importLayers": true,
		"bundle": snapshot.WorkspaceBundle{
			SchemaVersion: snapshot.BundleSchemaVersion,
			WorkspaceName: "Imported Solution",
			Layers: []snapshot.PortableLayer{
				{ID: "api", Name: "API", Role: "backend", RelativePath: "."},
				{ID: "web", Name: "Web", Role: "frontend", RelativePath: "web"},
			},
		},
	}, http.StatusOK)
	importRes := decodeJSON[snapshot.ImportResult](t, rawImport)
	if importRes.LayersImported != 2 {
		t.Fatalf("expected 2 layers imported, got %+v", importRes)
	}
	updatedWS, ok := env.store.GetWorkspace(ws.ID)
	if !ok || len(updatedWS.Layers) != 2 {
		t.Fatalf("expected 2 persisted layers on workspace, got %+v", updatedWS.Layers)
	}
}

func TestWave2BrowserScenariosCRUD(t *testing.T) {
	env := newIntegrationEnv(t, "wave2-browser-token")
	ws := addV13Workspace(t, env, "wave2-browser", t.TempDir())
	mux := newWave2DevOpsTestMux(env.srv)

	// 1. Empty initial list
	rawInit := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/browser/scenarios", nil, http.StatusOK)
	initList := decodeJSON[struct {
		Scenarios []browser.TestScenario `json:"scenarios"`
	}](t, rawInit)
	if len(initList.Scenarios) != 0 {
		t.Fatalf("expected 0 initial scenarios, got %d", len(initList.Scenarios))
	}

	// 2. Save new scenario
	rawSave := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/browser/scenarios", browser.TestScenario{
		Name:        "Login Smoke",
		Description: "Verifies login form renders",
		BaseURL:     "http://127.0.0.1:4200",
		Steps: []browser.TestStep{
			{Action: "navigate", Target: "/login"},
			{Action: "assert_selector", Target: "form"},
		},
	}, http.StatusCreated)
	saved := decodeJSON[struct {
		Scenario browser.TestScenario `json:"scenario"`
	}](t, rawSave).Scenario
	if saved.ID == "" || saved.Name != "Login Smoke" {
		t.Fatalf("unexpected saved scenario: %+v", saved)
	}

	// 3. List returns saved scenario
	rawList := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/browser/scenarios", nil, http.StatusOK)
	listed := decodeJSON[struct {
		Scenarios []browser.TestScenario `json:"scenarios"`
	}](t, rawList).Scenarios
	if len(listed) != 1 || listed[0].ID != saved.ID {
		t.Fatalf("expected 1 listed scenario, got %+v", listed)
	}

	// 4. Delete scenario + 404 on repeat
	rawDel := doDevOpsMuxJSON(t, mux, http.MethodDelete, "/api/workspaces/"+ws.ID+"/browser/scenarios/"+saved.ID, nil, http.StatusOK)
	delRes := decodeJSON[struct {
		Deleted string `json:"deleted"`
	}](t, rawDel)
	if delRes.Deleted != saved.ID {
		t.Fatalf("expected deleted=%q, got %q", saved.ID, delRes.Deleted)
	}
	doDevOpsMuxJSON(t, mux, http.MethodDelete, "/api/workspaces/"+ws.ID+"/browser/scenarios/"+saved.ID, nil, http.StatusNotFound)
}

func TestWave2SSHResetHostKey(t *testing.T) {
	env := newIntegrationEnv(t, "wave2-ssh-token")
	mux := newWave2DevOpsTestMux(env.srv)

	host, err := env.srv.deps.SSH.Add(sshclient.Host{
		Name: "prod-web-01",
		Host: "10.0.0.10",
		Port: 22,
		User: "deploy",
	})
	if err != nil {
		t.Fatalf("SSH.Add: %v", err)
	}

	rawReset := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/ssh/hosts/"+host.ID+"/reset-host-key", nil, http.StatusOK)
	resetResp := decodeJSON[struct {
		Reset  bool   `json:"reset"`
		HostID string `json:"hostId"`
	}](t, rawReset)
	if !resetResp.Reset || resetResp.HostID != host.ID {
		t.Fatalf("unexpected reset host key response: %+v", resetResp)
	}

	// Unknown host returns 404
	doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/ssh/hosts/unknown-host-id/reset-host-key", nil, http.StatusNotFound)
}

type fakeDeepK8s struct {
	mu               sync.Mutex
	currentContext   string
	lastLogCtx       string
	lastLogNS        string
	lastLogPod       string
	lastLogContainer string
	lastLogTail      int
	lastLogPrev      bool
	lastScaledRep    int
	lastDeletedPod   string
}

func (f *fakeDeepK8s) Overview(ctx context.Context) k8s.Overview {
	f.mu.Lock()
	defer f.mu.Unlock()
	return k8s.Overview{
		KubeconfigFound:  true,
		KubectlAvailable: true,
		CurrentContext:   f.currentContext,
	}
}
func (f *fakeDeepK8s) Namespaces(ctx context.Context, kubeContext string) ([]string, error) {
	return []string{"default", "app"}, nil
}
func (f *fakeDeepK8s) Pods(ctx context.Context, kubeContext, namespace string) ([]k8s.PodInfo, error) {
	return []k8s.PodInfo{{Name: "web-1", Namespace: namespace, Phase: "Running"}}, nil
}
func (f *fakeDeepK8s) PodLogs(ctx context.Context, kubeContext, namespace, podName string, tailLines int) (string, error) {
	return "legacy-logs", nil
}
func (f *fakeDeepK8s) PodEvents(ctx context.Context, kubeContext, namespace, podName string) (string, error) {
	return "Normal Scheduled", nil
}
func (f *fakeDeepK8s) PodLogsForContextWithOptions(ctx context.Context, kubeContext, namespace, pod, container string, tail int, previous bool) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastLogCtx = kubeContext
	f.lastLogNS = namespace
	f.lastLogPod = pod
	f.lastLogContainer = container
	f.lastLogTail = tail
	f.lastLogPrev = previous
	return fmt.Sprintf("logs:%s/%s/%s/prev=%t", namespace, pod, container, previous), nil
}
func (f *fakeDeepK8s) SwitchContext(ctx context.Context, contextName string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.currentContext = contextName
	return nil
}
func (f *fakeDeepK8s) ListWorkloads(ctx context.Context, namespace string) (k8s.WorkloadList, error) {
	return k8s.WorkloadList{
		Namespace: namespace,
		Deployments: []k8s.DeploymentInfo{
			{Name: "api", Namespace: namespace, Ready: 2, Desired: 2},
		},
		Services: []k8s.ServiceInfo{
			{Name: "api-svc", Namespace: namespace, Type: "ClusterIP"},
		},
		Ingresses: []k8s.IngressInfo{},
	}, nil
}
func (f *fakeDeepK8s) DescribeResource(ctx context.Context, kind, namespace, name string) (string, error) {
	if strings.EqualFold(kind, "secret") {
		return "", errors.New("reading raw Kubernetes Secrets is blocked for security")
	}
	return fmt.Sprintf("Name: %s\nNamespace: %s\nKind: %s", name, namespace, kind), nil
}
func (f *fakeDeepK8s) GetResourceYAML(ctx context.Context, kind, namespace, name string) (string, error) {
	if strings.EqualFold(kind, "secret") {
		return "", errors.New("reading raw Kubernetes Secrets is blocked for security")
	}
	return fmt.Sprintf("kind: %s\nmetadata:\n  name: %s\n  namespace: %s\n", kind, name, namespace), nil
}
func (f *fakeDeepK8s) RolloutRestartDeployment(ctx context.Context, namespace, name string) (string, error) {
	return fmt.Sprintf("deployment.apps/%s restarted", name), nil
}
func (f *fakeDeepK8s) ScaleDeployment(ctx context.Context, namespace, name string, replicas int) (string, error) {
	f.mu.Lock()
	f.lastScaledRep = replicas
	f.mu.Unlock()
	return fmt.Sprintf("deployment.apps/%s scaled", name), nil
}
func (f *fakeDeepK8s) DeletePod(ctx context.Context, namespace, name string) (string, error) {
	f.mu.Lock()
	f.lastDeletedPod = name
	f.mu.Unlock()
	return fmt.Sprintf("pod %q deleted", name), nil
}

func TestWave2KubernetesDeepHandlers(t *testing.T) {
	env := newIntegrationEnv(t, "wave2-k8s-token")
	fake := &fakeDeepK8s{currentContext: "dev-local"}
	env.srv.deps.Kubernetes = fake
	mux := newWave2DevOpsTestMux(env.srv)

	// 1. PodLogs with container & previous=true
	rawLogs := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/k8s/logs?context=prod-eu&namespace=app&pod=web-1&container=sidecar&previous=true&tail=80", nil, http.StatusOK)
	logsResp := decodeJSON[struct {
		Container string `json:"container"`
		Previous  bool   `json:"previous"`
		Logs      string `json:"logs"`
	}](t, rawLogs)
	if logsResp.Container != "sidecar" || !logsResp.Previous || logsResp.Logs != "logs:app/web-1/sidecar/prev=true" {
		t.Fatalf("unexpected pod logs response: %+v", logsResp)
	}
	if fake.lastLogCtx != "prod-eu" || fake.lastLogTail != 80 {
		t.Fatalf("expected context=prod-eu tail=80, got ctx=%q tail=%d", fake.lastLogCtx, fake.lastLogTail)
	}

	// 2. SwitchContext
	rawSwitch := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/k8s/context", map[string]any{
		"context": "prod-eu",
	}, http.StatusOK)
	switchResp := decodeJSON[struct {
		Switched       bool   `json:"switched"`
		CurrentContext string `json:"currentContext"`
	}](t, rawSwitch)
	if !switchResp.Switched || switchResp.CurrentContext != "prod-eu" {
		t.Fatalf("unexpected switch context response: %+v", switchResp)
	}

	// 3. Workloads
	rawWL := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/k8s/workloads?context=prod-eu&namespace=app", nil, http.StatusOK)
	wl := decodeJSON[k8s.WorkloadList](t, rawWL)
	if len(wl.Deployments) != 1 || wl.Deployments[0].Name != "api" || len(wl.Services) != 1 {
		t.Fatalf("unexpected workloads response: %+v", wl)
	}

	// 4. Describe (and Secret blocked -> 403)
	rawDesc := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/k8s/describe?kind=deployment&namespace=app&name=api", nil, http.StatusOK)
	if !strings.Contains(string(rawDesc), "Name: api") {
		t.Fatalf("unexpected describe output: %s", string(rawDesc))
	}
	doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/k8s/describe?kind=secret&namespace=app&name=db-creds", nil, http.StatusForbidden)

	// 5. YAML (and Secret blocked -> 403)
	rawYAML := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/k8s/yaml?kind=service&namespace=app&name=api-svc", nil, http.StatusOK)
	if !strings.Contains(string(rawYAML), "name: api-svc") {
		t.Fatalf("unexpected yaml output: %s", string(rawYAML))
	}
	doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/k8s/yaml?kind=secret&namespace=app&name=db-creds", nil, http.StatusForbidden)

	// 6. Rollout restart
	rawRestart := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/k8s/rollout-restart", map[string]any{
		"context":   "prod-eu",
		"namespace": "app",
		"name":      "api",
	}, http.StatusOK)
	if !strings.Contains(string(rawRestart), "restarted") {
		t.Fatalf("unexpected rollout restart output: %s", string(rawRestart))
	}

	// 7. Scale deployment (including scaling to 0 replicas, and rejecting missing replicas)
	rawScale := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/k8s/scale", map[string]any{
		"context":   "prod-eu",
		"namespace": "app",
		"name":      "api",
		"replicas":  0,
	}, http.StatusOK)
	if !strings.Contains(string(rawScale), `"replicas":0`) || fake.lastScaledRep != 0 {
		t.Fatalf("unexpected scale-to-0 result: %s", string(rawScale))
	}
	doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/k8s/scale", map[string]any{
		"namespace": "app",
		"name":      "api",
	}, http.StatusBadRequest)

	// 8. Delete pod
	rawDelPod := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/k8s/pods/delete", map[string]any{
		"context":   "prod-eu",
		"namespace": "app",
		"name":      "web-1",
	}, http.StatusOK)
	if !strings.Contains(string(rawDelPod), `"deleted":"web-1"`) || fake.lastDeletedPod != "web-1" {
		t.Fatalf("unexpected delete pod output: %s", string(rawDelPod))
	}
}

func TestWave2LegacyGitHubHandlersPreferForge(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}

	env := newIntegrationEnv(t, "wave2-forge-token")
	forgeSvc, err := gitforge.NewService(env.dataDir)
	if err != nil {
		t.Fatalf("gitforge.NewService: %v", err)
	}
	env.srv.deps.Forge = forgeSvc

	// Fake self-hosted GitLab server
	glServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/issues"):
			_, _ = w.Write([]byte(`[{
				"iid": 17,
				"title": "Fix GitLab deployment pipeline",
				"state": "opened",
				"web_url": "https://git.local/acme/demo/-/issues/17",
				"author": {"username": "alice"},
				"labels": ["bug", "ci"],
				"updated_at": "2026-12-01T10:00:00Z"
			}]`))
		case strings.HasSuffix(r.URL.Path, "/pipelines"):
			_, _ = w.Write([]byte(`[{
				"id": 9001,
				"ref": "main",
				"sha": "deadbeef",
				"status": "success",
				"web_url": "https://git.local/acme/demo/-/pipelines/9001",
				"created_at": "2026-12-01T10:05:00Z"
			}]`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(glServer.Close)

	if _, err := forgeSvc.Store().Add(gitforge.InstanceConfig{
		Name:     "Local GitLab",
		Provider: gitforge.ProviderGitLab,
		BaseURL:  glServer.URL,
		Token:    "glpat-test-token-1234567890",
	}); err != nil {
		t.Fatalf("forge Store.Add: %v", err)
	}

	repoDir := t.TempDir()
	runGitCmd(t, repoDir, "init")
	runGitCmd(t, repoDir, "remote", "add", "origin", glServer.URL+"/acme/demo.git")

	ws := addV13Workspace(t, env, "wave2-gitlab-ws", repoDir)
	mux := newWave2DevOpsTestMux(env.srv)

	// Legacy GET /github/issues now succeeds via s.deps.Forge on GitLab repos!
	rawIssues := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/github/issues?limit=10", nil, http.StatusOK)
	issuesWrap := decodeJSON[struct {
		Issues   []gitops.GitHubIssue  `json:"issues"`
		Provider gitforge.ProviderType `json:"provider"`
		Error    string                `json:"error"`
	}](t, rawIssues)
	if issuesWrap.Error != "" || issuesWrap.Provider != gitforge.ProviderGitLab {
		t.Fatalf("expected gitlab issues via forge, got %+v", issuesWrap)
	}
	if len(issuesWrap.Issues) != 1 || issuesWrap.Issues[0].Number != 17 || issuesWrap.Issues[0].Author != "alice" {
		t.Fatalf("unexpected mapped forge issues: %+v", issuesWrap.Issues)
	}

	// Legacy GET /github/runs now succeeds via s.deps.Forge on GitLab repos!
	rawRuns := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/github/runs?limit=10", nil, http.StatusOK)
	runsWrap := decodeJSON[struct {
		Runs     []gitops.GitHubRun    `json:"runs"`
		Provider gitforge.ProviderType `json:"provider"`
		Error    string                `json:"error"`
	}](t, rawRuns)
	if runsWrap.Error != "" || runsWrap.Provider != gitforge.ProviderGitLab {
		t.Fatalf("expected gitlab runs via forge, got %+v", runsWrap)
	}
	if len(runsWrap.Runs) != 1 || runsWrap.Runs[0].DatabaseID != 9001 || runsWrap.Runs[0].HeadBranch != "main" {
		t.Fatalf("unexpected mapped forge runs: %+v", runsWrap.Runs)
	}
}

func TestWave2CodeSearchAndPreviewOptions(t *testing.T) {
	env := newIntegrationEnv(t, "wave2-code-token")
	repoDir := t.TempDir()

	alphaContent := strings.Join([]string{
		"package demo",
		"",
		"// header comment",
		"func AlphaHandler() {}",
		"func alphaHandler() {}",
		"// footer comment",
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(repoDir, "alpha.go"), []byte(alphaContent), 0o644); err != nil {
		t.Fatalf("write alpha.go: %v", err)
	}
	if err := os.WriteFile(filepath.Join(repoDir, "notes.md"), []byte("func AlphaHandler() in markdown\n"), 0o644); err != nil {
		t.Fatalf("write notes.md: %v", err)
	}

	ws := addV13Workspace(t, env, "wave2-code", repoDir)
	mux := newWave2DevOpsTestMux(env.srv)

	// 1. Regex + caseSensitive + pathGlob + contextLines
	q := url.Values{}
	q.Set("q", `func\s+Alpha[A-Za-z]+`)
	q.Set("regex", "true")
	q.Set("caseSensitive", "true")
	q.Set("pathGlob", "*.go")
	q.Set("contextLines", "1")
	rawSearch := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/code/search?"+q.Encode(), nil, http.StatusOK)
	searchWrap := decodeJSON[struct {
		Matches []codeindex.SearchMatch `json:"matches"`
	}](t, rawSearch)
	if len(searchWrap.Matches) != 1 {
		t.Fatalf("expected exactly 1 case-sensitive *.go regex match, got %+v", searchWrap.Matches)
	}
	m := searchWrap.Matches[0]
	if m.File != "alpha.go" || m.Line != 4 {
		t.Fatalf("unexpected match location: %+v", m)
	}
	if len(m.Before) != 1 || !strings.Contains(m.Before[0], "header comment") {
		t.Fatalf("expected before context line, got %+v", m.Before)
	}
	if len(m.After) != 1 || !strings.Contains(m.After[0], "alphaHandler") {
		t.Fatalf("expected after context line, got %+v", m.After)
	}

	// 2. Invalid regex returns 400 Bad Request
	badQ := url.Values{}
	badQ.Set("q", "[unclosed")
	badQ.Set("regex", "true")
	doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/code/search?"+badQ.Encode(), nil, http.StatusBadRequest)

	// 3. Preview file pagination with startLine & maxLines
	rawPrev := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/code/file?path=alpha.go&startLine=4&maxLines=2", nil, http.StatusOK)
	prev := decodeJSON[codeindex.FilePreview](t, rawPrev)
	if prev.StartLine != 4 || prev.Lines != 2 {
		t.Fatalf("expected startLine=4 lines=2, got %+v", prev)
	}
	if !strings.Contains(prev.Content, "AlphaHandler") || strings.Contains(prev.Content, "package demo") {
		t.Fatalf("unexpected paginated content:\n%s", prev.Content)
	}
}

func TestWave2AutomationsAndDiffReviewScope(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available")
	}

	env := newIntegrationEnv(t, "wave2-auto-token")
	repoDir := t.TempDir()

	// Initialize git repo with 2 commits, a staged file, and an unstaged file
	if err := os.WriteFile(filepath.Join(repoDir, "base.js"), []byte("export const v = 1;\n"), 0o644); err != nil {
		t.Fatalf("write base.js: %v", err)
	}
	runGitCmd(t, repoDir, "init")
	runGitCmd(t, repoDir, "config", "user.name", "Zenit Wave2")
	runGitCmd(t, repoDir, "config", "user.email", "wave2@zenit.local")
	runGitCmd(t, repoDir, "add", ".")
	runGitCmd(t, repoDir, "commit", "-m", "initial")

	if err := os.WriteFile(filepath.Join(repoDir, "commit2.js"), []byte("console.log('range-debug');\n"), 0o644); err != nil {
		t.Fatalf("write commit2.js: %v", err)
	}
	runGitCmd(t, repoDir, "add", "commit2.js")
	runGitCmd(t, repoDir, "commit", "-m", "second commit")

	if err := os.WriteFile(filepath.Join(repoDir, "staged.js"), []byte("console.log('staged-debug');\n"), 0o644); err != nil {
		t.Fatalf("write staged.js: %v", err)
	}
	runGitCmd(t, repoDir, "add", "staged.js")

	if err := os.WriteFile(filepath.Join(repoDir, "base.js"), []byte("export const v = 2;\nconsole.log('unstaged-debug');\n"), 0o644); err != nil {
		t.Fatalf("modify base.js: %v", err)
	}

	ws := addV13Workspace(t, env, "wave2-auto", repoDir)
	mux := newWave2DevOpsTestMux(env.srv)

	// 1. Create automation with cronExpr, timeoutMinutes, scriptId, subagent
	rawCreate := doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/workspaces/"+ws.ID+"/automations", map[string]any{
		"name":           "Nightly Script Check",
		"kind":           scheduler.KindScript,
		"cronExpr":       "*/15 * * * *",
		"timeoutMinutes": 25,
		"scriptId":       "npm:test",
		"subagent":       "qa-verifier",
		"enabled":        true,
	}, http.StatusCreated)
	created := decodeJSON[struct {
		Schedule scheduler.Task `json:"schedule"`
	}](t, rawCreate).Schedule
	if created.CronExpr != "*/15 * * * *" || created.TimeoutMinutes != 25 || created.ScriptID != "npm:test" || created.Subagent != "qa-verifier" {
		t.Fatalf("expected Wave-1 automation fields persisted on create, got %+v", created)
	}

	// 2. Update automation patching cronExpr, timeoutMinutes, scriptId, subagent
	rawUpdate := doDevOpsMuxJSON(t, mux, http.MethodPut, "/api/workspaces/"+ws.ID+"/automations/"+created.ID, map[string]any{
		"cronExpr":       "0 3 * * *",
		"timeoutMinutes": 45,
		"scriptId":       "npm:build",
		"subagent":       "release-guard",
	}, http.StatusOK)
	updated := decodeJSON[struct {
		Schedule scheduler.Task `json:"schedule"`
	}](t, rawUpdate).Schedule
	if updated.CronExpr != "0 3 * * *" || updated.TimeoutMinutes != 45 || updated.ScriptID != "npm:build" || updated.Subagent != "release-guard" {
		t.Fatalf("expected Wave-1 automation fields updated, got %+v", updated)
	}

	// 3. Diff review with ?scope=staged scans ONLY staged index
	rawStaged := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/review/diff?scope=staged", nil, http.StatusOK)
	stagedRep := decodeJSON[reviewer.Report](t, rawStaged)
	if stagedRep.Scope != "staged" || stagedRep.ChangedFiles != 1 {
		t.Fatalf("expected scope=staged with 1 changed file, got %+v", stagedRep)
	}

	// 4. Diff review with ?scope=working scans staged + unstaged
	rawWorking := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/review/diff?scope=working", nil, http.StatusOK)
	workingRep := decodeJSON[reviewer.Report](t, rawWorking)
	if workingRep.Scope != "working" || workingRep.ChangedFiles < 2 {
		t.Fatalf("expected scope=working with >=2 changed files, got %+v", workingRep)
	}

	// 5. Diff review with ?scope=range:HEAD~1..HEAD scans commit range
	rawRange := doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/review/diff?scope=range:HEAD~1..HEAD", nil, http.StatusOK)
	rangeRep := decodeJSON[reviewer.Report](t, rawRange)
	if rangeRep.Scope != "range:HEAD~1..HEAD" || rangeRep.ChangedFiles != 1 {
		t.Fatalf("expected scope=range:HEAD~1..HEAD with 1 changed file, got %+v", rangeRep)
	}

	// 6. Invalid scope returns 400 Bad Request
	doDevOpsMuxJSON(t, mux, http.MethodGet, "/api/workspaces/"+ws.ID+"/review/diff?scope=range:--exec=evil", nil, http.StatusBadRequest)
}

func TestK8sMutationEndpointsHonourProtectedNamespaces(t *testing.T) {
	env := newIntegrationEnv(t, "k8s-protected-token")
	fake := &fakeDeepK8s{currentContext: "dev-local"}
	env.srv.deps.Kubernetes = fake
	mux := newWave2DevOpsTestMux(env.srv)

	ws, err := env.srv.deps.Store.AddWorkspace("shop", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	if _, err := env.srv.deps.Environments.Create(ws.ID, environments.Environment{Name: "Live", Protected: true, KubeNamespace: "shop-live"}); err != nil {
		t.Fatalf("create protected environment: %v", err)
	}

	for _, ns := range []string{"kube-system", "shop-live"} {
		doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/k8s/pods/delete", map[string]any{"namespace": ns, "name": "web-1"}, http.StatusForbidden)
		doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/k8s/scale", map[string]any{"namespace": ns, "name": "api", "replicas": 0}, http.StatusForbidden)
		doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/k8s/rollout-restart", map[string]any{"namespace": ns, "name": "api"}, http.StatusForbidden)
	}
	// Without a namespace kubectl would act on the kubeconfig default, which may be protected.
	doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/k8s/pods/delete", map[string]any{"name": "web-1"}, http.StatusBadRequest)
	if fake.lastDeletedPod != "" {
		t.Fatalf("protected pod delete reached kubectl: %q", fake.lastDeletedPod)
	}
	doDevOpsMuxJSON(t, mux, http.MethodPost, "/api/k8s/pods/delete", map[string]any{"namespace": "shop-dev", "name": "web-1"}, http.StatusOK)
}

func TestDirectSSHExecHonoursGroupPolicy(t *testing.T) {
	env := newIntegrationEnv(t, "ssh-policy-token")
	host, err := env.srv.deps.SSH.Add(sshclient.Host{Name: "prod-db", Host: "192.0.2.10", Port: 22, User: "ops"})
	if err != nil {
		t.Fatalf("SSH.Add: %v", err)
	}
	if _, err := env.srv.deps.SSH.UpsertGroup(sshclient.SSHGroup{Name: "prod-ro", HostIDs: []string{host.ID}, AccessMode: sshclient.AccessReadOnly}); err != nil {
		t.Fatalf("UpsertGroup: %v", err)
	}

	env.doJSON(t, http.MethodPost, "/api/ssh/hosts/"+host.ID+"/exec", map[string]any{"command": "rm -rf /var/lib/postgresql"}, http.StatusForbidden)
	env.doJSON(t, http.MethodPost, "/api/k8s/exec", map[string]any{"command": "delete deploy api -n shop", "sshHostId": host.ID}, http.StatusForbidden)
	env.doJSON(t, http.MethodGet, "/api/ssh/"+host.ID+"/ws", nil, http.StatusForbidden)
}

func TestCodeViewerRefusesCredentialStores(t *testing.T) {
	env := newIntegrationEnv(t, "cred-store-token")
	home := t.TempDir()
	files := map[string]string{
		".aws/credentials":     "aws_secret_access_key = leakme\n",
		".kube/config":         "token: leakme\n",
		".config/gh/hosts.yml": "oauth_token: leakme\n",
		".gnupg/gpg.conf":      "leakme\n",
		".netrc":               "machine example.com password leakme\n",
		".git-credentials":     "https://u:leakme@example.com\n",
	}
	for rel, content := range files {
		p := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// A workspace registered at the home directory must not expose the user's credential stores.
	ws, err := env.srv.deps.Store.AddWorkspace("home", home, "", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	for rel := range files {
		env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/code/file?path="+url.QueryEscape(rel), nil, http.StatusForbidden)
	}
	raw := env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/code/search?q=leakme", nil, http.StatusOK)
	if strings.Contains(string(raw), "leakme") {
		t.Fatalf("code search exposed credential store content: %s", raw)
	}
}

func TestSideEffectingGETsAreNotCrossSiteTriggerable(t *testing.T) {
	env := newIntegrationEnv(t, "get-side-effects-token")

	// GET /api/browser/dom must not launch Chromium when no session exists.
	env.doJSON(t, http.MethodGet, "/api/browser/dom", nil, http.StatusConflict)
	if env.browserMgr.Status().Running {
		t.Fatal("GET /api/browser/dom launched a browser session")
	}

	ws, err := env.srv.deps.Store.AddWorkspace("exp", t.TempDir(), "", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	req, _ := http.NewRequest(http.MethodGet, env.ts.URL+"/api/workspaces/"+ws.ID+"/export", nil)
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	resp, err := env.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("read-only export GET: got %d, want 200", resp.StatusCode)
	}
	backup := filepath.Join(env.srv.deps.Store.DataDir(), "backups", ws.ID+".json")
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatalf("export GET wrote a backup file (stat err=%v)", err)
	}
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/export", nil, http.StatusOK)
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("export POST should write the backup: %v", err)
	}
}
