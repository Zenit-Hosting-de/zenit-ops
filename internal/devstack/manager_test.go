package devstack

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestDiscoverServices_RealisticMonorepoAndLayers(t *testing.T) {
	root := t.TempDir()

	// 1. Angular frontend in frontend/ with pnpm-lock.yaml
	frontendDir := filepath.Join(root, "frontend")
	if err := os.MkdirAll(frontendDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(frontendDir, "pnpm-lock.yaml"), "lockfileVersion: '9.0'\n")
	mustWriteFile(t, filepath.Join(frontendDir, "package.json"), `{
  "name": "zenit-web",
  "scripts": {
    "start": "ng serve",
    "build": "ng build"
  },
  "dependencies": {
    "@angular/core": "^19.0.0"
  }
}`)

	// 2. Go backend in root with cmd/api/main.go
	apiDir := filepath.Join(root, "cmd", "api")
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(root, "go.mod"), "module example.com/acme/backend\n\ngo 1.24.0\n")
	mustWriteFile(t, filepath.Join(apiDir, "main.go"), `package main
import "net/http"
func main() {
	_ = http.ListenAndServe(":8090", nil)
}
`)

	// 3. Separate Python FastAPI layer
	pyDir := filepath.Join(root, "ml-service")
	if err := os.MkdirAll(filepath.Join(pyDir, "app"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(pyDir, "pyproject.toml"), "[project]\nname = \"ml\"\ndependencies = [\"fastapi\", \"uvicorn\"]\n")
	mustWriteFile(t, filepath.Join(pyDir, "app", "main.py"), "app = None\n")

	// 4. Separate Rust web layer
	rustDir := filepath.Join(root, "edge-proxy")
	if err := os.MkdirAll(filepath.Join(rustDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(rustDir, "Cargo.toml"), "[package]\nname = \"edge-proxy\"\n[dependencies]\naxum = \"0.7\"\n")
	mustWriteFile(t, filepath.Join(rustDir, "src", "main.rs"), "fn main() {}\n")

	// 5. Separate Makefile-only layer
	makeDir := filepath.Join(root, "tools-server")
	if err := os.MkdirAll(makeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(makeDir, "Makefile"), "dev:\n\t@echo running\n")

	ws := config.Workspace{
		ID:   "ws-demo",
		Name: "Demo Monorepo",
		Path: root,
		Layers: []config.LayerConfig{
			// Duplicate path of frontend/ to verify deduplication
			{ID: "web-layer", Name: "Web", Path: frontendDir, Role: "frontend"},
			{ID: "ml-layer", Name: "ML", Path: pyDir, Role: "backend"},
			{ID: "rust-layer", Name: "Edge", Path: rustDir, Role: "backend"},
			{ID: "make-layer", Name: "Tools", Path: makeDir, Role: "backend"},
		},
	}

	services := DiscoverServices(ws)
	if len(services) != 5 {
		t.Fatalf("expected 5 discovered services, got %d: %+v", len(services), services)
	}

	// Verify deterministic IDs across repeated calls
	servicesAgain := DiscoverServices(ws)
	for i := range services {
		if services[i].ID != servicesAgain[i].ID {
			t.Fatalf("non-deterministic ID at index %d: %q vs %q", i, services[i].ID, servicesAgain[i].ID)
		}
		if !strings.HasPrefix(services[i].ID, "svc-") {
			t.Errorf("expected svc- prefix on ID %q", services[i].ID)
		}
		if !services[i].AutoDiscovered {
			t.Errorf("expected AutoDiscovered=true for %+v", services[i])
		}
		if services[i].WorkspaceID != ws.ID {
			t.Errorf("expected WorkspaceID=%q, got %q", ws.ID, services[i].WorkspaceID)
		}
		if services[i].Evidence == "" {
			t.Errorf("expected non-empty Evidence for %+v", services[i])
		}
	}

	byCmd := make(map[string]ServiceSpec, len(services))
	for _, s := range services {
		byCmd[s.Command] = s
	}

	ang, ok := byCmd["pnpm run start"]
	if !ok {
		t.Fatalf("expected Angular pnpm command in %+v", services)
	}
	if ang.Port != 4200 || ang.HealthURL != "http://127.0.0.1:4200" || ang.Category != "frontend" {
		t.Errorf("unexpected Angular service spec: %+v", ang)
	}

	goSvc, ok := byCmd["go run ./cmd/api"]
	if !ok {
		t.Fatalf("expected Go cmd/api command in %+v", services)
	}
	if goSvc.Port != 8090 || goSvc.HealthURL != "http://127.0.0.1:8090" || goSvc.Category != "backend" {
		t.Errorf("unexpected Go service spec: %+v", goSvc)
	}

	pySvc, ok := byCmd["uvicorn app.main:app --reload"]
	if !ok {
		t.Fatalf("expected FastAPI uvicorn command in %+v", services)
	}
	if pySvc.Port != 8000 || pySvc.HealthURL != "http://127.0.0.1:8000" {
		t.Errorf("unexpected Python service spec: %+v", pySvc)
	}

	rustSvc, ok := byCmd["cargo run"]
	if !ok {
		t.Fatalf("expected Rust cargo run command in %+v", services)
	}
	if rustSvc.Port != 8080 || rustSvc.HealthURL != "http://127.0.0.1:8080" {
		t.Errorf("unexpected Rust service spec: %+v", rustSvc)
	}

	makeSvc, ok := byCmd["make dev"]
	if !ok {
		t.Fatalf("expected Makefile dev command in %+v", services)
	}
	if makeSvc.WorkingDir != filepath.Clean(makeDir) {
		t.Errorf("unexpected Makefile workingDir: %q", makeSvc.WorkingDir)
	}
}

func TestCustomServiceCRUD_PersistsAcrossReload(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	ws := config.Workspace{
		ID:   "ws-crud",
		Name: "CRUD Workspace",
		Path: wsDir,
	}

	mgr := NewManager(dataDir, nil)

	// Empty snapshot must have non-nil slices
	snap := mgr.Snapshot(ws)
	if snap.Services == nil || snap.Ports == nil {
		t.Fatalf("expected non-nil slices in empty snapshot, got %+v", snap)
	}

	// Validation checks
	if _, err := mgr.SaveCustomService(ws, CreateServiceRequest{Command: "echo hi"}); err == nil {
		t.Fatal("expected error for missing Name")
	}
	if _, err := mgr.SaveCustomService(ws, CreateServiceRequest{Name: "Worker"}); err == nil {
		t.Fatal("expected error for missing Command")
	}

	// Create custom service (WorkingDir omitted -> defaults to ws.Path)
	rt, err := mgr.SaveCustomService(ws, CreateServiceRequest{
		Name:     "Background Worker",
		Category: "worker",
		Command:  "echo worker-ready && sleep 5",
		Port:     9191,
		Env:      map[string]string{"WORKER_ENV": "test"},
	})
	if err != nil {
		t.Fatalf("SaveCustomService failed: %v", err)
	}
	if rt.Spec.WorkingDir != filepath.Clean(wsDir) {
		t.Errorf("expected default WorkingDir %q, got %q", wsDir, rt.Spec.WorkingDir)
	}
	if rt.Spec.AutoDiscovered {
		t.Errorf("expected AutoDiscovered=false")
	}
	serviceID := rt.Spec.ID

	// Verify persisted file exists with 0600 permissions
	persistedPath := filepath.Join(dataDir, "devstack", "ws-crud.json")
	info, err := os.Stat(persistedPath)
	if err != nil {
		t.Fatalf("expected persisted custom services JSON at %s: %v", persistedPath, err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("expected 0600 file permissions, got %o", info.Mode().Perm())
	}

	// Reload in a brand-new Manager instance
	mgrReloaded := NewManager(dataDir, nil)
	snapReloaded := mgrReloaded.Snapshot(ws)
	if len(snapReloaded.Services) != 1 {
		t.Fatalf("expected 1 service after reload, got %d", len(snapReloaded.Services))
	}
	got := snapReloaded.Services[0].Spec
	if got.ID != serviceID || got.Name != "Background Worker" || got.Port != 9191 || got.Env["WORKER_ENV"] != "test" {
		t.Errorf("unexpected reloaded spec: %+v", got)
	}

	// Update existing service by ID
	updated, err := mgrReloaded.SaveCustomService(ws, CreateServiceRequest{
		ID:      serviceID,
		Name:    "Background Worker v2",
		Command: "echo v2",
		Port:    9192,
	})
	if err != nil {
		t.Fatalf("update SaveCustomService failed: %v", err)
	}
	if updated.Spec.ID != serviceID || updated.Spec.Name != "Background Worker v2" || updated.Spec.Port != 9192 {
		t.Errorf("unexpected updated spec: %+v", updated.Spec)
	}

	// Delete custom service and confirm persistence across reload
	if err := mgrReloaded.DeleteCustomService(ws, serviceID); err != nil {
		t.Fatalf("DeleteCustomService failed: %v", err)
	}
	mgrAfterDelete := NewManager(dataDir, nil)
	snapAfterDelete := mgrAfterDelete.Snapshot(ws)
	if len(snapAfterDelete.Services) != 0 {
		t.Fatalf("expected 0 services after delete+reload, got %d", len(snapAfterDelete.Services))
	}
}

func TestManagerLifecycle_StartLogsHealthRestartStopAndGlobalShutdown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test script uses POSIX sh")
	}

	dataDir := t.TempDir()
	wsDir := t.TempDir()
	ws := config.Workspace{
		ID:   "ws-live",
		Name: "Live Workspace",
		Path: wsDir,
	}

	// Spin up an httptest server to act as the HealthURL target + occupied port
	healthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer healthSrv.Close()

	u, err := url.Parse(healthSrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	_, portStr, err := net.SplitHostPort(u.Host)
	if err != nil {
		t.Fatal(err)
	}
	healthPort, err := strconv.Atoi(portStr)
	if err != nil {
		t.Fatal(err)
	}

	// Verify ProbePort and ProbeHealthURL directly
	if !ProbePort(healthPort, 300*time.Millisecond) {
		t.Fatalf("expected ProbePort(%d) to be true", healthPort)
	}
	okHealth, latencyMs := ProbeHealthURL(context.Background(), healthSrv.URL)
	if !okHealth || latencyMs < 0 {
		t.Fatalf("expected ProbeHealthURL ok=true, got ok=%v latency=%d", okHealth, latencyMs)
	}

	eventBus := bus.New(filepath.Join(dataDir, "bus"))
	mgr := NewManager(dataDir, eventBus)
	defer mgr.StopAllGlobal()

	// Save custom service whose HealthURL points to healthSrv
	saved, err := mgr.SaveCustomService(ws, CreateServiceRequest{
		ID:        "svc-test-api",
		Name:      "Test API",
		Category:  "backend",
		Command:   `echo "server boot info"; echo "warn: cache cold"; echo "ERROR: transient db failure" >&2; sleep 30`,
		Port:      healthPort,
		HealthURL: healthSrv.URL,
	})
	if err != nil {
		t.Fatalf("SaveCustomService failed: %v", err)
	}

	// Before starting: port is in use externally -> PortConflict must be true
	snapStopped := mgr.Snapshot(ws)
	if len(snapStopped.Services) != 1 {
		t.Fatalf("expected 1 service, got %d", len(snapStopped.Services))
	}
	if !snapStopped.Services[0].PortInUse || !snapStopped.Services[0].PortConflict {
		t.Errorf("expected PortInUse=true and PortConflict=true when stopped, got %+v", snapStopped.Services[0])
	}

	// Start the service
	rt, err := mgr.Start(ws, saved.Spec.ID)
	if err != nil {
		t.Fatalf("Start failed: %v", err)
	}
	if rt.PID <= 0 || rt.Status != "running" {
		t.Fatalf("expected running process with PID > 0, got %+v", rt)
	}
	firstPID := rt.PID

	// Wait briefly for stdout/stderr lines to be captured
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		logs := mgr.Logs(ws.ID, saved.Spec.ID, 50)
		if len(logs) >= 4 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}

	logs := mgr.Logs(ws.ID, saved.Spec.ID, 50)
	if len(logs) < 4 {
		t.Fatalf("expected >=4 captured log lines (system + 3 output lines), got %d: %+v", len(logs), logs)
	}

	hasStdoutInfo := false
	hasWarn := false
	hasStderrErr := false
	for _, l := range logs {
		if l.Stream == "stdout" && l.Level == "info" && strings.Contains(l.Text, "server boot info") {
			hasStdoutInfo = true
		}
		if l.Level == "warn" && strings.Contains(l.Text, "cache cold") {
			hasWarn = true
		}
		if l.Stream == "stderr" && l.Level == "error" && strings.Contains(l.Text, "transient db failure") {
			hasStderrErr = true
		}
	}
	if !hasStdoutInfo || !hasWarn || !hasStderrErr {
		t.Errorf("missing expected classified logs (info=%v warn=%v err=%v): %+v", hasStdoutInfo, hasWarn, hasStderrErr, logs)
	}

	// Snapshot should report healthy status via HealthURL probe + accurate counts
	snapRunning := mgr.Snapshot(ws)
	if snapRunning.RunningCount != 1 || snapRunning.HealthyCount != 1 {
		t.Errorf("expected RunningCount=1 HealthyCount=1, got %+v", snapRunning)
	}
	if snapRunning.ErrorCount < 1 {
		t.Errorf("expected ErrorCount >= 1, got %d", snapRunning.ErrorCount)
	}
	svcRT := snapRunning.Services[0]
	if svcRT.Status != "healthy" || !svcRT.HealthOK || svcRT.PortConflict {
		t.Errorf("expected healthy runtime without PortConflict, got %+v", svcRT)
	}
	if svcRT.WarnCount < 1 || svcRT.ErrorCount < 1 {
		t.Errorf("expected WarnCount>=1 and ErrorCount>=1, got warn=%d err=%d", svcRT.WarnCount, svcRT.ErrorCount)
	}

	// Event bus should have recorded devstack events
	busEvents := eventBus.History(ws.ID, 50)
	if len(busEvents) == 0 {
		t.Errorf("expected devstack events published to event bus")
	}

	// Restart should stop old PID and launch a new PID
	restarted, err := mgr.Restart(ws, saved.Spec.ID)
	if err != nil {
		t.Fatalf("Restart failed: %v", err)
	}
	if restarted.PID <= 0 || restarted.PID == firstPID {
		t.Errorf("expected new PID after Restart (old=%d, new=%d)", firstPID, restarted.PID)
	}
	if processAlive(firstPID) {
		t.Errorf("expected previous PID %d to be terminated after Restart", firstPID)
	}

	// Stop should cleanly terminate the restarted process
	stoppedRT, err := mgr.Stop(ws.ID, saved.Spec.ID)
	if err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if stoppedRT.Status != "stopped" || stoppedRT.PID != 0 {
		t.Errorf("expected stopped runtime, got %+v", stoppedRT)
	}
	if processAlive(restarted.PID) {
		t.Errorf("expected PID %d to be terminated after Stop", restarted.PID)
	}

	// Test StopAllGlobal across two workspaces
	ws2 := config.Workspace{ID: "ws-live-2", Name: "Live Workspace 2", Path: wsDir}
	svc2, err := mgr.SaveCustomService(ws2, CreateServiceRequest{
		ID:      "svc-sleeper",
		Name:    "Sleeper",
		Command: "sleep 30",
	})
	if err != nil {
		t.Fatal(err)
	}
	rt1, err := mgr.Start(ws, saved.Spec.ID)
	if err != nil {
		t.Fatal(err)
	}
	rt2, err := mgr.Start(ws2, svc2.Spec.ID)
	if err != nil {
		t.Fatal(err)
	}

	mgr.StopAllGlobal()

	if processAlive(rt1.PID) {
		t.Errorf("expected ws1 PID %d terminated after StopAllGlobal", rt1.PID)
	}
	if processAlive(rt2.PID) {
		t.Errorf("expected ws2 PID %d terminated after StopAllGlobal", rt2.PID)
	}
	if snap1 := mgr.Snapshot(ws); snap1.RunningCount != 0 {
		t.Errorf("expected 0 running in ws1 after StopAllGlobal, got %d", snap1.RunningCount)
	}
	if snap2 := mgr.Snapshot(ws2); snap2.RunningCount != 0 {
		t.Errorf("expected 0 running in ws2 after StopAllGlobal, got %d", snap2.RunningCount)
	}
}

func TestRingBufferCapAndRecentErrorLogs(t *testing.T) {
	mgr := NewManager(t.TempDir(), nil)
	wsID := "ws-logs"
	svcID := "svc-noisy"

	// Non-existent service returns empty non-nil slices
	if logs := mgr.Logs(wsID, svcID, 10); logs == nil || len(logs) != 0 {
		t.Fatalf("expected non-nil empty Logs slice, got %#v", logs)
	}
	if errs := mgr.RecentErrorLogs(wsID, svcID, 10); errs == nil || len(errs) != 0 {
		t.Fatalf("expected non-nil empty RecentErrorLogs slice, got %#v", errs)
	}

	svc := &managedService{
		spec:   ServiceSpec{ID: svcID, WorkspaceID: wsID, Name: "Noisy"},
		status: "running",
	}
	for i := 0; i < 650; i++ {
		level := "info"
		text := fmt.Sprintf("info line %d", i)
		if i == 300 || i == 420 || i == 510 {
			level = "error"
			text = fmt.Sprintf("fatal panic at step %d", i)
		}
		appendLogLocked(svc, LogLine{
			Timestamp: time.Now().UTC(),
			Stream:    "stdout",
			Text:      text,
			Level:     level,
		})
	}
	mgr.mu.Lock()
	mgr.services[serviceKey{wsID: wsID, serviceID: svcID}] = svc
	mgr.mu.Unlock()

	all := mgr.Logs(wsID, svcID, 1000)
	if len(all) != maxLogLines {
		t.Fatalf("expected ring buffer capped at %d lines, got %d", maxLogLines, len(all))
	}
	if all[0].Text != "info line 150" || all[len(all)-1].Text != "info line 649" {
		t.Errorf("unexpected ring buffer range: first=%q last=%q", all[0].Text, all[len(all)-1].Text)
	}

	// RecentErrorLogs with small limit must include all 3 errors + latest tail in chronological order
	focused := mgr.RecentErrorLogs(wsID, svcID, 10)
	if len(focused) != 10 {
		t.Fatalf("expected 10 focused lines, got %d", len(focused))
	}
	foundErrors := 0
	for _, l := range focused {
		if l.Level == "error" {
			foundErrors++
		}
	}
	if foundErrors != 3 {
		t.Errorf("expected all 3 error lines preserved in RecentErrorLogs, got %d: %+v", foundErrors, focused)
	}
	if focused[len(focused)-1].Text != "info line 649" {
		t.Errorf("expected latest tail line at end of RecentErrorLogs, got %q", focused[len(focused)-1].Text)
	}
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func processAlive(pid int) bool {
	return isProcessAlive(pid)
}

func TestBuildCommandEnv_DotEnvPrecedenceAndDedup(t *testing.T) {
	wsDir := t.TempDir()
	workDir := filepath.Join(wsDir, "apps", "web")

	mustWriteFile(t, filepath.Join(wsDir, ".env"), "SHARED=ws_env\nWS_ONLY=from_ws\nOVERRIDE_ME=ws_env\n")
	mustWriteFile(t, filepath.Join(wsDir, ".env.local"), "SHARED=ws_local\nWS_LOCAL_ONLY=1\n")
	mustWriteFile(t, filepath.Join(workDir, ".env"), "SHARED=wd_env\nWD_ONLY=from_wd\nMULTILINE=\"line1\nline2\"\n")
	mustWriteFile(t, filepath.Join(workDir, ".env.local"), "SHARED=wd_local\nOVERRIDE_ME=wd_local\n")

	t.Setenv("SHARED", "from_os")
	t.Setenv("OS_ONLY", "keep_os")

	envSlice := buildCommandEnv(workDir, wsDir, map[string]string{
		"OVERRIDE_ME": "from_spec",
		"SPEC_ONLY":   "spec_val",
	})

	seen := make(map[string]int, len(envSlice))
	vals := make(map[string]string, len(envSlice))
	for _, kv := range envSlice {
		idx := strings.IndexByte(kv, '=')
		if idx <= 0 {
			continue
		}
		k, v := kv[:idx], kv[idx+1:]
		seen[k]++
		vals[k] = v
	}

	for _, key := range []string{"SHARED", "OVERRIDE_ME", "WS_ONLY", "WD_ONLY", "SPEC_ONLY", "OS_ONLY"} {
		if seen[key] != 1 {
			t.Errorf("key %q appeared %d times in env slice, want exactly 1", key, seen[key])
		}
	}

	want := map[string]string{
		"SHARED":        "wd_local",
		"OVERRIDE_ME":   "from_spec",
		"WS_ONLY":       "from_ws",
		"WS_LOCAL_ONLY": "1",
		"WD_ONLY":       "from_wd",
		"MULTILINE":     "line1\nline2",
		"SPEC_ONLY":     "spec_val",
		"OS_ONLY":       "keep_os",
	}
	for k, w := range want {
		if got := vals[k]; got != w {
			t.Errorf("env[%q] = %q, want %q", k, got, w)
		}
	}

	// Verify live spawned process receives merged .env + spec.Env variables
	if runtime.GOOS != "windows" {
		mgr := NewManager(t.TempDir(), nil)
		defer mgr.StopAllGlobal()
		ws := config.Workspace{ID: "ws-env-live", Name: "EnvLive", Path: wsDir}
		saved, err := mgr.SaveCustomService(ws, CreateServiceRequest{
			ID:         "svc-env-echo",
			Name:       "Env Echo",
			WorkingDir: workDir,
			Command:    `printf "ENVCHECK=%s|%s|%s|%s\n" "$SHARED" "$OVERRIDE_ME" "$WS_ONLY" "$WD_ONLY"`,
			Env:        map[string]string{"OVERRIDE_ME": "from_spec"},
		})
		if err != nil {
			t.Fatalf("SaveCustomService: %v", err)
		}
		if _, err := mgr.Start(ws, saved.Spec.ID); err != nil {
			t.Fatalf("Start: %v", err)
		}
		deadline := time.Now().Add(3 * time.Second)
		found := false
		for time.Now().Before(deadline) {
			for _, l := range mgr.Logs(ws.ID, saved.Spec.ID, 50) {
				if strings.Contains(l.Text, "ENVCHECK=wd_local|from_spec|from_ws|from_wd") {
					found = true
					break
				}
			}
			if found {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if !found {
			t.Fatalf("expected spawned process to inherit .env/.env.local + spec.Env, logs=%+v", mgr.Logs(ws.ID, saved.Spec.ID, 50))
		}
	}
}

func TestRestartPolicy_BackoffAutoRestartAndStopCancel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell test script uses POSIX sh")
	}

	wsDir := t.TempDir()
	dataDir := t.TempDir()
	ws := config.Workspace{ID: "ws-restart", Name: "Restart", Path: wsDir}

	mgr := NewManager(dataDir, nil)
	mgr.restartBaseDelay = 25 * time.Millisecond
	mgr.restartMaxDelay = 75 * time.Millisecond
	mgr.restartResetWindow = 10 * time.Second
	defer mgr.StopAllGlobal()

	// Verify exponential backoff computation & cap
	if d := mgr.computeRestartBackoff(1); d != 25*time.Millisecond {
		t.Errorf("backoff(1) = %v, want 25ms", d)
	}
	if d := mgr.computeRestartBackoff(2); d != 50*time.Millisecond {
		t.Errorf("backoff(2) = %v, want 50ms", d)
	}
	if d := mgr.computeRestartBackoff(3); d != 75*time.Millisecond {
		t.Errorf("backoff(3) = %v, want 75ms (capped)", d)
	}

	// 1. on-failure with MaxRestarts=2 crashes -> restarts twice then stops in crashed state
	crashSvc, err := mgr.SaveCustomService(ws, CreateServiceRequest{
		ID:            "svc-crash-loop",
		Name:          "Crash Loop",
		Command:       "echo boom && exit 1",
		RestartPolicy: "on-failure",
		MaxRestarts:   2,
	})
	if err != nil {
		t.Fatalf("SaveCustomService crash-loop: %v", err)
	}
	if _, err := mgr.Start(ws, crashSvc.Spec.ID); err != nil {
		t.Fatalf("Start crash-loop: %v", err)
	}

	deadline := time.Now().Add(4 * time.Second)
	var finalRT ServiceRuntime
	for time.Now().Before(deadline) {
		snap := mgr.Snapshot(ws)
		for _, rt := range snap.Services {
			if rt.Spec.ID == crashSvc.Spec.ID {
				finalRT = rt
			}
		}
		if finalRT.Status == "crashed" && finalRT.RestartCount == 2 {
			// Ensure no further restart is scheduled
			time.Sleep(120 * time.Millisecond)
			snap2 := mgr.Snapshot(ws)
			for _, rt := range snap2.Services {
				if rt.Spec.ID == crashSvc.Spec.ID {
					finalRT = rt
				}
			}
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if finalRT.Status != "crashed" || finalRT.RestartCount != 2 {
		t.Fatalf("expected on-failure service to reach crashed with RestartCount=2, got %+v", finalRT)
	}

	// 2. on-failure with exit 0 -> does NOT restart
	cleanSvc, err := mgr.SaveCustomService(ws, CreateServiceRequest{
		ID:            "svc-clean-exit",
		Name:          "Clean Exit",
		Command:       "echo done && exit 0",
		RestartPolicy: "on-failure",
		MaxRestarts:   3,
	})
	if err != nil {
		t.Fatalf("SaveCustomService clean-exit: %v", err)
	}
	if _, err := mgr.Start(ws, cleanSvc.Spec.ID); err != nil {
		t.Fatalf("Start clean-exit: %v", err)
	}
	time.Sleep(150 * time.Millisecond)
	for _, rt := range mgr.Snapshot(ws).Services {
		if rt.Spec.ID == cleanSvc.Spec.ID {
			if rt.Status != "stopped" || rt.RestartCount != 0 {
				t.Errorf("expected on-failure exit 0 to stay stopped with RestartCount=0, got %+v", rt)
			}
		}
	}

	// 3. always with exit 0 -> restarts up to MaxRestarts
	alwaysSvc, err := mgr.SaveCustomService(ws, CreateServiceRequest{
		ID:            "svc-always",
		Name:          "Always Restart",
		Command:       "echo tick && exit 0",
		RestartPolicy: "always",
		MaxRestarts:   2,
	})
	if err != nil {
		t.Fatalf("SaveCustomService always: %v", err)
	}
	if _, err := mgr.Start(ws, alwaysSvc.Spec.ID); err != nil {
		t.Fatalf("Start always: %v", err)
	}
	deadline = time.Now().Add(4 * time.Second)
	var alwaysRT ServiceRuntime
	for time.Now().Before(deadline) {
		for _, rt := range mgr.Snapshot(ws).Services {
			if rt.Spec.ID == alwaysSvc.Spec.ID {
				alwaysRT = rt
			}
		}
		if alwaysRT.Status == "stopped" && alwaysRT.RestartCount == 2 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if alwaysRT.RestartCount != 2 {
		t.Fatalf("expected always service to reach RestartCount=2, got %+v", alwaysRT)
	}

	// 4. Stop cancels pending restart timer
	mgrCancel := NewManager(t.TempDir(), nil)
	mgrCancel.restartBaseDelay = 2 * time.Second
	mgrCancel.restartMaxDelay = 4 * time.Second
	defer mgrCancel.StopAllGlobal()

	cancelSvc, err := mgrCancel.SaveCustomService(ws, CreateServiceRequest{
		ID:            "svc-cancel-backoff",
		Name:          "Cancel Backoff",
		Command:       "exit 1",
		RestartPolicy: "on-failure",
		MaxRestarts:   5,
		DependsOn:     []string{"svc-clean-exit"},
		Disabled:      false,
	})
	if err != nil {
		t.Fatalf("SaveCustomService cancel-backoff: %v", err)
	}
	if _, err := mgrCancel.Start(ws, cancelSvc.Spec.ID); err != nil {
		t.Fatalf("Start cancel-backoff: %v", err)
	}
	time.Sleep(80 * time.Millisecond)
	stoppedRT, err := mgrCancel.Stop(ws.ID, cancelSvc.Spec.ID)
	if err != nil {
		t.Fatalf("Stop during pending restart failed: %v", err)
	}
	if stoppedRT.Status != "stopped" {
		t.Errorf("expected status=stopped after cancelling restart, got %+v", stoppedRT)
	}

	// Verify persistence of RestartPolicy, MaxRestarts, DependsOn, Disabled across reload
	reloaded := NewManager(dataDir, nil)
	snap := reloaded.Snapshot(ws)
	foundPersisted := false
	for _, rt := range snap.Services {
		if rt.Spec.ID == crashSvc.Spec.ID {
			foundPersisted = true
			if rt.Spec.RestartPolicy != "on-failure" || rt.Spec.MaxRestarts != 2 {
				t.Errorf("reloaded spec lost restart policy/maxRestarts: %+v", rt.Spec)
			}
		}
	}
	if !foundPersisted {
		t.Errorf("expected persisted crash-loop service after reload")
	}
}

func TestStartAll_TopologicalOrderingAndDisabledSkipped(t *testing.T) {
	// Unit test topoSortSpecs directly including Name reference and cycle handling
	specs := []ServiceSpec{
		{ID: "svc-web", Name: "Web", DependsOn: []string{"API"}},
		{ID: "svc-api", Name: "API", DependsOn: []string{"svc-db"}},
		{ID: "svc-db", Name: "DB"},
	}
	sorted, _ := topoSortSpecs(specs)
	if len(sorted) != 3 || sorted[0].ID != "svc-db" || sorted[1].ID != "svc-api" || sorted[2].ID != "svc-web" {
		t.Fatalf("unexpected topological sort order: %+v", sorted)
	}

	// Cycle does not deadlock and includes all nodes
	cyclic, _ := topoSortSpecs([]ServiceSpec{
		{ID: "a", Name: "A", DependsOn: []string{"b"}},
		{ID: "b", Name: "B", DependsOn: []string{"a"}},
	})
	if len(cyclic) != 2 {
		t.Fatalf("expected 2 services even with cycle, got %d", len(cyclic))
	}

	if runtime.GOOS == "windows" {
		t.Skip("shell test script uses POSIX sh")
	}

	wsDir := t.TempDir()
	orderFile := filepath.Join(wsDir, "start-order.txt")
	ws := config.Workspace{ID: "ws-topo", Name: "Topo", Path: wsDir}

	mgr := NewManager(t.TempDir(), nil)
	mgr.depReadyTimeout = 150 * time.Millisecond
	defer mgr.StopAllGlobal()

	// Register in reverse order intentionally so StartAll must rely on topoSortSpecs
	_, err := mgr.SaveCustomService(ws, CreateServiceRequest{
		ID:        "svc-web",
		Name:      "Web",
		DependsOn: []string{"svc-api"},
		Command:   fmt.Sprintf(`echo web >> %q; sleep 10`, orderFile),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = mgr.SaveCustomService(ws, CreateServiceRequest{
		ID:        "svc-api",
		Name:      "API",
		DependsOn: []string{"svc-db"},
		Command:   fmt.Sprintf(`echo api >> %q; sleep 10`, orderFile),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = mgr.SaveCustomService(ws, CreateServiceRequest{
		ID:      "svc-db",
		Name:    "DB",
		Command: fmt.Sprintf(`echo db >> %q; sleep 10`, orderFile),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = mgr.SaveCustomService(ws, CreateServiceRequest{
		ID:       "svc-disabled",
		Name:     "Disabled",
		Disabled: true,
		Command:  fmt.Sprintf(`echo disabled >> %q; sleep 10`, orderFile),
	})
	if err != nil {
		t.Fatal(err)
	}

	snap := mgr.StartAll(ws)
	if snap.RunningCount != 3 {
		t.Errorf("expected RunningCount=3 (excluding disabled), got %d", snap.RunningCount)
	}

	// Verify disabled service did not start
	for _, rt := range snap.Services {
		if rt.Spec.ID == "svc-disabled" && rt.Status != "stopped" {
			t.Errorf("disabled service should remain stopped, got %+v", rt)
		}
	}

	// Wait briefly for processes to flush echo lines
	deadline := time.Now().Add(2 * time.Second)
	var lines []string
	for time.Now().Before(deadline) {
		raw, _ := os.ReadFile(orderFile)
		trimmed := strings.TrimSpace(string(raw))
		if trimmed != "" {
			lines = strings.Split(trimmed, "\n")
		}
		if len(lines) >= 3 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if len(lines) != 3 {
		t.Fatalf("expected 3 started services recorded in %s, got %v", orderFile, lines)
	}
	for _, l := range lines {
		if l == "disabled" {
			t.Errorf("disabled service must not execute")
		}
	}
}

func TestClassifyLogLevel_BenignVsRealErrorsAndUTF8Truncate(t *testing.T) {
	benignInfo := []string{
		"Compilation succeeded with 0 errors and 0 warnings",
		"Tests passed: 12 passed, 0 failed, 0 errors",
		"Completed request with no error",
		"handler=error_handler.go status=200 err=nil",
		"Serving /api/errors/count OK",
		"\x1b[32m✓ Built in 420ms (0 warnings, 0 errors)\x1b[0m",
		"loaded warning_banner.tsx successfully",
	}
	for _, line := range benignInfo {
		if got := classifyLogLevel(line); got != "info" {
			t.Errorf("classifyLogLevel(%q) = %q, want info", line, got)
		}
	}

	realErrors := []string{
		"ERROR: failed to connect to postgres",
		"\x1b[31mTypeError: cannot read property 'id' of undefined\x1b[0m",
		"panic: runtime error: index out of range",
		"ERR_CONNECTION_REFUSED on port 5432",
		"Build failed with 2 errors",
		"NullPointerException at Main.java:42",
	}
	for _, line := range realErrors {
		if got := classifyLogLevel(line); got != "error" {
			t.Errorf("classifyLogLevel(%q) = %q, want error", line, got)
		}
	}

	realWarns := []string{
		"WARN: deprecated API endpoint called",
		"DeprecationWarning: Buffer() is deprecated",
		"Compiled with 3 warnings",
	}
	for _, line := range realWarns {
		if got := classifyLogLevel(line); got != "warn" {
			t.Errorf("classifyLogLevel(%q) = %q, want warn", line, got)
		}
	}

	// UTF-8 safe truncation including tiny maxLen values
	sample := "äöüß🚀🔥✨Zenit"
	for _, maxLen := range []int{1, 2, 3, 4, 5, 8, 20} {
		out := truncateText(sample, maxLen)
		if !utf8.ValidString(out) {
			t.Errorf("truncateText(%q, %d) produced invalid UTF-8: %q", sample, maxLen, out)
		}
		if len([]rune(out)) > maxLen {
			t.Errorf("truncateText(%q, %d) rune len %d > %d", sample, maxLen, len([]rune(out)), maxLen)
		}
	}
}

func TestDiscoverServices_BunMonorepoAndPythonVenvUvPoetry(t *testing.T) {
	root := t.TempDir()

	// 1. Root Bun app
	mustWriteFile(t, filepath.Join(root, "bun.lock"), "lockfile\n")
	mustWriteFile(t, filepath.Join(root, "package.json"), `{"name":"root-bun","scripts":{"dev":"vite"}}`)

	// 2. Monorepo subdirs: apps/portal (bun.lockb), packages/ui (pnpm), services/billing (Go)
	portalDir := filepath.Join(root, "apps", "portal")
	mustWriteFile(t, filepath.Join(portalDir, "bun.lockb"), "bin")
	mustWriteFile(t, filepath.Join(portalDir, "package.json"), `{"name":"portal","scripts":{"dev":"next dev"}}`)

	uiDir := filepath.Join(root, "packages", "ui")
	mustWriteFile(t, filepath.Join(uiDir, "pnpm-lock.yaml"), "lockfileVersion: '9.0'\n")
	mustWriteFile(t, filepath.Join(uiDir, "package.json"), `{"name":"ui-kit","scripts":{"dev":"storybook dev"}}`)

	billingDir := filepath.Join(root, "services", "billing")
	mustWriteFile(t, filepath.Join(billingDir, "go.mod"), "module example.com/billing\n\ngo 1.24.0\n")
	mustWriteFile(t, filepath.Join(billingDir, "main.go"), "package main\nfunc main() {}\n")

	// 3. Python services: uv.lock, poetry.lock, and .venv/bin/uvicorn
	uvDir := filepath.Join(root, "services", "uv-api")
	mustWriteFile(t, filepath.Join(uvDir, "uv.lock"), "version = 1\n")
	mustWriteFile(t, filepath.Join(uvDir, "pyproject.toml"), "[project]\nname = \"uv-api\"\ndependencies = [\"fastapi\"]\n")
	mustWriteFile(t, filepath.Join(uvDir, "main.py"), "app = None\n")

	poetryDir := filepath.Join(root, "services", "poetry-api")
	mustWriteFile(t, filepath.Join(poetryDir, "poetry.lock"), "package = []\n")
	mustWriteFile(t, filepath.Join(poetryDir, "pyproject.toml"), "[tool.poetry]\nname = \"poetry-api\"\n[tool.poetry.dependencies]\nfastapi = \"*\"\n")
	mustWriteFile(t, filepath.Join(poetryDir, "main.py"), "app = None\n")

	venvDir := filepath.Join(root, "services", "venv-api")
	mustWriteFile(t, filepath.Join(venvDir, "pyproject.toml"), "[project]\nname = \"venv-api\"\ndependencies = [\"fastapi\"]\n")
	mustWriteFile(t, filepath.Join(venvDir, "main.py"), "app = None\n")
	venvBin := filepath.Join(venvDir, ".venv", "bin", "uvicorn")
	mustWriteFile(t, venvBin, "#!/bin/sh\n")
	_ = os.Chmod(venvBin, 0o755)

	ws := config.Workspace{
		ID:   "ws-mono",
		Name: "Monorepo",
		Path: root,
	}

	discovered := DiscoverServices(ws)
	byDirCmd := make(map[string]string, len(discovered))
	for _, s := range discovered {
		rel, _ := filepath.Rel(root, s.WorkingDir)
		byDirCmd[filepath.ToSlash(rel)] = s.Command
	}

	wantCmds := map[string]string{
		".":                   "bun run dev",
		"apps/portal":         "bun run dev",
		"packages/ui":         "pnpm run dev",
		"services/billing":    "go run .",
		"services/uv-api":     "uv run uvicorn main:app --reload",
		"services/poetry-api": "poetry run uvicorn main:app --reload",
	}
	if runtime.GOOS != "windows" {
		wantCmds["services/venv-api"] = ".venv/bin/uvicorn main:app --reload"
	}

	for rel, want := range wantCmds {
		if got := byDirCmd[rel]; got != want {
			t.Errorf("service at %q command = %q, want %q (all=%+v)", rel, got, want, byDirCmd)
		}
	}

	// Verify sharedHealthClient / sharedHealthTransport are initialized and reusable
	if sharedHealthTransport == nil || sharedHealthClient == nil {
		t.Fatal("expected sharedHealthTransport and sharedHealthClient to be initialized")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	for i := 0; i < 3; i++ {
		ok, _ := ProbeHealthURL(context.Background(), srv.URL)
		if !ok {
			t.Fatalf("ProbeHealthURL attempt %d failed", i+1)
		}
	}
}
