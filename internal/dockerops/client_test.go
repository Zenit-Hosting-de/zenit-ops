package dockerops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestOverview_DockerAvailable(t *testing.T) {
	wsDir := t.TempDir()
	composePath := filepath.Join(wsDir, "docker-compose.yml")
	composeYAML := `
name: zenit-app
services:
  postgres:
    image: postgres:16
  redis:
    image: redis:7
  api:
    image: zenit/api:dev
`
	if err := os.WriteFile(composePath, []byte(composeYAML), 0o600); err != nil {
		t.Fatalf("write compose file: %v", err)
	}

	psOutput := strings.Join([]string{
		"aaa111\tzenit-app-postgres-1\tpostgres:16\trunning\tUp 2 hours (healthy)\t0.0.0.0:5432->5432/tcp\tzenit-app\tpostgres",
		"bbb222\tzenit-app-api-1\tzenit/api:dev\trunning\tUp 1 hour\t0.0.0.0:8080->8080/tcp\tzenit-app\tapi",
		"ccc333\tzenit-app-redis-1\tredis:7\texited\tExited (0) 10 minutes ago\t\tzenit-app\tredis",
		"ddd444\tstandalone-nginx\tnginx:alpine\trunning\tUp 3 days\t80/tcp\t\t",
	}, "\n")

	client := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		if name != "docker" {
			t.Fatalf("unexpected binary %q", name)
		}
		if len(args) >= 1 && args[0] == "version" {
			return "27.3.1|27.3.0\n", nil
		}
		if len(args) >= 2 && args[0] == "compose" && args[1] == "version" {
			return "Docker Compose version v2.29.7\n", nil
		}
		if len(args) >= 2 && args[0] == "ps" && args[1] == "-a" {
			return psOutput, nil
		}
		t.Fatalf("unexpected command: %s %v", name, args)
		return "", nil
	})

	ws := config.Workspace{
		ID:   "ws-1",
		Name: "Zenit App",
		Path: wsDir,
	}

	ov := client.Overview(context.Background(), ws)

	if !ov.Status.Available {
		t.Fatalf("expected Status.Available=true, got false (message=%q)", ov.Status.Message)
	}
	if !ov.Status.ComposeV2 {
		t.Errorf("expected Status.ComposeV2=true")
	}
	if ov.Status.ClientVersion != "27.3.1" || ov.Status.ServerVersion != "27.3.0" {
		t.Errorf("unexpected versions: client=%q server=%q", ov.Status.ClientVersion, ov.Status.ServerVersion)
	}
	if ov.Status.TotalCount != 4 {
		t.Errorf("expected TotalCount=4, got %d", ov.Status.TotalCount)
	}
	if ov.Status.RunningCount != 3 {
		t.Errorf("expected RunningCount=3, got %d", ov.Status.RunningCount)
	}

	if len(ov.Containers) != 4 {
		t.Fatalf("expected 4 containers, got %d", len(ov.Containers))
	}
	if ov.Containers[0].Project != "zenit-app" || ov.Containers[0].Service != "postgres" {
		t.Errorf("unexpected compose labels on container[0]: %+v", ov.Containers[0])
	}
	if ov.Containers[2].State != "exited" || ov.Containers[2].Ports != "" {
		t.Errorf("unexpected exited container[2]: %+v", ov.Containers[2])
	}
	if ov.Containers[3].Project != "" || ov.Containers[3].Service != "" {
		t.Errorf("expected empty compose labels on standalone container[3]: %+v", ov.Containers[3])
	}

	if len(ov.Stacks) != 1 {
		t.Fatalf("expected 1 stack, got %d", len(ov.Stacks))
	}
	if ov.Stacks[0].Name != "zenit-app" {
		t.Errorf("expected stack name zenit-app, got %q", ov.Stacks[0].Name)
	}
	if ov.Stacks[0].RunningHint != 2 {
		t.Errorf("expected RunningHint=2 (postgres + api running, redis exited), got %d", ov.Stacks[0].RunningHint)
	}
}

func TestOverview_DockerUnavailable(t *testing.T) {
	wsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(wsDir, "compose.yml"), []byte("services:\n  web:\n    image: nginx\n"), 0o600); err != nil {
		t.Fatalf("write compose.yml: %v", err)
	}

	psCalled := false
	client := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		if len(args) > 0 && args[0] == "ps" {
			psCalled = true
		}
		return "Cannot connect to the Docker daemon", errors.New("exit status 1")
	})

	ov := client.Overview(context.Background(), config.Workspace{
		ID:   "ws-offline",
		Name: "Offline",
		Path: wsDir,
	})

	if ov.Status.Available {
		t.Fatalf("expected Status.Available=false")
	}
	if ov.Status.Message == "" {
		t.Errorf("expected helpful German message when Docker is unavailable")
	}
	if psCalled {
		t.Errorf("docker ps should not be called when daemon is unavailable")
	}
	if ov.Containers == nil || len(ov.Containers) != 0 {
		t.Errorf("expected non-nil empty Containers slice, got %#v", ov.Containers)
	}
	if len(ov.Stacks) != 1 {
		t.Fatalf("expected Compose stacks to still be discovered when Docker is offline, got %d", len(ov.Stacks))
	}
	if ov.Stacks[0].RunningHint != 0 {
		t.Errorf("expected RunningHint=0 when Docker is offline, got %d", ov.Stacks[0].RunningHint)
	}
}

func TestDiscoverComposeStacks(t *testing.T) {
	wsDir := t.TempDir()
	layerDir := t.TempDir()

	// Root docker-compose.yml with comments, nested keys, quoted key, and trailing volumes section.
	rootCompose := filepath.Join(wsDir, "docker-compose.yml")
	rootContent := `---
version: "3.9"

services:
  # Primary database
  postgres:
    image: postgres:16-alpine
    environment:
      POSTGRES_DB: zenit
    ports:
      - "5432:5432"

  redis: # Cache
    image: redis:7-alpine

  api:
    build:
      context: .
      dockerfile: Dockerfile
    depends_on:
      - postgres
      - redis

volumes:
  pgdata:
    driver: local
`
	if err := os.WriteFile(rootCompose, []byte(rootContent), 0o600); err != nil {
		t.Fatalf("write root compose: %v", err)
	}

	// Depth-1 subdir inside workspace root.
	deployDir := filepath.Join(wsDir, "deploy")
	if err := os.MkdirAll(deployDir, 0o755); err != nil {
		t.Fatalf("mkdir deploy: %v", err)
	}
	deployCompose := filepath.Join(deployDir, "compose.yaml")
	deployContent := `
name: prod-edge
services:
  "traefik-proxy":
    image: traefik:v3
  'metrics-agent':
    image: prom/node-exporter
`
	if err := os.WriteFile(deployCompose, []byte(deployContent), 0o600); err != nil {
		t.Fatalf("write deploy compose: %v", err)
	}

	// .claude directory must NEVER be scanned.
	claudeDir := filepath.Join(wsDir, ".claude")
	if err := os.MkdirAll(claudeDir, 0o755); err != nil {
		t.Fatalf("mkdir .claude: %v", err)
	}
	if err := os.WriteFile(filepath.Join(claudeDir, "docker-compose.yml"), []byte("services:\n  secret:\n    image: alpine\n"), 0o600); err != nil {
		t.Fatalf("write .claude compose: %v", err)
	}

	// External layer with root compose and depth-1 infra subdir compose.
	layerCompose := filepath.Join(layerDir, "docker-compose.yaml")
	if err := os.WriteFile(layerCompose, []byte("services:\n  worker:\n    image: zenit/worker\n"), 0o600); err != nil {
		t.Fatalf("write layer compose: %v", err)
	}
	infraDir := filepath.Join(layerDir, "infra")
	if err := os.MkdirAll(infraDir, 0o755); err != nil {
		t.Fatalf("mkdir infra: %v", err)
	}
	infraCompose := filepath.Join(infraDir, "compose.yml")
	if err := os.WriteFile(infraCompose, []byte("services:\n  minio:\n    image: minio/minio\n"), 0o600); err != nil {
		t.Fatalf("write infra compose: %v", err)
	}

	client := NewClientWithRunner(nil)
	ws := config.Workspace{
		ID:   "ws-discover",
		Name: "Zenit Core",
		Path: wsDir,
		Layers: []config.LayerConfig{
			{ID: "layer-worker", Name: "Worker Layer", Path: layerDir},
		},
	}

	stacks1 := client.DiscoverComposeStacks(ws)
	stacks2 := client.DiscoverComposeStacks(ws)

	if len(stacks1) != 4 {
		t.Fatalf("expected 4 compose stacks (excluding .claude), got %d: %+v", len(stacks1), stacks1)
	}
	if !reflect.DeepEqual(stacks1, stacks2) {
		t.Fatalf("expected deterministic discovery results across runs")
	}

	byPath := make(map[string]ComposeStack, len(stacks1))
	for _, st := range stacks1 {
		if strings.Contains(st.FilePath, ".claude") {
			t.Fatalf("discovered compose file inside .claude: %s", st.FilePath)
		}
		if st.ID == "" {
			t.Errorf("expected non-empty deterministic ID for %s", st.FilePath)
		}
		byPath[st.FilePath] = st
	}

	rootStack, ok := byPath[rootCompose]
	if !ok {
		t.Fatalf("root compose stack not discovered")
	}
	wantRootServices := []string{"postgres", "redis", "api"}
	if !reflect.DeepEqual(rootStack.Services, wantRootServices) {
		t.Errorf("root services mismatch: got %v, want %v", rootStack.Services, wantRootServices)
	}
	if rootStack.LayerName != "" {
		t.Errorf("expected empty LayerName for workspace root stack, got %q", rootStack.LayerName)
	}

	deployStack, ok := byPath[deployCompose]
	if !ok {
		t.Fatalf("deploy compose stack not discovered")
	}
	if deployStack.Name != "prod-edge" {
		t.Errorf("expected top-level name prod-edge, got %q", deployStack.Name)
	}
	wantDeployServices := []string{"traefik-proxy", "metrics-agent"}
	if !reflect.DeepEqual(deployStack.Services, wantDeployServices) {
		t.Errorf("deploy services mismatch: got %v, want %v", deployStack.Services, wantDeployServices)
	}

	layerStack, ok := byPath[layerCompose]
	if !ok {
		t.Fatalf("layer compose stack not discovered")
	}
	if layerStack.LayerName != "Worker Layer" {
		t.Errorf("expected LayerName='Worker Layer', got %q", layerStack.LayerName)
	}
	if !reflect.DeepEqual(layerStack.Services, []string{"worker"}) {
		t.Errorf("layer services mismatch: got %v", layerStack.Services)
	}

	infraStack, ok := byPath[infraCompose]
	if !ok {
		t.Fatalf("layer infra compose stack not discovered")
	}
	if infraStack.LayerName != "Worker Layer" {
		t.Errorf("expected LayerName='Worker Layer' on layer subdir, got %q", infraStack.LayerName)
	}
	if !reflect.DeepEqual(infraStack.Services, []string{"minio"}) {
		t.Errorf("infra services mismatch: got %v", infraStack.Services)
	}
}

func TestContainerLogs_ValidationAndTailClamping(t *testing.T) {
	var gotArgs []string
	client := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		gotArgs = append([]string{name}, args...)
		return "line1\nline2\n", nil
	})

	tests := []struct {
		name     string
		tailIn   int
		wantTail string
	}{
		{name: "zero defaults to 120", tailIn: 0, wantTail: "120"},
		{name: "negative defaults to 120", tailIn: -10, wantTail: "120"},
		{name: "below min clamps to 10", tailIn: 3, wantTail: "10"},
		{name: "above max clamps to 500", tailIn: 999, wantTail: "500"},
		{name: "in range preserved", tailIn: 250, wantTail: "250"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotArgs = nil
			out, err := client.ContainerLogs(context.Background(), "zenit_api-1", tc.tailIn)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if out != "line1\nline2\n" {
				t.Errorf("unexpected output: %q", out)
			}
			want := []string{"docker", "logs", "--tail", tc.wantTail, "zenit_api-1"}
			if !reflect.DeepEqual(gotArgs, want) {
				t.Errorf("args mismatch: got %v, want %v", gotArgs, want)
			}
		})
	}

	invalidIDs := []string{"", "-f", "--follow", "abc;rm -rf /", "abc def", "../etc", "foo/bar"}
	for _, badID := range invalidIDs {
		gotArgs = nil
		if _, err := client.ContainerLogs(context.Background(), badID, 50); err == nil {
			t.Errorf("expected error for invalid container ID %q", badID)
		}
		if gotArgs != nil {
			t.Errorf("runner must not be called for invalid container ID %q", badID)
		}
	}
}

func TestContainerAction_ValidationAndExecution(t *testing.T) {
	var called [][]string
	client := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		called = append(called, append([]string{name}, args...))
		return "abc123_web\n", nil
	})

	for _, action := range []string{"start", "stop", "restart"} {
		res, err := client.ContainerAction(context.Background(), "abc123_web", action)
		if err != nil {
			t.Fatalf("action %q failed: %v", action, err)
		}
		if !res.OK || res.Action != action || res.Target != "abc123_web" {
			t.Errorf("unexpected result for %q: %+v", action, res)
		}
		if res.Message == "" {
			t.Errorf("expected German message for action %q", action)
		}
	}
	if len(called) != 3 {
		t.Fatalf("expected 3 docker invocations, got %d", len(called))
	}

	// Reject invalid actions and flag-injection / malformed IDs without calling runner.
	called = nil
	rejectCases := []struct {
		id     string
		action string
	}{
		{id: "abc123", action: "rm"},
		{id: "abc123", action: "kill"},
		{id: "abc123", action: "exec"},
		{id: "abc123", action: ""},
		{id: "-f", action: "restart"},
		{id: "--all", action: "stop"},
		{id: "abc;whoami", action: "start"},
		{id: "abc/def", action: "start"},
		{id: "", action: "start"},
	}
	for _, rc := range rejectCases {
		res, err := client.ContainerAction(context.Background(), rc.id, rc.action)
		if err == nil {
			t.Errorf("expected error for id=%q action=%q", rc.id, rc.action)
		}
		if res.OK {
			t.Errorf("expected OK=false for id=%q action=%q", rc.id, rc.action)
		}
	}
	if len(called) != 0 {
		t.Fatalf("runner must not be called on invalid inputs, got %v", called)
	}
}

func TestComposeAction_ValidAndPathTraversalRejection(t *testing.T) {
	parentDir := t.TempDir()
	wsDir := filepath.Join(parentDir, "workspace")
	layerDir := filepath.Join(parentDir, "layer-backend")
	outsideDir := filepath.Join(parentDir, "outside")

	for _, d := range []string{wsDir, layerDir, outsideDir, filepath.Join(wsDir, ".claude")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	wsCompose := filepath.Join(wsDir, "docker-compose.yml")
	layerCompose := filepath.Join(layerDir, "compose.yaml")
	outsideCompose := filepath.Join(outsideDir, "docker-compose.yml")
	claudeCompose := filepath.Join(wsDir, ".claude", "docker-compose.yml")
	nonComposeFile := filepath.Join(wsDir, "config.yml")

	for _, f := range []string{wsCompose, layerCompose, outsideCompose, claudeCompose, nonComposeFile} {
		if err := os.WriteFile(f, []byte("services:\n  app:\n    image: alpine\n"), 0o600); err != nil {
			t.Fatalf("write %s: %v", f, err)
		}
	}

	// Create a symlink inside the workspace pointing outside to test symlink escape protection.
	symlinkEscape := filepath.Join(wsDir, "compose.yml")
	if err := os.Symlink(outsideCompose, symlinkEscape); err != nil {
		t.Fatalf("create symlink: %v", err)
	}

	ws := config.Workspace{
		ID:   "ws-sec",
		Name: "SecTest",
		Path: wsDir,
		Layers: []config.LayerConfig{
			{ID: "l1", Name: "Backend", Path: layerDir},
		},
	}

	var calls [][]string
	var dirs []string
	client := NewClientWithRunner(func(ctx context.Context, dir, name string, args ...string) (string, error) {
		dirs = append(dirs, dir)
		calls = append(calls, append([]string{name}, args...))
		return "done\n", nil
	})

	// 1. Valid actions on workspace root compose file and layer compose file.
	resUp, err := client.ComposeAction(context.Background(), ws, wsCompose, "up")
	if err != nil || !resUp.OK {
		t.Fatalf("expected compose up to succeed: res=%+v err=%v", resUp, err)
	}
	wantUp := []string{"docker", "compose", "-f", wsCompose, "up", "-d"}
	if !reflect.DeepEqual(calls[0], wantUp) {
		t.Errorf("compose up args mismatch: got %v, want %v", calls[0], wantUp)
	}
	if dirs[0] != wsDir {
		t.Errorf("compose up working dir mismatch: got %q, want %q", dirs[0], wsDir)
	}

	resDown, err := client.ComposeAction(context.Background(), ws, layerCompose, "down")
	if err != nil || !resDown.OK {
		t.Fatalf("expected layer compose down to succeed: res=%+v err=%v", resDown, err)
	}
	wantDown := []string{"docker", "compose", "-f", layerCompose, "down"}
	if !reflect.DeepEqual(calls[1], wantDown) {
		t.Errorf("compose down args mismatch: got %v, want %v", calls[1], wantDown)
	}

	for _, act := range []string{"restart", "ps"} {
		res, err := client.ComposeAction(context.Background(), ws, wsCompose, act)
		if err != nil || !res.OK {
			t.Fatalf("expected compose %s to succeed: res=%+v err=%v", act, res, err)
		}
	}

	// 2. Reject path traversal, symlink escape, .claude access, non-compose files, and invalid actions.
	calls = nil
	rejectCases := []struct {
		name   string
		path   string
		action string
	}{
		{name: "relative parent traversal", path: "../outside/docker-compose.yml", action: "up"},
		{name: "cleaned traversal inside arg", path: filepath.Join(wsDir, "..", "outside", "docker-compose.yml"), action: "up"},
		{name: "absolute outside workspace", path: outsideCompose, action: "ps"},
		{name: "symlink escape outside workspace", path: symlinkEscape, action: "up"},
		{name: "claude dir compose file", path: claudeCompose, action: "up"},
		{name: "non-compose yaml file", path: nonComposeFile, action: "up"},
		{name: "empty file path", path: "", action: "up"},
		{name: "invalid compose action", path: wsCompose, action: "exec"},
		{name: "empty compose action", path: wsCompose, action: ""},
	}

	for _, tc := range rejectCases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := client.ComposeAction(context.Background(), ws, tc.path, tc.action)
			if err == nil {
				t.Errorf("expected rejection for %s (path=%q action=%q)", tc.name, tc.path, tc.action)
			}
			if res.OK {
				t.Errorf("expected OK=false for %s", tc.name)
			}
		})
	}

	if len(calls) != 0 {
		t.Fatalf("runner must never be called for rejected ComposeAction inputs, got %v", calls)
	}
}
