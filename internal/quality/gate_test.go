package quality

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestDetectChecks_Go(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/app\n\ngo 1.24\n")

	stack, checks := DetectChecks(dir, "")
	if stack != "Go" {
		t.Fatalf("expected stack Go, got %q", stack)
	}
	if len(checks) != 2 {
		t.Fatalf("expected 2 checks, got %d: %+v", len(checks), checks)
	}
	if checks[0].Command != "go vet ./..." || checks[1].Command != "go test ./..." {
		t.Fatalf("unexpected Go checks: %+v", checks)
	}
}

func TestDetectChecks_NodeAndAngular(t *testing.T) {
	t.Run("Node skips placeholder test", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "package.json"), `{
			"name": "node-app",
			"scripts": {
				"build": "tsc",
				"lint": "eslint .",
				"test": "echo \"Error: no test specified\" && exit 1"
			}
		}`)

		stack, checks := DetectChecks(dir, "")
		if stack != "Node/TS" {
			t.Fatalf("expected stack Node/TS, got %q", stack)
		}
		if len(checks) != 2 {
			t.Fatalf("expected 2 checks (build, lint), got %d: %+v", len(checks), checks)
		}
		if checks[0].Command != "npm run build" || checks[1].Command != "npm run lint" {
			t.Fatalf("unexpected Node checks: %+v", checks)
		}
	})

	t.Run("Node with real test script", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "package.json"), `{
			"name": "node-app",
			"scripts": {
				"test": "node --test"
			}
		}`)

		stack, checks := DetectChecks(dir, "")
		if stack != "Node/TS" {
			t.Fatalf("expected stack Node/TS, got %q", stack)
		}
		if len(checks) != 1 || checks[0].Command != "npm run test" {
			t.Fatalf("unexpected Node test checks: %+v", checks)
		}
	})

	t.Run("Angular uses watch=false", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "angular.json"), `{"version": 1}`)
		writeFile(t, filepath.Join(dir, "package.json"), `{
			"name": "ng-app",
			"scripts": {
				"build": "ng build",
				"lint": "ng lint",
				"test": "ng test"
			}
		}`)

		stack, checks := DetectChecks(dir, "")
		if stack != "Angular" {
			t.Fatalf("expected stack Angular, got %q", stack)
		}
		if len(checks) != 3 {
			t.Fatalf("expected 3 checks, got %d: %+v", len(checks), checks)
		}
		if checks[0].Command != "npm run build" || checks[1].Command != "npm run lint" || checks[2].Command != "npm test -- --watch=false" {
			t.Fatalf("unexpected Angular checks: %+v", checks)
		}
	})

	t.Run("Go root with nested frontend/package.json", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/fullstack\n")
		writeFile(t, filepath.Join(dir, "frontend", "angular.json"), `{"version": 1}`)
		writeFile(t, filepath.Join(dir, "frontend", "package.json"), `{
			"name": "fullstack-ui",
			"scripts": {
				"build": "ng build --configuration production",
				"test": "ng test"
			}
		}`)

		stack, checks := DetectChecks(dir, "")
		if stack != "Go + Angular" {
			t.Fatalf("expected stack Go + Angular, got %q", stack)
		}
		if len(checks) != 4 {
			t.Fatalf("expected 4 checks, got %d: %+v", len(checks), checks)
		}
		if checks[2].Command != "cd frontend && npm run build" || checks[3].Command != "cd frontend && npm test -- --watch=false" {
			t.Fatalf("unexpected nested frontend checks: %+v", checks)
		}
	})
}

func TestDetectChecks_RustPythonAndPostHookDedup(t *testing.T) {
	t.Run("Rust", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname = \"demo\"\n")

		stack, checks := DetectChecks(dir, "")
		if stack != "Rust" {
			t.Fatalf("expected stack Rust, got %q", stack)
		}
		if len(checks) != 1 || checks[0].Command != "cargo test" {
			t.Fatalf("unexpected Rust checks: %+v", checks)
		}
	})

	t.Run("Python pyproject.toml", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "pyproject.toml"), "[project]\nname = \"demo\"\n")

		stack, checks := DetectChecks(dir, "")
		if stack != "Python" {
			t.Fatalf("expected stack Python, got %q", stack)
		}
		if len(checks) != 1 || checks[0].Command != "pytest" {
			t.Fatalf("unexpected Python checks: %+v", checks)
		}
	})

	t.Run("Python pytest.ini", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "pytest.ini"), "[pytest]\n")

		stack, checks := DetectChecks(dir, "")
		if stack != "Python" || len(checks) != 1 || checks[0].Command != "pytest" {
			t.Fatalf("unexpected pytest.ini detection: stack=%q checks=%+v", stack, checks)
		}
	})

	t.Run("PostHook deduplicates matching Go command", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/app\n")

		stack, checks := DetectChecks(dir, "go   test   ./...")
		if stack != "Go" {
			t.Fatalf("expected stack Go, got %q", stack)
		}
		if len(checks) != 2 {
			t.Fatalf("expected 2 deduplicated checks, got %d: %+v", len(checks), checks)
		}
		if checks[0].Name != "Layer Post-Hook" {
			t.Fatalf("expected first check to be Layer Post-Hook, got %+v", checks[0])
		}
		if checks[1].Command != "go vet ./..." {
			t.Fatalf("expected second check to be go vet ./..., got %+v", checks[1])
		}
	})

	t.Run("Custom postHook only and empty dir", func(t *testing.T) {
		dir := t.TempDir()
		stack, checks := DetectChecks(dir, "echo custom-ok")
		if stack != "Custom" || len(checks) != 1 || checks[0].Name != "Layer Post-Hook" {
			t.Fatalf("unexpected custom hook detection: stack=%q checks=%+v", stack, checks)
		}

		stackEmpty, checksEmpty := DetectChecks(dir, "")
		if stackEmpty != "Unknown" || checksEmpty == nil || len(checksEmpty) != 0 {
			t.Fatalf("unexpected empty dir detection: stack=%q checks=%#v", stackEmpty, checksEmpty)
		}
	})
}

func TestRunWorkspace_PersistenceAndAutofix(t *testing.T) {
	dataDir := t.TempDir()
	repoPass := t.TempDir()
	repoFail := t.TempDir()

	ws := config.Workspace{
		ID:   "ws-quality-test",
		Name: "Zenit Test Solution",
		Path: repoPass,
		Layers: []config.LayerConfig{
			{
				ID:       "backend",
				Name:     "Backend API",
				Path:     repoPass,
				PostHook: "echo backend-all-green",
			},
			{
				ID:       "frontend",
				Name:     "Frontend UI",
				Path:     repoFail,
				PostHook: "echo 'TS2322: Type string is not assignable to number' >&2; exit 2",
			},
		},
	}

	rep, err := RunWorkspace(context.Background(), dataDir, ws, "")
	if err != nil {
		t.Fatalf("RunWorkspace failed: %v", err)
	}
	if rep.Passed {
		t.Fatalf("expected report.Passed=false, got true")
	}
	if rep.TotalChecks != 2 || rep.PassedChecks != 1 || rep.FailedChecks != 1 {
		t.Fatalf("unexpected check counts: total=%d passed=%d failed=%d", rep.TotalChecks, rep.PassedChecks, rep.FailedChecks)
	}
	if len(rep.Checks) != 2 {
		t.Fatalf("expected 2 check results, got %d", len(rep.Checks))
	}

	// Deterministic ordering should preserve layer order: backend first, frontend second.
	c0, c1 := rep.Checks[0], rep.Checks[1]
	if c0.LayerID != "backend" || !c0.Passed || c0.ExitCode != 0 || !strings.Contains(c0.Output, "backend-all-green") {
		t.Fatalf("unexpected passing check result: %+v", c0)
	}
	if c1.LayerID != "frontend" || c1.Passed || c1.ExitCode != 2 || !strings.Contains(c1.Output, "TS2322") {
		t.Fatalf("unexpected failing check result: %+v", c1)
	}

	// Verify atomic persistence and file permissions (0600)
	savedPath := filepath.Join(dataDir, "quality", ws.ID+".json")
	info, err := os.Stat(savedPath)
	if err != nil {
		t.Fatalf("expected persisted report at %s: %v", savedPath, err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected file mode 0600, got %o", perm)
	}

	loaded, ok := LoadLatest(dataDir, ws.ID)
	if !ok {
		t.Fatalf("LoadLatest returned ok=false")
	}
	if loaded.ID != rep.ID || loaded.FailedChecks != 1 || len(loaded.Checks) != 2 {
		t.Fatalf("loaded report mismatch: got %+v, want ID=%s", loaded, rep.ID)
	}

	if _, ok := LoadLatest(dataDir, "ws-does-not-exist"); ok {
		t.Fatalf("expected LoadLatest=false for missing workspace")
	}
	if _, ok := LoadLatest(dataDir, "../escape"); ok {
		t.Fatalf("expected LoadLatest=false for traversal workspace ID")
	}

	// BuildAutofixPrompt: empty checkID selects first failed check
	chk, prompt, ok := BuildAutofixPrompt(loaded, "")
	if !ok {
		t.Fatalf("BuildAutofixPrompt returned ok=false")
	}
	if chk.ID != c1.ID {
		t.Fatalf("expected autofix check %s, got %s", c1.ID, chk.ID)
	}
	for _, needle := range []string{repoFail, "TS2322", "Exit-Code: 2", c1.Command, "Root-Cause"} {
		if !strings.Contains(prompt, needle) {
			t.Fatalf("expected autofix prompt to contain %q, got:\n%s", needle, prompt)
		}
	}

	// BuildAutofixPrompt: passing checkID should return false
	if _, _, ok := BuildAutofixPrompt(loaded, c0.ID); ok {
		t.Fatalf("expected BuildAutofixPrompt to reject passing checkID")
	}

	// BuildAutofixPrompt: specific failing checkID succeeds
	chk2, _, ok := BuildAutofixPrompt(loaded, c1.ID)
	if !ok || chk2.ID != c1.ID {
		t.Fatalf("expected BuildAutofixPrompt with explicit failing checkID to succeed")
	}
}

func TestRunWorkspace_LayerFilterAndOutputTruncation(t *testing.T) {
	dataDir := t.TempDir()
	repo := t.TempDir()

	ws := config.Workspace{
		ID:   "ws-filter-test",
		Name: "Filter Test",
		Path: repo,
		Layers: []config.LayerConfig{
			{
				ID:       "only-this",
				Name:     "Only This",
				Path:     repo,
				PostHook: "awk 'BEGIN { for (i = 1; i <= 600; i++) printf \"line-%04d-xxxxxxxxxxxxxxxxxxxxxxxx\\n\", i; print \"FINAL_ERROR_MARKER\" }'",
			},
			{
				ID:       "skipped",
				Name:     "Skipped",
				Path:     repo,
				PostHook: "exit 1",
			},
		},
	}

	rep, err := RunWorkspace(context.Background(), dataDir, ws, "only-this")
	if err != nil {
		t.Fatalf("RunWorkspace with layerFilter failed: %v", err)
	}
	if !rep.Passed || rep.TotalChecks != 1 {
		t.Fatalf("expected 1 passing check, got passed=%v total=%d", rep.Passed, rep.TotalChecks)
	}
	out := rep.Checks[0].Output
	if len(out) > maxOutputBytes {
		t.Fatalf("expected output <= %d bytes, got %d", maxOutputBytes, len(out))
	}
	if !utf8.ValidString(out) {
		t.Fatalf("truncated output is not valid UTF-8")
	}
	if !strings.Contains(out, "FINAL_ERROR_MARKER") {
		t.Fatalf("expected tail truncation to preserve FINAL_ERROR_MARKER, got tail: %q", out[len(out)-80:])
	}

	// Unknown layer returns error
	if _, err := RunWorkspace(context.Background(), dataDir, ws, "unknown-layer"); err == nil {
		t.Fatalf("expected error for unknown layer filter")
	}

	// Root fallback when ws.Layers is empty
	wsRoot := config.Workspace{
		ID:   "ws-root-only",
		Name: "Single Repo",
		Path: repo,
	}
	repRoot, err := RunWorkspace(context.Background(), dataDir, wsRoot, "")
	if err != nil {
		t.Fatalf("RunWorkspace root fallback failed: %v", err)
	}
	if !repRoot.Passed || repRoot.TotalChecks != 0 || repRoot.Checks == nil {
		t.Fatalf("unexpected root fallback report: %+v", repRoot)
	}
}

func TestDetectChecks_LockfilesPythonNestedAndCustomConfig(t *testing.T) {
	t.Run("pnpm lockfile", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "pnpm-lock.yaml"), "lockfileVersion: '9.0'\n")
		writeFile(t, filepath.Join(dir, "package.json"), `{"scripts":{"build":"vite build","lint":"eslint .","test":"vitest"}}`)
		_, checks := DetectChecks(dir, "")
		if len(checks) != 3 || checks[0].Command != "pnpm run build" || checks[1].Command != "pnpm run lint" || checks[2].Command != "pnpm run test" {
			t.Fatalf("unexpected pnpm checks: %+v", checks)
		}
	})

	t.Run("yarn lockfile", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "yarn.lock"), "# yarn lockfile v1\n")
		writeFile(t, filepath.Join(dir, "package.json"), `{"scripts":{"test":"jest"}}`)
		_, checks := DetectChecks(dir, "")
		if len(checks) != 1 || checks[0].Command != "yarn run test" {
			t.Fatalf("unexpected yarn checks: %+v", checks)
		}
	})

	t.Run("bun lockfile", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "bun.lock"), "{}\n")
		writeFile(t, filepath.Join(dir, "package.json"), `{"scripts":{"test":"bun test"}}`)
		_, checks := DetectChecks(dir, "")
		if len(checks) != 1 || checks[0].Command != "bun run test" {
			t.Fatalf("unexpected bun checks: %+v", checks)
		}
	})

	t.Run("Python .venv pytest and ruff", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "pyproject.toml"), "[project]\nname = \"svc\"\n[tool.ruff]\nline-length = 100\n")
		writeFile(t, filepath.Join(dir, ".venv", "bin", "pytest"), "#!/bin/sh\n")
		writeFile(t, filepath.Join(dir, ".venv", "bin", "ruff"), "#!/bin/sh\n")
		stack, checks := DetectChecks(dir, "")
		if stack != "Python" || len(checks) != 2 {
			t.Fatalf("unexpected venv python detection: stack=%q checks=%+v", stack, checks)
		}
		if checks[0].Command != ".venv/bin/ruff check ." || checks[1].Command != ".venv/bin/pytest" {
			t.Fatalf("unexpected venv python commands: %+v", checks)
		}
	})

	t.Run("Python uv and poetry", func(t *testing.T) {
		uvDir := t.TempDir()
		writeFile(t, filepath.Join(uvDir, "pyproject.toml"), "[project]\nname = \"uv-app\"\n[tool.ruff]\n")
		writeFile(t, filepath.Join(uvDir, "uv.lock"), "version = 1\n")
		_, uvChecks := DetectChecks(uvDir, "")
		if len(uvChecks) != 2 || uvChecks[0].Command != "uv run ruff check ." || uvChecks[1].Command != "uv run pytest" {
			t.Fatalf("unexpected uv checks: %+v", uvChecks)
		}

		poetryDir := t.TempDir()
		writeFile(t, filepath.Join(poetryDir, "pyproject.toml"), "[tool.poetry]\nname = \"poetry-app\"\n")
		writeFile(t, filepath.Join(poetryDir, "poetry.lock"), "")
		_, poetryChecks := DetectChecks(poetryDir, "")
		if len(poetryChecks) != 1 || poetryChecks[0].Command != "poetry run pytest" {
			t.Fatalf("unexpected poetry checks: %+v", poetryChecks)
		}
	})

	t.Run("Nested frontend, web, and apps/* without go.mod", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "pnpm-lock.yaml"), "lockfileVersion: '9.0'\n")
		writeFile(t, filepath.Join(dir, "frontend", "package.json"), `{"scripts":{"build":"vite build"}}`)
		writeFile(t, filepath.Join(dir, "web", "package.json"), `{"scripts":{"lint":"eslint ."}}`)
		writeFile(t, filepath.Join(dir, "apps", "admin", "package.json"), `{"scripts":{"test":"vitest"}}`)

		stack, checks := DetectChecks(dir, "")
		if stack != "Node/TS" || len(checks) != 3 {
			t.Fatalf("expected 3 nested JS checks without go.mod, got stack=%q checks=%+v", stack, checks)
		}
		if checks[0].Command != "cd frontend && pnpm run build" ||
			checks[1].Command != "cd web && pnpm run lint" ||
			checks[2].Command != "cd apps/admin && pnpm run test" {
			t.Fatalf("unexpected nested checks: %+v", checks)
		}
	})

	t.Run("Custom .agent/quality.json merge and override", func(t *testing.T) {
		mergeDir := t.TempDir()
		writeFile(t, filepath.Join(mergeDir, "go.mod"), "module example.com/m\n")
		writeFile(t, filepath.Join(mergeDir, ".agent", "quality.json"), `{
			"mode": "merge",
			"checks": [
				{"name": "Security Audit", "command": "govulncheck ./..."}
			]
		}`)
		stackM, checksM := DetectChecks(mergeDir, "")
		if stackM != "Go" || len(checksM) != 3 || checksM[2].Command != "govulncheck ./..." {
			t.Fatalf("unexpected merge checks: stack=%q checks=%+v", stackM, checksM)
		}

		overrideDir := t.TempDir()
		writeFile(t, filepath.Join(overrideDir, "go.mod"), "module example.com/o\n")
		writeFile(t, filepath.Join(overrideDir, ".agent", "quality.json"), `{
			"mode": "override",
			"stack": "Custom Go",
			"checks": [
				{"name": "Fast Unit Tests", "command": "go test -short ./..."}
			]
		}`)
		stackO, checksO := DetectChecks(overrideDir, "")
		if stackO != "Custom Go" || len(checksO) != 1 || checksO[0].Command != "go test -short ./..." {
			t.Fatalf("unexpected override checks: stack=%q checks=%+v", stackO, checksO)
		}
	})
}

func TestRunWorkspace_CIEnvCanceledAndProcessGroupKill(t *testing.T) {
	t.Run("CI=true is injected into check env", func(t *testing.T) {
		repo := t.TempDir()
		ws := config.Workspace{
			ID:   "ws-ci-env",
			Name: "CI Env Test",
			Path: repo,
			Layers: []config.LayerConfig{
				{ID: "app", Name: "App", Path: repo, PostHook: `echo "CI=$CI"`},
			},
		}
		rep, err := RunWorkspace(context.Background(), "", ws, "")
		if err != nil {
			t.Fatalf("RunWorkspace: %v", err)
		}
		if !rep.Passed || len(rep.Checks) != 1 || !strings.Contains(rep.Checks[0].Output, "CI=true") {
			t.Fatalf("expected CI=true in output, got %+v", rep)
		}
	})

	t.Run("Pre-canceled context returns Passed=false and error", func(t *testing.T) {
		repo := t.TempDir()
		ws := config.Workspace{
			ID:   "ws-cancel",
			Name: "Cancel Test",
			Path: repo,
			Layers: []config.LayerConfig{
				{ID: "app", Name: "App", Path: repo, PostHook: "echo should-not-run"},
			},
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		rep, err := RunWorkspace(ctx, "", ws, "")
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled error, got %v", err)
		}
		if rep == nil || rep.Passed || !rep.Canceled {
			t.Fatalf("canceled run MUST report Passed=false and Canceled=true, got %+v", rep)
		}
	})

	t.Run("Process group kill terminates backgrounded child on timeout", func(t *testing.T) {
		origTimeout := checkTimeout
		checkTimeout = 250 * time.Millisecond
		defer func() { checkTimeout = origTimeout }()

		repo := t.TempDir()
		ws := config.Workspace{
			ID:   "ws-pgid-kill",
			Name: "PGID Kill",
			Path: repo,
			Layers: []config.LayerConfig{
				{ID: "app", Name: "App", Path: repo, PostHook: "sh -c 'sleep 30 & wait'"},
			},
		}
		start := time.Now()
		rep, err := RunWorkspace(context.Background(), "", ws, "")
		elapsed := time.Since(start)
		if err != nil {
			t.Fatalf("RunWorkspace unexpected top-level err: %v", err)
		}
		if rep.Passed || len(rep.Checks) != 1 || rep.Checks[0].ExitCode != 124 {
			t.Fatalf("expected timed-out check with exitCode 124, got %+v", rep)
		}
		if elapsed > 4*time.Second {
			t.Fatalf("process group kill took too long (%s); child process may have lingered", elapsed)
		}
	})
}

