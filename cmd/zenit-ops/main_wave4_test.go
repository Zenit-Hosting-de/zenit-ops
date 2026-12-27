package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

type syncLogBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncLogBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncLogBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestMainDaemonFlag(t *testing.T) {
	port := reserveEphemeralPort(t)
	dataDir, _ := setupIsolatedMainEnv(t, []string{
		"zenit-ops",
		"-daemon",
		"-host", "127.0.0.1",
		"-port", strconv.Itoa(port),
	}, true)

	stdout, _ := captureOutput(t, func() {
		main()
	})
	if pid, err := daemon.ReadPID(dataDir); err == nil {
		cleanupSpawnedPID(t, dataDir, pid)
	}

	for _, want := range []string{
		"Zenit Ops läuft jetzt im Hintergrund",
		"http://127.0.0.1:" + strconv.Itoa(port),
		"LAN URL (mit Code):",
		"Log-Datei:",
	} {
		if !strings.Contains(stdout, want) {
			t.Errorf("-daemon stdout missing %q:\n%s", want, stdout)
		}
	}
}

func TestRunDaemonLifecycleCommandWave4(t *testing.T) {
	t.Run("empty_data_dir_without_home_returns_1", func(t *testing.T) {
		if runtime.GOOS != "linux" {
			t.Skip("empty HOME UserHomeDir check targets linux")
		}
		t.Setenv("ZENIT_OPS_HOME", "")
		t.Setenv("HOME", "")

		var code int
		_, stderr := captureOutput(t, func() {
			code = runDaemonLifecycleCommand("stop", nil, "")
		})
		if code != 1 {
			t.Fatalf("code = %d, want 1 (stderr=%q)", code, stderr)
		}
		if !strings.Contains(stderr, "Fehler beim Auflösen des Datenverzeichnisses") {
			t.Errorf("expected data dir resolution error on stderr, got: %q", stderr)
		}
	})

	t.Run("restart_when_start_fails_returns_1", func(t *testing.T) {
		dataDir := t.TempDir()
		// A directory at daemon.log makes os.OpenFile fail cleanly without spawning a process.
		if err := os.MkdirAll(filepath.Join(dataDir, "daemon.log"), 0o700); err != nil {
			t.Fatalf("mkdir daemon.log: %v", err)
		}
		port := reserveEphemeralPort(t)

		var code int
		_, stderr := captureOutput(t, func() {
			code = runDaemonLifecycleCommand("restart", []string{"--host", "127.0.0.1", "--port", strconv.Itoa(port)}, dataDir)
		})
		if code != 1 {
			t.Fatalf("code = %d, want 1 (stderr=%q)", code, stderr)
		}
		if !strings.Contains(stderr, "Neustart fehlgeschlagen") {
			t.Errorf("expected restart failure message on stderr, got: %q", stderr)
		}
	})
}

func writeFakeCLIScript(t *testing.T, dir string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell fake CLI script is for unix platforms")
	}
	scriptPath := filepath.Join(dir, "fake-cli.sh")
	script := `#!/bin/sh
export PATH="/usr/bin:/bin"
input="$*"
if [ ! -t 0 ]; then
  stdin_data=$(cat)
  input="$input $stdin_data"
fi
case "$input" in
  *SLEEP_PIPE*)
    if [ -n "$ZENIT_SLEEP_PIDFILE" ]; then
      echo $$ > "$ZENIT_SLEEP_PIDFILE.tmp" && mv "$ZENIT_SLEEP_PIDFILE.tmp" "$ZENIT_SLEEP_PIDFILE"
    fi
    exec sleep 30
    ;;
  *FAIL_JOB*)
    echo "simulated job failure" >&2
    exit 1
    ;;
  *FAIL_PIPE*)
    echo "STATUS: FAILED"
    echo "REASON: Simulated pipeline failure"
    exit 0
    ;;
  *BLOCK_PIPE*)
    if [ -n "$ZENIT_TEST_MARKER" ] && [ ! -f "$ZENIT_TEST_MARKER" ]; then
      : > "$ZENIT_TEST_MARKER"
      echo "STATUS: BLOCKED"
      echo "REASON: Which signing algorithm should be used?"
      exit 0
    fi
    echo "STATUS: DONE"
    echo "SUMMARY: Implemented JWT RS256 authentication endpoint and verified unit tests."
    exit 0
    ;;
  *)
    echo "STATUS: DONE"
    echo "SUMMARY: Completed task cleanly."
    exit 0
    ;;
esac
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake CLI script: %v", err)
	}
	return scriptPath
}

func writePersistedDoneRunFile(t *testing.T, dataDir, filename, runID, wsID, layerDir string) {
	t.Helper()
	dir := filepath.Join(dataDir, "pipelines")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir pipelines dir: %v", err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	runs := []*pipeline.PipelineRun{
		{
			ID:          runID,
			WorkspaceID: wsID,
			Ticket:      "Persisted completed run",
			StartLayer:  "api",
			Status:      pipeline.RunDone,
			MaxHops:     2,
			CreatedAt:   now.Add(-5 * time.Minute),
			UpdatedAt:   now.Add(-1 * time.Minute),
			FinishedAt:  now.Add(-1 * time.Minute),
			LayerOrder:  []string{"api"},
			Layers: map[string]*pipeline.LayerExecution{
				"api": {
					LayerID:    "api",
					LayerName:  "API",
					Status:     pipeline.StateDone,
					Provider:   "custom",
					RepoPath:   layerDir,
					WorkDir:    layerDir,
					Branch:     "feat/test",
					BaseBranch: "main",
					Summary:    "Ready to deploy",
				},
			},
		},
	}
	raw, err := json.MarshalIndent(runs, "", "  ")
	if err != nil {
		t.Fatalf("marshal persisted runs: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, filename), raw, 0o600); err != nil {
		t.Fatalf("write persisted run file %s: %v", filename, err)
	}
}

func doJSONRequest(client *http.Client, method, targetURL string, payload, out any) (int, string, error) {
	var body io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			return 0, "", fmt.Errorf("marshal payload: %w", err)
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, targetURL, body)
	if err != nil {
		return 0, "", fmt.Errorf("build request %s %s: %w", method, targetURL, err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, "", err
	}
	if out != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 && len(bytes.TrimSpace(rawResp)) > 0 {
		if err := json.Unmarshal(rawResp, out); err != nil {
			return resp.StatusCode, string(rawResp), fmt.Errorf("decode response from %s %s: %w", method, targetURL, err)
		}
	}
	return resp.StatusCode, string(rawResp), nil
}

func waitForServerHealth(client *http.Client, baseURL string) error {
	deadline := time.Now().Add(10 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		code, _, err := doJSONRequest(client, http.MethodGet, baseURL+"/api/health", nil, nil)
		if err == nil && code == http.StatusOK {
			return nil
		}
		if err != nil {
			lastErr = err
		} else {
			lastErr = fmt.Errorf("health status %d", code)
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("server did not become healthy: %w", lastErr)
}

func waitForPipelineRunStatus(client *http.Client, baseURL, wsID, runID string, want ...string) (string, error) {
	wantSet := make(map[string]bool, len(want))
	for _, s := range want {
		wantSet[s] = true
	}
	deadline := time.Now().Add(10 * time.Second)
	var lastStatus string
	var lastErr error
	for time.Now().Before(deadline) {
		var resp struct {
			Run struct {
				Status string `json:"status"`
			} `json:"run"`
		}
		code, body, err := doJSONRequest(client, http.MethodGet, baseURL+"/api/workspaces/"+wsID+"/pipeline/"+runID, nil, &resp)
		if err != nil {
			lastErr = err
		} else if code != http.StatusOK {
			lastErr = fmt.Errorf("GET pipeline returned %d: %s", code, body)
		} else {
			lastStatus = resp.Run.Status
			if wantSet[lastStatus] {
				return lastStatus, nil
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return lastStatus, fmt.Errorf("pipeline %s stayed in status %q (want %v, lastErr=%v)", runID, lastStatus, want, lastErr)
}

func waitForJobHistoryStatus(client *http.Client, baseURL, wsID, jobID string, want ...string) (string, error) {
	wantSet := make(map[string]bool, len(want))
	for _, s := range want {
		wantSet[s] = true
	}
	deadline := time.Now().Add(10 * time.Second)
	var lastStatus string
	var lastErr error
	for time.Now().Before(deadline) {
		var resp struct {
			Jobs []struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"jobs"`
		}
		code, body, err := doJSONRequest(client, http.MethodGet, baseURL+"/api/workspaces/"+wsID+"/jobs/history?limit=20", nil, &resp)
		if err != nil {
			lastErr = err
		} else if code != http.StatusOK {
			lastErr = fmt.Errorf("GET job history returned %d: %s", code, body)
		} else {
			for _, j := range resp.Jobs {
				if j.ID == jobID {
					lastStatus = j.Status
					if wantSet[lastStatus] {
						return lastStatus, nil
					}
				}
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return lastStatus, fmt.Errorf("job %s stayed in status %q (want %v, lastErr=%v)", jobID, lastStatus, want, lastErr)
}

func waitForTaskStatus(client *http.Client, baseURL, wsID, taskID string, want tasks.Status) (tasks.Status, error) {
	deadline := time.Now().Add(10 * time.Second)
	var lastStatus tasks.Status
	var lastErr error
	for time.Now().Before(deadline) {
		var resp struct {
			Tasks []tasks.Task `json:"tasks"`
		}
		code, body, err := doJSONRequest(client, http.MethodGet, baseURL+"/api/workspaces/"+wsID+"/tasks", nil, &resp)
		if err != nil {
			lastErr = err
		} else if code != http.StatusOK {
			lastErr = fmt.Errorf("GET tasks returned %d: %s", code, body)
		} else {
			for _, tk := range resp.Tasks {
				if tk.ID == taskID {
					lastStatus = tk.Status
					if lastStatus == want {
						return lastStatus, nil
					}
				}
			}
		}
		time.Sleep(25 * time.Millisecond)
	}
	return lastStatus, fmt.Errorf("task %s stayed in status %q (want %q, lastErr=%v)", taskID, lastStatus, want, lastErr)
}

func waitForPIDFile(path string) (int, error) {
	deadline := time.Now().Add(10 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(path)
		if err == nil {
			pid, parseErr := strconv.Atoi(strings.TrimSpace(string(raw)))
			if parseErr == nil && pid > 0 {
				return pid, nil
			}
			lastErr = parseErr
		} else {
			lastErr = err
		}
		time.Sleep(10 * time.Millisecond)
	}
	return 0, fmt.Errorf("pid file %s not ready: %w", path, lastErr)
}

func waitForProcessAndPipelineAbort(pid int, pipelineFile string) error {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		pidAlive := false
		if pid > 0 {
			err := syscall.Kill(pid, 0)
			if err == nil || errors.Is(err, syscall.EPERM) {
				pidAlive = true
			}
		}
		persistedAbort := false
		if raw, err := os.ReadFile(pipelineFile); err == nil && strings.Contains(string(raw), "Session abgebrochen") {
			persistedAbort = true
		}
		if !pidAlive && persistedAbort {
			return nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return fmt.Errorf("timed out waiting for SLEEP_PIPE pid %d exit and aborted state persistence in %s", pid, pipelineFile)
}

func createAndRunAutomation(client *http.Client, baseURL, wsID string, payload map[string]any) (lastStatus, lastSummary string, err error) {
	var created struct {
		Schedule struct {
			ID string `json:"id"`
		} `json:"schedule"`
	}
	code, body, err := doJSONRequest(client, http.MethodPost, baseURL+"/api/workspaces/"+wsID+"/automations", payload, &created)
	if err != nil {
		return "", "", fmt.Errorf("create automation: %w", err)
	}
	if code != http.StatusCreated || created.Schedule.ID == "" {
		return "", "", fmt.Errorf("create automation status %d: %s", code, body)
	}

	var ran struct {
		Schedule struct {
			LastStatus  string `json:"lastStatus"`
			LastSummary string `json:"lastSummary"`
		} `json:"schedule"`
	}
	code, body, err = doJSONRequest(client, http.MethodPost, baseURL+"/api/workspaces/"+wsID+"/automations/"+created.Schedule.ID+"/run", nil, &ran)
	if err != nil {
		return "", "", fmt.Errorf("run automation: %w", err)
	}
	if code != http.StatusOK {
		return "", "", fmt.Errorf("run automation status %d: %s", code, body)
	}
	return ran.Schedule.LastStatus, ran.Schedule.LastSummary, nil
}

func TestMainServerCallbacksAndLifecycle(t *testing.T) {
	scriptDir := t.TempDir()
	scriptPath := writeFakeCLIScript(t, scriptDir)
	markerPath := filepath.Join(scriptDir, "block.marker")
	sleepPidPath := filepath.Join(scriptDir, "sleep.pid")

	port := reserveEphemeralPort(t)
	closedSSHPort := reserveEphemeralPort(t)
	dataDir, _ := setupIsolatedMainEnv(t, []string{
		"zenit-ops",
		"-port", strconv.Itoa(port),
		"-host", "127.0.0.1",
		"-headless",
	}, true)

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := store.SetCustomProvider(config.CustomProviderConfig{
		Label:               "Fake CLI",
		Command:             scriptPath,
		Args:                []string{},
		NonInteractiveFlags: []string{},
		Env: map[string]string{
			"ZENIT_TEST_MARKER":   markerPath,
			"ZENIT_SLEEP_PIDFILE": sleepPidPath,
		},
	}); err != nil {
		t.Fatalf("SetCustomProvider: %v", err)
	}

	// Legacy .agents/ workspace triggers store.MigrateAllWorkspaces() > 0 during startup.
	migrateDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(migrateDir, ".agents", "rules"), 0o755); err != nil {
		t.Fatalf("mkdir legacy .agents/rules: %v", err)
	}
	if err := os.WriteFile(filepath.Join(migrateDir, ".agents", "rules", "01.md"), []byte("# R1\n"), 0o644); err != nil {
		t.Fatalf("write legacy rule: %v", err)
	}
	if _, err := store.AddWorkspace("LegacyMigrate", migrateDir, "Core", "custom"); err != nil {
		t.Fatalf("AddWorkspace migrate: %v", err)
	}

	noLayersDir := t.TempDir()
	wsNoLayers, err := store.AddWorkspace("NoLayers", noLayersDir, "Core", "custom")
	if err != nil {
		t.Fatalf("AddWorkspace noLayers: %v", err)
	}

	dryDir := t.TempDir()
	wsDeployDry, err := store.AddSolutionWorkspace("DeployDry", "Core", "custom", []config.LayerConfig{
		{
			ID:       "api",
			Name:     "API",
			Path:     dryDir,
			Provider: "custom",
			DeployProfiles: []config.DeployProfile{
				{
					Environment:  "staging",
					Mode:         "gitlab-ci",
					TargetBranch: "main",
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("AddSolutionWorkspace deployDry: %v", err)
	}

	failDir := t.TempDir()
	wsDeployFail, err := store.AddSolutionWorkspace("DeployFail", "Core", "custom", []config.LayerConfig{
		{
			ID:       "api",
			Name:     "API",
			Path:     failDir,
			Provider: "custom",
			DeployProfiles: []config.DeployProfile{
				{
					Environment:  "dev",
					Mode:         "webhook",
					Target:       "ftp://invalid.local/hook",
					TargetBranch: "main",
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("AddSolutionWorkspace deployFail: %v", err)
	}

	pipeDir := t.TempDir()
	wsPipe, err := store.AddSolutionWorkspace("PipeWS", "Core", "custom", []config.LayerConfig{
		{
			ID:       "api",
			Name:     "API",
			Path:     pipeDir,
			Provider: "custom",
		},
	})
	if err != nil {
		t.Fatalf("AddSolutionWorkspace pipe: %v", err)
	}

	sshStore, err := sshclient.NewStore(dataDir)
	if err != nil {
		t.Fatalf("sshclient.NewStore: %v", err)
	}
	sshHost, err := sshStore.Add(sshclient.Host{
		Name:    "k8s-test-node",
		Host:    "127.0.0.1",
		Port:    closedSSHPort,
		User:    "nobody",
		KeyPath: filepath.Join(scriptDir, "nonexistent_key"),
	})
	if err != nil {
		t.Fatalf("sshStore.Add: %v", err)
	}

	// Corrupt file triggers LoadPersistedRuns() warning log while valid run files still load.
	writePersistedDoneRunFile(t, dataDir, "deploy-dry.json", "pipe-dry-001", wsDeployDry.ID, dryDir)
	writePersistedDoneRunFile(t, dataDir, "deploy-fail.json", "pipe-fail-001", wsDeployFail.ID, failDir)
	if err := os.WriteFile(filepath.Join(dataDir, "pipelines", "corrupt.json"), []byte("{invalid"), 0o600); err != nil {
		t.Fatalf("write corrupt pipeline file: %v", err)
	}

	baseURL := "http://127.0.0.1:" + strconv.Itoa(port)
	client := &http.Client{
		Timeout:   15 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}

	logBuf := &syncLogBuffer{}
	log.SetOutput(logBuf)

	driverErrCh := make(chan error, 1)
	sleepPIDCh := make(chan int, 1)
	go func() {
		defer func() {
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		}()
		if err := waitForServerHealth(client, baseURL); err != nil {
			driverErrCh <- err
			return
		}

		// 1. Exercise k8sService SSH lookup closure (miss + hit + reset).
		if code, body, err := doJSONRequest(client, http.MethodPost, baseURL+"/api/k8s/transport", map[string]any{"sshHostId": "missing-host"}, nil); err != nil || code != http.StatusBadRequest {
			driverErrCh <- fmt.Errorf("k8s missing host: code=%d err=%v body=%s", code, err, body)
			return
		}
		if code, body, err := doJSONRequest(client, http.MethodPost, baseURL+"/api/k8s/transport", map[string]any{"sshHostId": sshHost.ID}, nil); err != nil || code != http.StatusOK {
			driverErrCh <- fmt.Errorf("k8s valid host: code=%d err=%v body=%s", code, err, body)
			return
		}
		if code, body, err := doJSONRequest(client, http.MethodPost, baseURL+"/api/k8s/transport", map[string]any{"sshHostId": ""}, nil); err != nil || code != http.StatusOK {
			driverErrCh <- fmt.Errorf("k8s reset host: code=%d err=%v body=%s", code, err, body)
			return
		}

		// 2. Exercise DeployRunner closure: no DONE run, dry-run with layer/tag, and failed deploy.
		status, summary, err := createAndRunAutomation(client, baseURL, wsNoLayers.ID, map[string]any{
			"name":    "DeployNoRun",
			"kind":    "deploy",
			"enabled": false,
		})
		if (err == nil && (status != "error" || !strings.Contains(summary, "kein abgeschlossener Pipeline-Lauf"))) ||
			(err != nil && !strings.Contains(err.Error(), "kein abgeschlossener Pipeline-Lauf")) {
			driverErrCh <- fmt.Errorf("deploy no-run: status=%q summary=%q err=%v", status, summary, err)
			return
		}

		status, summary, err = createAndRunAutomation(client, baseURL, wsDeployDry.ID, map[string]any{
			"name":    "DeployDryRun",
			"kind":    "deploy",
			"enabled": false,
			"layerId": "api",
			"prompt":  "staging:dry-run|v1.2.3",
		})
		if err != nil || status != "ok" || !strings.Contains(summary, "staging (Dry-Run)") || !strings.Contains(summary, "1 OK, 0 Fehler") {
			driverErrCh <- fmt.Errorf("deploy dry-run: status=%q summary=%q err=%v", status, summary, err)
			return
		}

		status, summary, err = createAndRunAutomation(client, baseURL, wsDeployFail.ID, map[string]any{
			"name":    "DeployFail",
			"kind":    "deploy",
			"enabled": false,
			"layerId": "api",
		})
		if (err == nil && (status != "error" || !strings.Contains(summary, "1 Fehler"))) ||
			(err != nil && !strings.Contains(err.Error(), "1 Fehler")) {
			driverErrCh <- fmt.Errorf("deploy fail: status=%q summary=%q err=%v", status, summary, err)
			return
		}

		// 3. Exercise PipelineStarter closure: empty-prompt error path + valid start.
		status, summary, err = createAndRunAutomation(client, baseURL, wsNoLayers.ID, map[string]any{
			"name":    "EmptyLayersPipe",
			"kind":    "pipeline",
			"enabled": false,
		})
		if (err == nil && (status != "error" || !strings.Contains(summary, "pipeline automation requires a non-empty prompt"))) ||
			(err != nil && !strings.Contains(err.Error(), "pipeline automation requires a non-empty prompt")) {
			driverErrCh <- fmt.Errorf("pipeline empty layers: status=%q summary=%q err=%v", status, summary, err)
			return
		}

		status, summary, err = createAndRunAutomation(client, baseURL, wsPipe.ID, map[string]any{
			"name":    "StartAutoPipe",
			"kind":    "pipeline",
			"enabled": false,
			"layerId": "api",
			"prompt":  "Run automated pipeline",
		})
		if err != nil || status != "ok" || !strings.Contains(summary, "gestartet") {
			driverErrCh <- fmt.Errorf("pipeline start auto: status=%q summary=%q err=%v", status, summary, err)
			return
		}
		autoRunID := strings.TrimSpace(strings.TrimPrefix(summary, "Pipeline "))
		if idx := strings.IndexByte(autoRunID, ' '); idx > 0 {
			autoRunID = autoRunID[:idx]
		}
		if autoRunID != "" {
			if _, err := waitForPipelineRunStatus(client, baseURL, wsPipe.ID, autoRunID, "DONE", "FAILED", "ABORTED"); err != nil {
				driverErrCh <- err
				return
			}
		}

		// 4. Exercise wsRunner JobLifecycleCallback (completed + failed).
		for _, tc := range []struct {
			prompt string
			want   string
		}{
			{prompt: "OK_JOB", want: "COMPLETED"},
			{prompt: "FAIL_JOB", want: "FAILED"},
		} {
			var jobResp struct {
				Job struct {
					ID string `json:"id"`
				} `json:"job"`
			}
			code, body, err := doJSONRequest(client, http.MethodPost, baseURL+"/api/workspaces/"+wsNoLayers.ID+"/run", map[string]any{
				"provider": "custom",
				"prompt":   tc.prompt,
			}, &jobResp)
			if err != nil || code != http.StatusAccepted || jobResp.Job.ID == "" {
				driverErrCh <- fmt.Errorf("run job %s: code=%d err=%v body=%s", tc.prompt, code, err, body)
				return
			}
			if _, err := waitForJobHistoryStatus(client, baseURL, wsNoLayers.ID, jobResp.Job.ID, tc.want); err != nil {
				driverErrCh <- err
				return
			}
		}

		// 5. Exercise Pipeline RunLifecycleCallback: BLOCKED -> respond -> DONE (with LTM sync), FAILED, and active run aborted on SIGTERM.
		var blockResp struct {
			Run struct {
				ID string `json:"id"`
			} `json:"run"`
		}
		if code, body, err := doJSONRequest(client, http.MethodPost, baseURL+"/api/workspaces/"+wsPipe.ID+"/pipeline/start", map[string]any{
			"ticket":     "BLOCK_PIPE",
			"startLayer": "api",
		}, &blockResp); err != nil || code != http.StatusAccepted || blockResp.Run.ID == "" {
			driverErrCh <- fmt.Errorf("start BLOCK_PIPE: code=%d err=%v body=%s", code, err, body)
			return
		}
		if _, err := waitForPipelineRunStatus(client, baseURL, wsPipe.ID, blockResp.Run.ID, "BLOCKED"); err != nil {
			driverErrCh <- err
			return
		}
		if code, body, err := doJSONRequest(client, http.MethodPost, baseURL+"/api/workspaces/"+wsPipe.ID+"/pipeline/"+blockResp.Run.ID+"/respond", map[string]any{
			"layerId": "api",
			"answer":  "Use JWT RS256 signing keys for all tokens.",
		}, nil); err != nil || code < 200 || code >= 300 {
			driverErrCh <- fmt.Errorf("respond BLOCK_PIPE: code=%d err=%v body=%s", code, err, body)
			return
		}
		if _, err := waitForPipelineRunStatus(client, baseURL, wsPipe.ID, blockResp.Run.ID, "DONE"); err != nil {
			driverErrCh <- err
			return
		}

		var failPipeResp struct {
			Run struct {
				ID string `json:"id"`
			} `json:"run"`
		}
		if code, body, err := doJSONRequest(client, http.MethodPost, baseURL+"/api/workspaces/"+wsPipe.ID+"/pipeline/start", map[string]any{
			"ticket":     "FAIL_PIPE",
			"startLayer": "api",
		}, &failPipeResp); err != nil || code != http.StatusAccepted || failPipeResp.Run.ID == "" {
			driverErrCh <- fmt.Errorf("start FAIL_PIPE: code=%d err=%v body=%s", code, err, body)
			return
		}
		if _, err := waitForPipelineRunStatus(client, baseURL, wsPipe.ID, failPipeResp.Run.ID, "FAILED"); err != nil {
			driverErrCh <- err
			return
		}

		var sleepPipeResp struct {
			Run struct {
				ID string `json:"id"`
			} `json:"run"`
		}
		if code, body, err := doJSONRequest(client, http.MethodPost, baseURL+"/api/workspaces/"+wsPipe.ID+"/pipeline/start", map[string]any{
			"ticket":     "SLEEP_PIPE",
			"startLayer": "api",
		}, &sleepPipeResp); err != nil || code != http.StatusAccepted || sleepPipeResp.Run.ID == "" {
			driverErrCh <- fmt.Errorf("start SLEEP_PIPE: code=%d err=%v body=%s", code, err, body)
			return
		}
		if _, err := waitForPipelineRunStatus(client, baseURL, wsPipe.ID, sleepPipeResp.Run.ID, "RUNNING"); err != nil {
			driverErrCh <- err
			return
		}
		sleepPID, err := waitForPIDFile(sleepPidPath)
		if err != nil {
			driverErrCh <- err
			return
		}
		sleepPIDCh <- sleepPID

		driverErrCh <- nil
	}()

	captureOutput(t, func() {
		main()
	})

	if err := <-driverErrCh; err != nil {
		t.Fatalf("lifecycle driver failed: %v\nlogs:\n%s", err, logBuf.String())
	}

	logs := logBuf.String()
	for _, want := range []string{
		"Automatische Agent-Migration (.agent/)",
		"Persistierte Pipeline-Runs konnten nicht vollständig geladen werden",
		"Beende Server",
		"aktive Pipeline(s) sauber angehalten",
	} {
		if !strings.Contains(logs, want) {
			t.Errorf("logs missing %q:\n%s", want, logs)
		}
	}

	if _, err := os.Stat(filepath.Join(migrateDir, ".agent", "rules", "01.md")); err != nil {
		t.Errorf("expected migrated .agent/rules/01.md: %v", err)
	}
	if _, err := os.Stat(config.MemoryFilePath(pipeDir)); err != nil {
		t.Errorf("expected synced memory markdown at %s: %v", config.MemoryFilePath(pipeDir), err)
	}
	if err := waitForProcessAndPipelineAbort(<-sleepPIDCh, filepath.Join(dataDir, "pipelines", wsPipe.ID+".json")); err != nil {
		t.Errorf("wait for shutdown drain: %v", err)
	}
}

func TestMainJobLifecycleCompletedTransitionsTaskToReview(t *testing.T) {
	scriptDir := t.TempDir()
	scriptPath := writeFakeCLIScript(t, scriptDir)

	port := reserveEphemeralPort(t)
	dataDir, _ := setupIsolatedMainEnv(t, []string{
		"zenit-ops",
		"-port", strconv.Itoa(port),
		"-host", "127.0.0.1",
		"-headless",
	}, true)

	store, err := config.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if err := store.SetCustomProvider(config.CustomProviderConfig{
		Label:               "Fake CLI",
		Command:             scriptPath,
		Args:                []string{},
		NonInteractiveFlags: []string{},
	}); err != nil {
		t.Fatalf("SetCustomProvider: %v", err)
	}
	wsDir := t.TempDir()
	ws, err := store.AddWorkspace("TaskCallbackWS", wsDir, "Core", "custom")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	baseURL := "http://127.0.0.1:" + strconv.Itoa(port)
	client := &http.Client{
		Timeout:   15 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}

	logBuf := &syncLogBuffer{}
	log.SetOutput(logBuf)

	driverErrCh := make(chan error, 1)
	go func() {
		defer func() {
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		}()
		if err := waitForServerHealth(client, baseURL); err != nil {
			driverErrCh <- err
			return
		}

		var created tasks.Task
		code, body, err := doJSONRequest(client, http.MethodPost, baseURL+"/api/workspaces/"+ws.ID+"/tasks", map[string]any{
			"title": "Verify COMPLETED moves task to review",
		}, &created)
		if err != nil || code != http.StatusCreated || created.ID == "" {
			driverErrCh <- fmt.Errorf("create task: code=%d err=%v body=%s", code, err, body)
			return
		}

		var launched struct {
			Task tasks.Task `json:"task"`
			Job  struct {
				ID string `json:"id"`
			} `json:"job"`
		}
		code, body, err = doJSONRequest(client, http.MethodPost, baseURL+"/api/workspaces/"+ws.ID+"/tasks/"+created.ID+"/launch", map[string]any{
			"mode": "agent",
		}, &launched)
		if err != nil || code != http.StatusAccepted || launched.Job.ID == "" {
			driverErrCh <- fmt.Errorf("launch task: code=%d err=%v body=%s", code, err, body)
			return
		}
		if launched.Task.JobID != launched.Job.ID || launched.Task.Status != tasks.StatusInProgress {
			driverErrCh <- fmt.Errorf("launched task unexpected state: jobID=%q status=%q wantJobID=%q", launched.Task.JobID, launched.Task.Status, launched.Job.ID)
			return
		}

		if _, err := waitForJobHistoryStatus(client, baseURL, ws.ID, launched.Job.ID, "COMPLETED"); err != nil {
			driverErrCh <- err
			return
		}
		if _, err := waitForTaskStatus(client, baseURL, ws.ID, created.ID, tasks.StatusReview); err != nil {
			driverErrCh <- err
			return
		}

		driverErrCh <- nil
	}()

	captureOutput(t, func() {
		main()
	})

	if err := <-driverErrCh; err != nil {
		t.Fatalf("completed task callback driver failed: %v\nlogs:\n%s", err, logBuf.String())
	}
}
