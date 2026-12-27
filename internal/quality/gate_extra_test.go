package quality

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestDetectChecks_StackDetectionEdgeCases(t *testing.T) {
	t.Run("Multi-stack deduplicates repeated stack labels", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/all\n")
		writeFile(t, filepath.Join(dir, "angular.json"), `{"version": 1}`)
		writeFile(t, filepath.Join(dir, "package.json"), `{"scripts":{"build":"ng build"}}`)
		writeFile(t, filepath.Join(dir, "frontend", "angular.json"), `{"version": 1}`)
		writeFile(t, filepath.Join(dir, "frontend", "package.json"), `{"scripts":{"test":"ng test"}}`)
		writeFile(t, filepath.Join(dir, "Cargo.toml"), "[package]\nname = \"all\"\n")
		writeFile(t, filepath.Join(dir, "pyproject.toml"), "[project]\nname = \"all\"\n")

		stack, checks := DetectChecks(dir, "")
		if stack != "Go + Angular + Rust + Python" {
			t.Fatalf("unexpected combined stack: %q", stack)
		}
		if len(checks) != 6 {
			t.Fatalf("expected 6 checks, got %d: %+v", len(checks), checks)
		}
	})

	t.Run("Angular lockfile variants and nested lockfile precedence", func(t *testing.T) {
		cases := []struct {
			name     string
			lockfile string
			angular  bool
			testCmd  string
			wantCmd  string
		}{
			{
				name:     "yarn angular",
				lockfile: "yarn.lock",
				angular:  true,
				testCmd:  "ng test",
				wantCmd:  "yarn test --watch=false",
			},
			{
				name:     "bun.lockb angular",
				lockfile: "bun.lockb",
				angular:  true,
				testCmd:  "ng test",
				wantCmd:  "bun run test -- --watch=false",
			},
			{
				name:     "pnpm angular",
				lockfile: "pnpm-lock.yaml",
				angular:  true,
				testCmd:  "ng test",
				wantCmd:  "pnpm test -- --watch=false",
			},
			{
				name:     "package-lock.json ng test without angular.json",
				lockfile: "package-lock.json",
				angular:  false,
				testCmd:  "NG TEST --browsers=ChromeHeadless",
				wantCmd:  "npm test -- --watch=false",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				writeFile(t, filepath.Join(dir, tc.lockfile), "")
				if tc.angular {
					writeFile(t, filepath.Join(dir, "angular.json"), `{"version": 1}`)
				}
				writeFile(t, filepath.Join(dir, "package.json"), fmt.Sprintf(`{"scripts":{"test":%q}}`, tc.testCmd))

				_, checks := DetectChecks(dir, "")
				if len(checks) != 1 || checks[0].Command != tc.wantCmd {
					t.Fatalf("got checks=%+v, want single command %q", checks, tc.wantCmd)
				}
			})
		}

		// Nested directory lockfile must override the root repo lockfile.
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "pnpm-lock.yaml"), "")
		writeFile(t, filepath.Join(dir, "frontend", "yarn.lock"), "")
		writeFile(t, filepath.Join(dir, "frontend", "angular.json"), `{"version": 1}`)
		writeFile(t, filepath.Join(dir, "frontend", "package.json"), `{"scripts":{"test":"ng test"}}`)

		stack, checks := DetectChecks(dir, "")
		if stack != "Angular" || len(checks) != 1 || checks[0].Command != "cd frontend && yarn test --watch=false" {
			t.Fatalf("expected nested yarn lockfile precedence, got stack=%q checks=%+v", stack, checks)
		}
	})

	t.Run("Malformed or empty package.json produces no checks", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			body string
		}{
			{name: "invalid JSON", body: "{not-json"},
			{name: "no scripts", body: `{"name":"no-scripts"}`},
			{name: "empty scripts", body: `{"scripts":{"build":"   ","lint":"","test":" "}}`},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				writeFile(t, filepath.Join(dir, "package.json"), tc.body)

				stack, checks := DetectChecks(dir, "")
				if stack != "Node/TS" || len(checks) != 0 {
					t.Fatalf("expected Node/TS with 0 checks, got stack=%q checks=%+v", stack, checks)
				}
			})
		}
	})

	t.Run("Nested apps skips files, hidden dirs, node_modules, and sorts", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "apps", "README.md"), "not a dir\n")
		writeFile(t, filepath.Join(dir, "apps", ".hidden", "package.json"), `{"scripts":{"test":"vitest"}}`)
		writeFile(t, filepath.Join(dir, "apps", "node_modules", "package.json"), `{"scripts":{"test":"vitest"}}`)
		if err := os.MkdirAll(filepath.Join(dir, "apps", "empty"), 0o755); err != nil {
			t.Fatalf("mkdir empty app: %v", err)
		}
		writeFile(t, filepath.Join(dir, "apps", "zeta", "package.json"), `{"scripts":{"build":"vite build"}}`)
		writeFile(t, filepath.Join(dir, "apps", "alpha", "package.json"), `{"scripts":{"test":"vitest"}}`)

		stack, checks := DetectChecks(dir, "")
		if stack != "Node/TS" || len(checks) != 2 {
			t.Fatalf("expected 2 sorted app checks, got stack=%q checks=%+v", stack, checks)
		}
		if checks[0].Name != "App (alpha) Test" || checks[0].Command != "cd apps/alpha && npm run test" {
			t.Fatalf("unexpected first app check: %+v", checks[0])
		}
		if checks[1].Name != "App (zeta) Build" || checks[1].Command != "cd apps/zeta && npm run build" {
			t.Fatalf("unexpected second app check: %+v", checks[1])
		}
	})

	t.Run("Python ruff configs, pyproject tool sections, and venv locations", func(t *testing.T) {
		t.Run("ruff.toml only", func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "ruff.toml"), "line-length = 100\n")

			stack, checks := DetectChecks(dir, "")
			if stack != "Python" || len(checks) != 1 || checks[0].Command != "ruff check ." {
				t.Fatalf("unexpected ruff.toml checks: stack=%q checks=%+v", stack, checks)
			}
		})

		t.Run(".ruff.toml with poetry.lock", func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, ".ruff.toml"), "")
			writeFile(t, filepath.Join(dir, "poetry.lock"), "")

			_, checks := DetectChecks(dir, "")
			want := []string{"poetry run ruff check .", "poetry run pytest"}
			got := checkCommands(checks)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got commands %v, want %v", got, want)
			}
		})

		t.Run("pyproject.toml tool.uv without lockfile", func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "pyproject.toml"), "[tool.uv]\nmanaged = true\n[tool.ruff]\n")

			_, checks := DetectChecks(dir, "")
			want := []string{"uv run ruff check .", "uv run pytest"}
			got := checkCommands(checks)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got commands %v, want %v", got, want)
			}
		})

		t.Run("pyproject.toml tool.poetry and tool.ruff without lockfile", func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "pyproject.toml"), "[tool.poetry]\nname = \"svc\"\n[tool.ruff]\n")

			_, checks := DetectChecks(dir, "")
			want := []string{"poetry run ruff check .", "poetry run pytest"}
			got := checkCommands(checks)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got commands %v, want %v", got, want)
			}
		})

		t.Run("venv/bin and .venv/Scripts binaries", func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, "venv", "bin", "ruff"), "")
			writeFile(t, filepath.Join(dir, ".venv", "Scripts", "pytest.exe"), "")

			stack, checks := DetectChecks(dir, "")
			if stack != "Python" {
				t.Fatalf("expected Python stack, got %q", stack)
			}
			want := []string{"venv/bin/ruff check .", ".venv/Scripts/pytest.exe"}
			got := checkCommands(checks)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got commands %v, want %v", got, want)
			}
		})
	})
}

func TestDetectChecks_CustomConfigMergeAndOverrideEdgeCases(t *testing.T) {
	t.Run("override boolean shorthand with default Custom stack", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/a\n")
		writeFile(t, filepath.Join(dir, ".agent", "quality.json"), `{
			"override": true,
			"checks": [
				{"name": "   ", "command": "echo ok", "timeoutSec": 4}
			]
		}`)

		stack, checks := DetectChecks(dir, "")
		if stack != "Custom" || len(checks) != 1 {
			t.Fatalf("unexpected override bool result: stack=%q checks=%+v", stack, checks)
		}
		if checks[0].Name != "Custom Check" || checks[0].Command != "echo ok" || checks[0].TimeoutSec != minCheckTimeoutSec {
			t.Fatalf("unexpected normalized check: %+v", checks[0])
		}
	})

	t.Run("mode replace case-insensitive with empty checks yields Unknown", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, "go.mod"), "module example.com/b\n")
		writeFile(t, filepath.Join(dir, ".agent", "quality.json"), `{
			"mode": "  RePlAcE  ",
			"checks": [
				{"name": "Empty", "command": "   "}
			]
		}`)

		stack, checks := DetectChecks(dir, "")
		if stack != "Unknown" || len(checks) != 0 {
			t.Fatalf("expected Unknown with 0 checks, got stack=%q checks=%+v", stack, checks)
		}
	})

	t.Run("override keeps postHook and deduplicates matching custom check", func(t *testing.T) {
		dir := t.TempDir()
		writeFile(t, filepath.Join(dir, ".agent", "quality.json"), `{
			"mode": "override",
			"checks": [
				{"name": "Dup Hook", "command": "echo   hook-cmd"},
				{"name": "Second", "command": "echo second"}
			]
		}`)

		stack, checks := DetectChecks(dir, "echo hook-cmd")
		if stack != "Custom" || len(checks) != 2 {
			t.Fatalf("expected 2 checks (hook + second), got stack=%q checks=%+v", stack, checks)
		}
		if checks[0].Name != "Layer Post-Hook" || checks[1].Name != "Second" {
			t.Fatalf("unexpected checks order/names: %+v", checks)
		}
	})

	t.Run("merge sets stack only when no stack detected and deduplicates checks", func(t *testing.T) {
		emptyDir := t.TempDir()
		writeFile(t, filepath.Join(emptyDir, ".agent", "quality.json"), `{
			"stack": "  Custom Infra  ",
			"checks": [
				{"name": "", "command": "echo infra", "timeoutSec": 999}
			]
		}`)
		stackEmpty, checksEmpty := DetectChecks(emptyDir, "")
		if stackEmpty != "Custom Infra" || len(checksEmpty) != 1 || checksEmpty[0].Name != "Custom Check" || checksEmpty[0].TimeoutSec != maxCheckTimeoutSec {
			t.Fatalf("unexpected empty merge result: stack=%q checks=%+v", stackEmpty, checksEmpty)
		}

		goDir := t.TempDir()
		writeFile(t, filepath.Join(goDir, "go.mod"), "module example.com/merge\n")
		writeFile(t, filepath.Join(goDir, ".agent", "quality.json"), `{
			"mode": "merge",
			"stack": "Should Not Override",
			"checks": [
				{"name": "Blank Cmd", "command": "  "},
				{"name": "Dup Vet", "command": "go   vet   ./..."},
				{"name": "Extra", "command": "echo extra"}
			]
		}`)
		stackGo, checksGo := DetectChecks(goDir, "")
		if stackGo != "Go" || len(checksGo) != 3 {
			t.Fatalf("unexpected Go merge result: stack=%q checks=%+v", stackGo, checksGo)
		}
	})

	t.Run("corrupted or directory .agent/quality.json falls back to auto-detection", func(t *testing.T) {
		corruptDir := t.TempDir()
		writeFile(t, filepath.Join(corruptDir, "go.mod"), "module example.com/corrupt\n")
		writeFile(t, filepath.Join(corruptDir, ".agent", "quality.json"), "{invalid-json")

		stack, checks := DetectChecks(corruptDir, "")
		if stack != "Go" || len(checks) != 2 {
			t.Fatalf("expected fallback to Go checks on corrupt config, got stack=%q checks=%+v", stack, checks)
		}

		dirCfg := t.TempDir()
		writeFile(t, filepath.Join(dirCfg, "Cargo.toml"), "[package]\nname = \"c\"\n")
		if err := os.MkdirAll(filepath.Join(dirCfg, ".agent", "quality.json"), 0o755); err != nil {
			t.Fatalf("mkdir quality.json: %v", err)
		}
		stackRust, checksRust := DetectChecks(dirCfg, "")
		if stackRust != "Rust" || len(checksRust) != 1 {
			t.Fatalf("expected fallback to Rust checks when quality.json is a dir, got stack=%q checks=%+v", stackRust, checksRust)
		}
	})
}

func TestTimeoutClampingBoundaries(t *testing.T) {
	orig := checkTimeout
	checkTimeout = 77 * time.Second
	defer func() { checkTimeout = orig }()

	cases := []struct {
		in      int
		wantSec int
		wantDur time.Duration
	}{
		{in: -10, wantSec: 0, wantDur: 77 * time.Second},
		{in: -1, wantSec: 0, wantDur: 77 * time.Second},
		{in: 0, wantSec: 0, wantDur: 77 * time.Second},
		{in: 1, wantSec: minCheckTimeoutSec, wantDur: 10 * time.Second},
		{in: 9, wantSec: minCheckTimeoutSec, wantDur: 10 * time.Second},
		{in: 10, wantSec: 10, wantDur: 10 * time.Second},
		{in: 11, wantSec: 11, wantDur: 11 * time.Second},
		{in: 599, wantSec: 599, wantDur: 599 * time.Second},
		{in: 600, wantSec: 600, wantDur: 600 * time.Second},
		{in: 601, wantSec: maxCheckTimeoutSec, wantDur: 600 * time.Second},
		{in: 9999, wantSec: maxCheckTimeoutSec, wantDur: 600 * time.Second},
	}

	for _, tc := range cases {
		if got := clampCheckTimeoutSec(tc.in); got != tc.wantSec {
			t.Errorf("clampCheckTimeoutSec(%d) = %d, want %d", tc.in, got, tc.wantSec)
		}
		if got := resolveCheckTimeout(tc.in); got != tc.wantDur {
			t.Errorf("resolveCheckTimeout(%d) = %s, want %s", tc.in, got, tc.wantDur)
		}
	}
}

func TestHistoryPruningAndCorruptionRecovery(t *testing.T) {
	t.Run("LoadHistory invalid identifiers and edge files", func(t *testing.T) {
		dataDir := t.TempDir()
		for _, tc := range []struct {
			dd, ws string
		}{
			{dd: "", ws: "ws"},
			{dd: "   ", ws: "ws"},
			{dd: dataDir, ws: ""},
			{dd: dataDir, ws: "bad/id"},
			{dd: dataDir, ws: `bad\id`},
			{dd: dataDir, ws: "bad..id"},
		} {
			if _, err := LoadHistory(tc.dd, tc.ws); err == nil {
				t.Errorf("expected LoadHistory(%q, %q) error", tc.dd, tc.ws)
			}
		}

		// Whitespace-only history file returns empty slice.
		writeFile(t, filepath.Join(dataDir, "quality", "ws-empty_history.json"), "  \n\t ")
		hist, err := LoadHistory(dataDir, "ws-empty")
		if err != nil || hist == nil || len(hist) != 0 {
			t.Fatalf("expected empty slice for blank history, got hist=%#v err=%v", hist, err)
		}

		// JSON null returns empty slice.
		writeFile(t, filepath.Join(dataDir, "quality", "ws-null_history.json"), "null")
		hist, err = LoadHistory(dataDir, "ws-null")
		if err != nil || hist == nil || len(hist) != 0 {
			t.Fatalf("expected empty slice for null history, got hist=%#v err=%v", hist, err)
		}

		// Corrupted JSON returns error.
		writeFile(t, filepath.Join(dataDir, "quality", "ws-bad_history.json"), "{corrupt")
		if _, err := LoadHistory(dataDir, "ws-bad"); err == nil {
			t.Fatalf("expected error for corrupted history JSON")
		}

		// Directory at history path triggers non-NotExist read error.
		if err := os.MkdirAll(filepath.Join(dataDir, "quality", "ws-dir_history.json"), 0o755); err != nil {
			t.Fatalf("mkdir history dir: %v", err)
		}
		if _, err := LoadHistory(dataDir, "ws-dir"); err == nil {
			t.Fatalf("expected error when history path is a directory")
		}
	})

	t.Run("SaveReport validation, write error, corruption recovery, and over-cap pruning", func(t *testing.T) {
		if err := SaveReport(t.TempDir(), nil); err == nil {
			t.Fatalf("expected error for nil report")
		}
		if err := SaveReport("", &Report{WorkspaceID: "ws"}); err == nil {
			t.Fatalf("expected error for empty dataDir")
		}
		if err := SaveReport(t.TempDir(), &Report{WorkspaceID: "../escape"}); err == nil {
			t.Fatalf("expected error for invalid workspaceID")
		}

		// Regular file as dataDir makes writeAtomicJSON fail.
		blocker := filepath.Join(t.TempDir(), "not-a-dir")
		writeFile(t, blocker, "file")
		if err := SaveReport(blocker, &Report{ID: "q1", WorkspaceID: "ws"}); err == nil {
			t.Fatalf("expected write error when dataDir is a file")
		}

		// Recovery from corrupt existing history file.
		dataDir := t.TempDir()
		wsID := "ws-recover"
		writeFile(t, filepath.Join(dataDir, "quality", wsID+"_history.json"), "<<<not-json>>>")
		rep := &Report{
			ID:           "qrep-recovered",
			WorkspaceID:  wsID,
			Passed:       true,
			TotalChecks:  1,
			PassedChecks: 1,
			CreatedAt:    time.Now().UTC(),
			Checks:       []CheckResult{{ID: "chk-1", Output: "drop me in summary"}},
		}
		if err := SaveReport(dataDir, rep); err != nil {
			t.Fatalf("SaveReport recovery failed: %v", err)
		}
		hist, err := LoadHistory(dataDir, wsID)
		if err != nil || len(hist) != 1 || hist[0].ID != "qrep-recovered" || len(hist[0].Checks) != 0 {
			t.Fatalf("expected clean history recovery with 1 compact entry, got hist=%+v err=%v", hist, err)
		}

		// Pre-populated over-cap history (28 entries) is pruned to latest 20 after saving #29.
		wsPrune := "ws-prune"
		seed := make([]Report, 0, 28)
		for i := 1; i <= 28; i++ {
			seed = append(seed, Report{ID: fmt.Sprintf("seed-%02d", i), WorkspaceID: wsPrune})
		}
		raw, err := json.Marshal(seed)
		if err != nil {
			t.Fatalf("marshal seed: %v", err)
		}
		writeFile(t, filepath.Join(dataDir, "quality", wsPrune+"_history.json"), string(raw))
		if err := SaveReport(dataDir, &Report{ID: "seed-29", WorkspaceID: wsPrune, Passed: true}); err != nil {
			t.Fatalf("SaveReport prune failed: %v", err)
		}
		pruned, err := LoadHistory(dataDir, wsPrune)
		if err != nil {
			t.Fatalf("LoadHistory after prune: %v", err)
		}
		if len(pruned) != maxHistoryEntries {
			t.Fatalf("expected %d entries after prune, got %d", maxHistoryEntries, len(pruned))
		}
		if pruned[0].ID != "seed-10" || pruned[len(pruned)-1].ID != "seed-29" {
			t.Fatalf("unexpected pruned range: first=%q last=%q", pruned[0].ID, pruned[len(pruned)-1].ID)
		}
	})
}

func TestLoadLatest_CorruptionAndNullChecks(t *testing.T) {
	dataDir := t.TempDir()

	if _, ok := LoadLatest("", "ws"); ok {
		t.Fatalf("expected false for empty dataDir")
	}
	if _, ok := LoadLatest(dataDir, `ws\bad`); ok {
		t.Fatalf("expected false for backslash workspaceID")
	}

	writeFile(t, filepath.Join(dataDir, "quality", "ws-corrupt.json"), "{broken")
	if _, ok := LoadLatest(dataDir, "ws-corrupt"); ok {
		t.Fatalf("expected false for corrupted latest report")
	}

	writeFile(t, filepath.Join(dataDir, "quality", "ws-null-checks.json"), `{"id":"q-null","workspaceId":"ws-null-checks","checks":null}`)
	rep, ok := LoadLatest(dataDir, "ws-null-checks")
	if !ok || rep == nil || rep.Checks == nil || len(rep.Checks) != 0 {
		t.Fatalf("expected non-nil empty Checks slice, got ok=%v rep=%#v", ok, rep)
	}
}

func TestRunWorkspace_EdgeCasesAndCancellation(t *testing.T) {
	t.Run("nil ctx, dedup across layers sharing repo, and default names", func(t *testing.T) {
		repo := t.TempDir()
		ws := config.Workspace{
			ID:   "ws-dedup",
			Path: repo,
			Layers: []config.LayerConfig{
				{ID: "layer-a", Name: "", Path: repo, PostHook: "echo shared"},
				{ID: "layer-b", Name: "Layer B", Path: ".", PostHook: "echo   shared"},
			},
		}
		//lint:ignore SA1012 intentionally verifying RunWorkspace handles a nil context
		rep, err := RunWorkspace(nil, "", ws, "")
		if err != nil {
			t.Fatalf("RunWorkspace(nil) failed: %v", err)
		}
		if !rep.Passed || rep.TotalChecks != 1 {
			t.Fatalf("expected 1 deduplicated passing check, got passed=%v total=%d", rep.Passed, rep.TotalChecks)
		}
		if rep.Checks[0].LayerName != "layer-a" {
			t.Fatalf("expected blank layer name to fall back to ID layer-a, got %q", rep.Checks[0].LayerName)
		}
	})

	t.Run("root layer filter accepts root, rejects others, and defaults workspace name", func(t *testing.T) {
		repo := t.TempDir()
		ws := config.Workspace{ID: "ws-root-filter", Path: repo}
		if _, err := RunWorkspace(context.Background(), "", ws, "other"); err == nil {
			t.Fatalf("expected error for non-root filter with no layers")
		}
		rep, err := RunWorkspace(context.Background(), "", ws, "root")
		if err != nil || !rep.Passed {
			t.Fatalf("expected root filter to succeed, got rep=%+v err=%v", rep, err)
		}
		targets, err := resolveTargets(ws, "root")
		if err != nil || len(targets) != 1 || targets[0].layerName != "Workspace" {
			t.Fatalf("expected default layerName Workspace, got targets=%+v err=%v", targets, err)
		}
	})

	t.Run("persist failure returns report and wrapped error", func(t *testing.T) {
		repo := t.TempDir()
		blocker := filepath.Join(t.TempDir(), "blocker")
		writeFile(t, blocker, "x")
		ws := config.Workspace{
			ID:   "ws-persist-fail",
			Name: "Persist Fail",
			Path: repo,
			Layers: []config.LayerConfig{
				{ID: "a", Path: repo, PostHook: "echo hi"},
			},
		}
		rep, err := RunWorkspace(context.Background(), blocker, ws, "")
		if err == nil || !strings.Contains(err.Error(), "persist quality report") {
			t.Fatalf("expected wrapped persist error, got %v", err)
		}
		if rep == nil || !rep.Passed || rep.TotalChecks != 1 {
			t.Fatalf("expected completed report alongside persist error, got %+v", rep)
		}
	})

	t.Run("timeout messages with empty and non-empty output", func(t *testing.T) {
		orig := checkTimeout
		checkTimeout = 200 * time.Millisecond
		defer func() { checkTimeout = orig }()

		repo := t.TempDir()
		emptyRes := runSingleCheck(context.Background(), layerTarget{repoPath: repo}, "Custom", PlannedCheck{
			Name: "Silent Timeout", Command: "sleep 10",
		})
		if emptyRes.Passed || emptyRes.ExitCode != 124 || emptyRes.Output != "Quality-Check Zeitlimit überschritten (Timeout)." {
			t.Fatalf("unexpected silent timeout result: %+v", emptyRes)
		}

		partialRes := runSingleCheck(context.Background(), layerTarget{repoPath: repo}, "Custom", PlannedCheck{
			Name: "Noisy Timeout", Command: "echo partial-line; sleep 10",
		})
		if partialRes.Passed || partialRes.ExitCode != 124 || !strings.Contains(partialRes.Output, "partial-line") || !strings.Contains(partialRes.Output, "[Quality-Check Zeitlimit überschritten]") {
			t.Fatalf("unexpected partial timeout result: %+v", partialRes)
		}
	})

	t.Run("mid-run cancellation with empty and non-empty output", func(t *testing.T) {
		cases := []struct {
			name        string
			cmdTemplate string
			wantSubstr  string
		}{
			{
				name:        "empty output",
				cmdTemplate: "touch %q; sleep 10",
				wantSubstr:  "Quality-Check abgebrochen.",
			},
			{
				name:        "non-empty output",
				cmdTemplate: "echo before-cancel; touch %q; sleep 10",
				wantSubstr:  "[Quality-Check abgebrochen]",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				repo := t.TempDir()
				ready := filepath.Join(repo, "ready")
				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()

				done := make(chan struct{})
				go func() {
					defer close(done)
					waitForFile(t, ready, 3*time.Second)
					cancel()
				}()

				ws := config.Workspace{
					ID:   "ws-mid-cancel",
					Name: "Mid Cancel",
					Path: repo,
					Layers: []config.LayerConfig{
						{ID: "first", Path: repo, PostHook: fmt.Sprintf(tc.cmdTemplate, ready)},
						{ID: "second", Path: repo, PostHook: "echo should-not-run"},
					},
				}
				rep, err := RunWorkspace(ctx, "", ws, "")
				<-done
				if !errors.Is(err, context.Canceled) {
					t.Fatalf("expected context.Canceled, got %v", err)
				}
				if rep == nil || rep.Passed || !rep.Canceled || len(rep.Checks) != 1 {
					t.Fatalf("expected canceled report with 1 executed check, got %+v", rep)
				}
				if rep.Checks[0].ExitCode != 130 || !strings.Contains(rep.Checks[0].Output, tc.wantSubstr) {
					t.Fatalf("unexpected canceled check result: %+v", rep.Checks[0])
				}
			})
		}
	})

	t.Run("non-ExitError exec failure sets exitCode 1", func(t *testing.T) {
		missingDir := filepath.Join(t.TempDir(), "does-not-exist")
		res := runSingleCheck(context.Background(), layerTarget{repoPath: missingDir}, "Custom", PlannedCheck{
			Name: "Missing Dir", Command: "echo nope",
		})
		if res.Passed || res.ExitCode != 1 || strings.TrimSpace(res.Output) == "" {
			t.Fatalf("unexpected non-ExitError result: %+v", res)
		}
	})
}

func TestHelpers_PathsTruncationEnvAutofixAndCancelNilProcess(t *testing.T) {
	t.Run("resolveLayerPath", func(t *testing.T) {
		wsPath := filepath.Join(string(filepath.Separator), "tmp", "ws")
		if got := resolveLayerPath(wsPath, "  "); got != wsPath {
			t.Fatalf("empty layerPath got %q, want %q", got, wsPath)
		}
		if got := resolveLayerPath(wsPath, filepath.Join("sub", "..", "api")); got != filepath.Clean(filepath.Join(wsPath, "api")) {
			t.Fatalf("relative layerPath got %q", got)
		}
		abs := filepath.Join(wsPath, "a", "..", "b")
		if got := resolveLayerPath(wsPath, abs); got != filepath.Clean(abs) {
			t.Fatalf("abs layerPath got %q, want %q", got, filepath.Clean(abs))
		}
		if home, err := os.UserHomeDir(); err == nil {
			if got := resolveLayerPath(wsPath, "~"); got != filepath.Clean(home) {
				t.Fatalf("~ got %q, want %q", got, filepath.Clean(home))
			}
			wantSub := filepath.Clean(filepath.Join(home, "proj", "app"))
			if got := resolveLayerPath(wsPath, "~/proj/app"); got != wantSub {
				t.Fatalf("~/proj/app got %q, want %q", got, wantSub)
			}
		}
	})

	t.Run("truncateTailUTF8", func(t *testing.T) {
		if got := truncateTailUTF8("abc", 0); got != "abc" {
			t.Fatalf("maxBytes=0 got %q", got)
		}
		if got := truncateTailUTF8("abc", 10); got != "abc" {
			t.Fatalf("short string got %q", got)
		}
		// maxBytes smaller than prefix hits keep <= 0 branch.
		small := truncateTailUTF8("0123456789abcdefghijklmnopqrstuvwxyz", 8)
		if !strings.HasSuffix(small, "stuvwxyz") {
			t.Fatalf("small maxBytes unexpected suffix: %q", small)
		}
		// Split directly inside a 4-byte UTF-8 rune ("🚀").
		payload := strings.Repeat("a", 50) + "🚀" + strings.Repeat("b", 10)
		// prefix length is 38 bytes; choose maxBytes so keep cuts mid-emoji.
		const prefixLen = len("... (Ausgabe gekürzt, letzte ~12KB)\n")
		maxBytes := prefixLen + len("b")*10 + 2
		got := truncateTailUTF8(payload, maxBytes)
		if !utf8.ValidString(got) {
			t.Fatalf("expected valid UTF-8 after truncation, got %q", got)
		}
		if !strings.HasSuffix(got, strings.Repeat("b", 10)) {
			t.Fatalf("expected tail preserved, got %q", got)
		}
	})

	t.Run("withEnvVar replaces existing entry and appends missing", func(t *testing.T) {
		got := withEnvVar([]string{"FOO=1", "CI=false", "BAR=2"}, "CI", "true")
		want := []string{"FOO=1", "BAR=2", "CI=true"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("withEnvVar got %v, want %v", got, want)
		}
	})

	t.Run("BuildAutofixPrompt edge cases and fallbacks", func(t *testing.T) {
		if _, _, ok := BuildAutofixPrompt(nil, ""); ok {
			t.Fatalf("expected false for nil report")
		}
		if _, _, ok := BuildAutofixPrompt(&Report{}, ""); ok {
			t.Fatalf("expected false for empty checks")
		}
		rep := &Report{
			WorkspaceID: "ws-fallback-id",
			Checks: []CheckResult{
				{ID: "chk-pass", Passed: true},
				{ID: "chk-fail", LayerID: "layer-1", RepoPath: "/repo", Name: "Lint", Command: "lint", Passed: false, ExitCode: 1, Output: "   "},
			},
		}
		if _, _, ok := BuildAutofixPrompt(rep, "missing-id"); ok {
			t.Fatalf("expected false for unknown failing checkID")
		}
		_, prompt, ok := BuildAutofixPrompt(rep, "")
		if !ok {
			t.Fatalf("expected autofix prompt for failed check")
		}
		for _, needle := range []string{"ws-fallback-id", "layer-1 (layer-1)", "Stack: Unknown", "(keine Ausgabe erfasst)"} {
			if !strings.Contains(prompt, needle) {
				t.Fatalf("expected prompt to contain %q, got:\n%s", needle, prompt)
			}
		}
	})

	t.Run("configureProcessGroup cancel with nil process is safe", func(t *testing.T) {
		cmd := exec.Command("true")
		configureProcessGroup(cmd)
		if cmd.Cancel == nil {
			t.Fatalf("expected cmd.Cancel to be configured")
		}
		if err := cmd.Cancel(); err != nil {
			t.Fatalf("expected nil error canceling unstarted process, got %v", err)
		}
	})
}

func checkCommands(checks []PlannedCheck) []string {
	out := make([]string, len(checks))
	for i, c := range checks {
		out[i] = c.Command
	}
	return out
}

func waitForFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("timed out waiting for sentinel file %s", path)
}
