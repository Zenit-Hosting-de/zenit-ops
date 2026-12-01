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
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func processAlive(pid int) bool {
	return isProcessAlive(pid)
}
