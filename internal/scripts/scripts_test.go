package scripts

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/quality"
)

func TestDiscoverWorkspace_AllSourcesAndNestedFrontend(t *testing.T) {
	root := t.TempDir()

	// Go module + nested frontend/package.json + Makefile + Cargo + Python + Docker Compose
	mustWriteFile(t, filepath.Join(root, "go.mod"), "module example.com/demo\n\ngo 1.24.0\n")
	mustWriteFile(t, filepath.Join(root, "frontend", "package.json"), `{
  "scripts": {
    "build": "ng build",
    "test": "vitest run",
    "lint": "eslint .",
    "dev": "ng serve",
    "bad;rm": "echo nope",
    "empty": ""
  }
}`)
	mustWriteFile(t, filepath.Join(root, "Makefile"), `
VERSION := 1.0.0
.PHONY: build test _helper

build: ## Build project binary
	go build ./...

test-unit:
	go test ./...

_helper:
	echo internal
`)
	mustWriteFile(t, filepath.Join(root, "Cargo.toml"), "[package]\nname = \"demo\"\n")
	mustWriteFile(t, filepath.Join(root, "pyproject.toml"), "[project]\nname = \"demo\"\n")
	mustWriteFile(t, filepath.Join(root, "docker-compose.yml"), "services:\n  app:\n    image: alpine\n")

	// Second layer with root package.json, compose.yml, and postHook
	layer2 := t.TempDir()
	mustWriteFile(t, filepath.Join(layer2, "package.json"), `{
  "scripts": {
    "start": "node index.js",
    "test": "echo \"Error: no test specified\" && exit 1"
  }
}`)
	mustWriteFile(t, filepath.Join(layer2, "compose.yml"), "services:\n  web:\n    image: nginx\n")

	ws := config.Workspace{
		ID:   "ws-scripts",
		Name: "Fullstack",
		Path: root,
		Layers: []config.LayerConfig{
			{ID: "core", Name: "Core", Path: root},
			{ID: "web", Name: "Web", Path: layer2, PostHook: "echo hook-ok"},
		},
	}

	got := DiscoverWorkspace(ws)
	if len(got) == 0 {
		t.Fatal("expected discovered scripts, got empty slice")
	}

	// Verify deterministic repeat discovery
	got2 := DiscoverWorkspace(ws)
	if len(got) != len(got2) {
		t.Fatalf("non-deterministic script count: %d vs %d", len(got), len(got2))
	}
	for i := range got {
		if got[i] != got2[i] {
			t.Fatalf("non-deterministic entry at %d: %+v vs %+v", i, got[i], got2[i])
		}
	}

	byID := make(map[string]ProjectScript, len(got))
	for _, s := range got {
		byID[s.ID] = s
	}

	expected := map[string]struct {
		source  string
		command string
	}{
		"core:go:test":            {source: "go", command: "go test -race ./..."},
		"core:go:vet":             {source: "go", command: "go vet ./..."},
		"core:go:build":           {source: "go", command: "go build ./..."},
		"core:npm:frontend:dev":   {source: "npm", command: "npm run dev"},
		"core:npm:frontend:build": {source: "npm", command: "npm run build"},
		"core:npm:frontend:test":  {source: "npm", command: "npm run test"},
		"core:npm:frontend:lint":  {source: "npm", command: "npm run lint"},
		"core:make:build":         {source: "make", command: "make build"},
		"core:make:test-unit":     {source: "make", command: "make test-unit"},
		"core:cargo:test":         {source: "cargo", command: "cargo test"},
		"core:cargo:check":        {source: "cargo", command: "cargo check"},
		"core:python:pytest":      {source: "python", command: "pytest"},
		"core:docker:ps":          {source: "docker", command: "docker compose ps"},
		"web:hook:post-hook":      {source: "hook", command: "echo hook-ok"},
		"web:npm:start":           {source: "npm", command: "npm run start"},
		"web:docker:ps":           {source: "docker", command: "docker compose ps"},
	}

	for id, want := range expected {
		sc, ok := byID[id]
		if !ok {
			t.Errorf("missing expected script ID %q (discovered: %v)", id, keysOf(byID))
			continue
		}
		if sc.Source != want.source || sc.Command != want.command {
			t.Errorf("script %q = (%s, %q), want (%s, %q)", id, sc.Source, sc.Command, want.source, want.command)
		}
	}

	// Verify filtered-out items are absent
	for _, forbidden := range []string{
		"core:make:.PHONY",
		"core:make:_helper",
		"core:make:VERSION",
		"core:npm:frontend:bad;rm",
		"core:npm:frontend:empty",
		"web:npm:test", // dummy "no test specified"
	} {
		if _, ok := byID[forbidden]; ok {
			t.Errorf("did not expect forbidden script ID %q to be discovered", forbidden)
		}
	}

	// Verify nested frontend RepoPath points to frontend subdirectory
	if sc := byID["core:npm:frontend:build"]; sc.RepoPath != filepath.Join(root, "frontend") {
		t.Errorf("nested frontend RepoPath = %q, want %q", sc.RepoPath, filepath.Join(root, "frontend"))
	}

	// Verify Makefile inline ## description extracted
	if sc := byID["core:make:build"]; sc.Description != "Build project binary" {
		t.Errorf("make build description = %q, want %q", sc.Description, "Build project binary")
	}
}

func TestRunByID_SecurityAndExecution(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	// Minimal valid Go module so `go vet ./...` succeeds quickly
	mustWriteFile(t, filepath.Join(dir, "go.mod"), "module example.com/tiny\n\ngo 1.24.0\n")
	mustWriteFile(t, filepath.Join(dir, "main.go"), "package main\nfunc main() {}\n")

	ws := config.Workspace{
		ID:   "ws-run",
		Name: "Tiny",
		Path: dir,
		Layers: []config.LayerConfig{
			{ID: "ok-layer", Name: "OK", Path: dir, PostHook: "echo hello-stdout && echo hello-stderr >&2"},
			{ID: "fail-layer", Name: "Fail", Path: dir, PostHook: "echo failing-now && exit 3"},
		},
	}

	// 1. Unknown / injected script ID MUST be rejected (no arbitrary execution)
	for _, badID := range []string{
		"",
		"ok-layer:hook:echo pwned",
		"sh -c 'echo pwned'",
		"root:go:test",
		"nonexistent:make:build",
	} {
		if _, err := RunByID(ctx, ws, badID); !errors.Is(err, ErrScriptNotFound) {
			t.Errorf("RunByID(%q) error = %v, want ErrScriptNotFound", badID, err)
		}
	}

	// 2. Discovered hook executes and captures stdout + stderr
	res, err := RunByID(ctx, ws, "ok-layer:hook:post-hook")
	if err != nil {
		t.Fatalf("RunByID(ok-layer:hook:post-hook) error: %v", err)
	}
	if !res.OK || res.ExitCode != 0 {
		t.Errorf("expected OK=true exitCode=0, got %+v", res)
	}
	if !strings.Contains(res.Output, "hello-stdout") || !strings.Contains(res.Output, "hello-stderr") {
		t.Errorf("expected combined stdout+stderr, got %q", res.Output)
	}

	// 3. Discovered Go vet command runs directly without shell
	vetRes, err := RunByID(ctx, ws, "ok-layer:go:vet")
	if err != nil {
		t.Fatalf("RunByID(ok-layer:go:vet) error: %v", err)
	}
	if !vetRes.OK || vetRes.ExitCode != 0 {
		t.Errorf("expected go vet to pass, got %+v", vetRes)
	}

	// 4. Failing script returns RunResult with OK=false and exact ExitCode, nil error
	failRes, err := RunByID(ctx, ws, "fail-layer:hook:post-hook")
	if err != nil {
		t.Fatalf("RunByID(failing hook) returned unexpected error: %v", err)
	}
	if failRes.OK || failRes.ExitCode != 3 {
		t.Errorf("expected OK=false exitCode=3, got %+v", failRes)
	}
	if !strings.Contains(failRes.Output, "failing-now") {
		t.Errorf("expected output to contain failing-now, got %q", failRes.Output)
	}
}

func TestRunByID_PolicyBlocksForbiddenHook(t *testing.T) {
	dir := t.TempDir()
	pol := config.DefaultPolicy()
	ws := config.Workspace{
		ID:     "ws-pol",
		Name:   "Policy",
		Path:   dir,
		Policy: &pol,
		Layers: []config.LayerConfig{
			{ID: "danger", Name: "Danger", Path: dir, PostHook: "git push --force origin main"},
		},
	}

	res, err := RunByID(context.Background(), ws, "danger:hook:post-hook")
	if err == nil {
		t.Fatalf("expected policy error for blocked command, got nil (res=%+v)", res)
	}
	if res.OK {
		t.Errorf("expected OK=false when blocked by policy")
	}
}

func TestRunByID_OutputTruncatedTo16KBTail(t *testing.T) {
	dir := t.TempDir()
	// Generate >24KB of output with a distinct tail marker
	hook := `python3 -c 'print("A"*24000 + "\nTAIL_MARKER_END")'`
	ws := config.Workspace{
		ID:   "ws-trunc",
		Name: "Trunc",
		Path: dir,
		Layers: []config.LayerConfig{
			{ID: "app", Name: "App", Path: dir, PostHook: hook},
		},
	}

	res, err := RunByID(context.Background(), ws, "app:hook:post-hook")
	if err != nil {
		t.Fatalf("RunByID error: %v", err)
	}
	if !res.OK {
		t.Fatalf("expected OK=true, got %+v", res)
	}
	if len(res.Output) > maxOutputBytes {
		t.Errorf("output length %d exceeds 16KB (%d)", len(res.Output), maxOutputBytes)
	}
	if !utf8.ValidString(res.Output) {
		t.Errorf("truncated output is not valid UTF-8")
	}
	if !strings.Contains(res.Output, "TAIL_MARKER_END") {
		t.Errorf("expected tail marker to be preserved in truncated output")
	}
}

func TestJSONContract(t *testing.T) {
	ps := ProjectScript{
		ID:          "root:go:test",
		LayerID:     "root",
		LayerName:   "App",
		RepoPath:    "/tmp/app",
		Source:      "go",
		Name:        "test",
		Command:     "go test -race ./...",
		Description: "Run Go tests",
	}
	rawPS, err := json.Marshal(ps)
	if err != nil {
		t.Fatal(err)
	}
	var mPS map[string]any
	if err := json.Unmarshal(rawPS, &mPS); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"id", "layerId", "layerName", "repoPath", "source", "name", "command", "description"} {
		if _, ok := mPS[key]; !ok {
			t.Errorf("ProjectScript JSON missing key %q", key)
		}
	}

	rr := RunResult{
		ScriptID:    "root:go:test",
		Name:        "test",
		Command:     "go test -race ./...",
		RepoPath:    "/tmp/app",
		OK:          true,
		ExitCode:    0,
		DurationSec: 1.25,
		Output:      "ok",
	}
	rawRR, err := json.Marshal(rr)
	if err != nil {
		t.Fatal(err)
	}
	var mRR map[string]any
	if err := json.Unmarshal(rawRR, &mRR); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"scriptId", "name", "command", "repoPath", "ok", "exitCode", "durationSec", "output"} {
		if _, ok := mRR[key]; !ok {
			t.Errorf("RunResult JSON missing key %q", key)
		}
	}
}

func mustWriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func keysOf(m map[string]ProjectScript) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestDiscoverWorkspace_PackageManagersPythonToolsAndNestedWithoutGoMod(t *testing.T) {
	root := t.TempDir()

	// Note: NO go.mod in root! Nested frontend/, web/, apps/* must still be discovered.
	mustWriteFile(t, filepath.Join(root, "frontend", "pnpm-lock.yaml"), "lockfileVersion: '9.0'\n")
	mustWriteFile(t, filepath.Join(root, "frontend", "package.json"), `{"scripts":{"build":"vite build"}}`)

	mustWriteFile(t, filepath.Join(root, "web", "yarn.lock"), "# yarn lockfile\n")
	mustWriteFile(t, filepath.Join(root, "web", "package.json"), `{"scripts":{"test":"jest"}}`)

	mustWriteFile(t, filepath.Join(root, "apps", "mobile", "bun.lock"), "bun\n")
	mustWriteFile(t, filepath.Join(root, "apps", "mobile", "package.json"), `{"scripts":{"dev":"bun dev"}}`)

	// Python uv + ruff layer
	uvDir := t.TempDir()
	mustWriteFile(t, filepath.Join(uvDir, "uv.lock"), "version = 1\n")
	mustWriteFile(t, filepath.Join(uvDir, "pyproject.toml"), "[project]\nname='uv'\n[tool.ruff]\nline-length = 100\n")

	// Python poetry + ruff.toml layer
	poetryDir := t.TempDir()
	mustWriteFile(t, filepath.Join(poetryDir, "poetry.lock"), "package = []\n")
	mustWriteFile(t, filepath.Join(poetryDir, "pyproject.toml"), "[tool.poetry]\nname='po'\n")
	mustWriteFile(t, filepath.Join(poetryDir, "ruff.toml"), "line-length = 88\n")

	// Python .venv layer
	venvDir := t.TempDir()
	mustWriteFile(t, filepath.Join(venvDir, "pyproject.toml"), "[project]\nname='venv'\n")
	pytestBin := filepath.Join(venvDir, ".venv", "bin", "pytest")
	ruffBin := filepath.Join(venvDir, ".venv", "bin", "ruff")
	mustWriteFile(t, pytestBin, "#!/bin/sh\n")
	mustWriteFile(t, ruffBin, "#!/bin/sh\n")
	_ = os.Chmod(pytestBin, 0o755)
	_ = os.Chmod(ruffBin, 0o755)

	ws := config.Workspace{
		ID:   "ws-pm-py",
		Name: "Polyglot",
		Path: root,
		Layers: []config.LayerConfig{
			{ID: "mono", Name: "Mono", Path: root},
			{ID: "py-uv", Name: "UV", Path: uvDir},
			{ID: "py-poetry", Name: "Poetry", Path: poetryDir},
			{ID: "py-venv", Name: "Venv", Path: venvDir},
		},
	}

	got := DiscoverWorkspace(ws)
	byID := make(map[string]ProjectScript, len(got))
	for _, s := range got {
		byID[s.ID] = s
	}

	wantCmds := map[string]string{
		"mono:npm:frontend:build":  "pnpm run build",
		"mono:npm:web:test":        "yarn run test",
		"mono:npm:apps/mobile:dev": "bun run dev",
		"py-uv:python:pytest":      "uv run pytest",
		"py-uv:python:ruff":        "uv run ruff check .",
		"py-poetry:python:pytest":  "poetry run pytest",
		"py-poetry:python:ruff":    "poetry run ruff check .",
	}
	if runtime.GOOS != "windows" {
		wantCmds["py-venv:python:pytest"] = ".venv/bin/pytest"
		wantCmds["py-venv:python:ruff"] = ".venv/bin/ruff check ."
	}

	for id, want := range wantCmds {
		sc, ok := byID[id]
		if !ok {
			t.Errorf("missing expected script %q (got keys: %v)", id, keysOf(byID))
			continue
		}
		if sc.Command != want {
			t.Errorf("script %q command = %q, want %q", id, sc.Command, want)
		}
		// Ensure buildCommand accepts every newly discovered script
		if _, err := buildCommand(context.Background(), sc); err != nil {
			t.Errorf("buildCommand rejected valid discovered script %q (%q): %v", id, sc.Command, err)
		}
	}
}

func TestRunByID_TimeoutProcessGroupKillAndBoundedBuffer(t *testing.T) {
	// Test the capture buffer directly with > 512 KiB of writes
	buf := quality.NewHeadTailBuffer(maxOutputBytes/4, maxOutputBytes*3/4-quality.MarkerRoom)
	chunk := strings.Repeat("X", 64*1024)
	for i := 0; i < 10; i++ {
		if _, err := buf.Write([]byte(chunk)); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = buf.Write([]byte("\nFINAL_BOUNDED_TAIL"))
	out := buf.String()
	if !buf.Truncated() {
		t.Errorf("expected TailBuffer to report truncated=true")
	}
	if len(out) > maxOutputBytes {
		t.Fatalf("TailBuffer exceeded cap: len=%d cap=%d", len(out), maxOutputBytes)
	}
	if !strings.HasSuffix(out, "FINAL_BOUNDED_TAIL") {
		t.Errorf("TailBuffer lost tail marker")
	}

	if runtime.GOOS == "windows" {
		t.Skip("POSIX subshell sleep process group test")
	}

	dir := t.TempDir()
	ws := config.Workspace{
		ID:   "ws-timeout",
		Name: "Timeout",
		Path: dir,
		Layers: []config.LayerConfig{
			// Spawns a background child holding stdout open; process-group kill must terminate both promptly.
			{ID: "slow", Name: "Slow", Path: dir, PostHook: `echo started; sleep 30 & wait`},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()

	start := time.Now()
	res, err := RunByID(ctx, ws, "slow:hook:post-hook")
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("RunByID returned unexpected error: %v", err)
	}
	if elapsed > 4*time.Second {
		t.Errorf("RunByID took too long after timeout (%v); process group may not have been killed", elapsed)
	}
	if res.OK || res.ExitCode != 124 {
		t.Errorf("expected OK=false ExitCode=124 on timeout, got %+v", res)
	}
	if !strings.Contains(res.Output, "Zeitlimit") {
		t.Errorf("expected timeout notice in output, got %q", res.Output)
	}
}

func TestRunByID_LoadsDotEnvSafely(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell env echo test")
	}

	wsDir := t.TempDir()
	layerDir := filepath.Join(wsDir, "svc")
	mustWriteFile(t, filepath.Join(wsDir, ".env"), "WS_VAR=from_ws\nSHARED_VAR=from_ws\n")
	mustWriteFile(t, filepath.Join(layerDir, ".env.local"), "SHARED_VAR=from_layer_local\nLAYER_VAR=\"hello world\"\n")

	ws := config.Workspace{
		ID:   "ws-dotenv",
		Name: "DotEnv",
		Path: wsDir,
		Layers: []config.LayerConfig{
			{
				ID:       "svc",
				Name:     "Svc",
				Path:     layerDir,
				PostHook: `printf "RES=%s|%s|%s\n" "$WS_VAR" "$SHARED_VAR" "$LAYER_VAR"`,
			},
		},
	}

	res, err := RunByID(context.Background(), ws, "svc:hook:post-hook")
	if err != nil {
		t.Fatalf("RunByID error: %v", err)
	}
	if !res.OK || !strings.Contains(res.Output, "RES=from_ws|from_layer_local|hello world") {
		t.Errorf("expected merged .env vars in script output, got: %+v", res)
	}
}
