package scripts

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestBuildCommand_ValidationAndAllSources(t *testing.T) {
	ctx := context.Background()

	valid := []struct {
		name   string
		script ProjectScript
		want   []string
	}{
		{name: "npm", script: ProjectScript{Source: "npm", Command: "npm run build"}, want: []string{"npm", "run", "build"}},
		{name: "pnpm", script: ProjectScript{Source: "npm", Command: "pnpm run dev:ui"}, want: []string{"pnpm", "run", "dev:ui"}},
		{name: "yarn", script: ProjectScript{Source: "npm", Command: "yarn run test"}, want: []string{"yarn", "run", "test"}},
		{name: "bun", script: ProjectScript{Source: "npm", Command: "bun run lint"}, want: []string{"bun", "run", "lint"}},
		{name: "make", script: ProjectScript{Source: "make", Name: "build-all"}, want: []string{"make", "build-all"}},
		{name: "go", script: ProjectScript{Source: "go", Command: "go vet ./..."}, want: []string{"go", "vet", "./..."}},
		{name: "cargo", script: ProjectScript{Source: "cargo", Command: "cargo check"}, want: []string{"cargo", "check"}},
		{name: "docker", script: ProjectScript{Source: "docker", Command: "docker compose ps"}, want: []string{"docker", "compose", "ps"}},
		{name: "pytest", script: ProjectScript{Source: "python", Command: "pytest"}, want: []string{"pytest"}},
		{name: "pytest-venv-posix", script: ProjectScript{Source: "python", Command: ".venv/bin/pytest"}, want: []string{".venv/bin/pytest"}},
		{name: "pytest-venv-win", script: ProjectScript{Source: "python", Command: "venv/Scripts/pytest.exe"}, want: []string{"venv/Scripts/pytest.exe"}},
		{name: "ruff", script: ProjectScript{Source: "python", Command: "ruff check ."}, want: []string{"ruff", "check", "."}},
		{name: "ruff-venv", script: ProjectScript{Source: "python", Command: "venv/bin/ruff check ."}, want: []string{"venv/bin/ruff", "check", "."}},
		{name: "uv-pytest", script: ProjectScript{Source: "python", Command: "uv run pytest"}, want: []string{"uv", "run", "pytest"}},
		{name: "uv-ruff", script: ProjectScript{Source: "python", Command: "uv run ruff check ."}, want: []string{"uv", "run", "ruff", "check", "."}},
		{name: "poetry-pytest", script: ProjectScript{Source: "python", Command: "poetry run pytest"}, want: []string{"poetry", "run", "pytest"}},
		{name: "poetry-ruff", script: ProjectScript{Source: "python", Command: "poetry run ruff check ."}, want: []string{"poetry", "run", "ruff", "check", "."}},
	}

	for _, tc := range valid {
		t.Run("valid/"+tc.name, func(t *testing.T) {
			cmd, err := buildCommand(ctx, tc.script)
			if err != nil {
				t.Fatalf("buildCommand(%+v) unexpected error: %v", tc.script, err)
			}
			if len(cmd.Args) != len(tc.want) {
				t.Fatalf("Args = %v, want %v", cmd.Args, tc.want)
			}
			for i := range tc.want {
				if cmd.Args[i] != tc.want[i] {
					t.Fatalf("Args[%d] = %q, want %q (all=%v)", i, cmd.Args[i], tc.want[i], cmd.Args)
				}
			}
		})
	}

	invalid := []struct {
		name   string
		script ProjectScript
	}{
		{name: "npm-too-few-parts", script: ProjectScript{Source: "npm", Command: "npm test"}},
		{name: "npm-wrong-subcmd", script: ProjectScript{Source: "npm", Command: "npm exec build"}},
		{name: "npm-too-many-parts", script: ProjectScript{Source: "npm", Command: "npm run build extra"}},
		{name: "npm-unsupported-pm", script: ProjectScript{Source: "npm", Command: "pipenv run build"}},
		{name: "npm-unsafe-name", script: ProjectScript{Source: "npm", Command: "npm run bad;id"}},
		{name: "make-leading-underscore", script: ProjectScript{Source: "make", Name: "_internal"}},
		{name: "make-leading-dot", script: ProjectScript{Source: "make", Name: ".PHONY"}},
		{name: "make-unsafe-chars", script: ProjectScript{Source: "make", Name: "build;id"}},
		{name: "go-missing-subcmd", script: ProjectScript{Source: "go", Command: "go"}},
		{name: "go-wrong-bin", script: ProjectScript{Source: "go", Command: "echo test"}},
		{name: "cargo-missing-subcmd", script: ProjectScript{Source: "cargo", Command: "cargo"}},
		{name: "cargo-wrong-bin", script: ProjectScript{Source: "cargo", Command: "rustc --version"}},
		{name: "python-empty", script: ProjectScript{Source: "python", Command: ""}},
		{name: "python-arbitrary-bin", script: ProjectScript{Source: "python", Command: "/usr/bin/pytest"}},
		{name: "python-pytest-extra-arg", script: ProjectScript{Source: "python", Command: "pytest -k foo"}},
		{name: "python-ruff-wrong-args", script: ProjectScript{Source: "python", Command: "ruff format ."}},
		{name: "python-uv-bad-tool", script: ProjectScript{Source: "python", Command: "uv run python"}},
		{name: "python-poetry-bad-ruff", script: ProjectScript{Source: "python", Command: "poetry run ruff check /tmp"}},
		{name: "unsupported-source", script: ProjectScript{Source: "bash", Command: "echo hi"}},
	}

	for _, tc := range invalid {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			if _, err := buildCommand(ctx, tc.script); err == nil {
				t.Fatalf("buildCommand(%+v) succeeded, want error", tc.script)
			}
		})
	}
}

func TestDiscoverWorkspace_EdgeCasesAndFiltering(t *testing.T) {
	missingDir := filepath.Join(t.TempDir(), "does-not-exist")
	root := t.TempDir()

	// Root package-lock.json inherited by nested apps without their own lockfile.
	mustWriteFile(t, filepath.Join(root, "package-lock.json"), `{"lockfileVersion":3}`)
	// Invalid JSON package.json at root should be ignored gracefully.
	mustWriteFile(t, filepath.Join(root, "package.json"), `{invalid`)

	// Nested apps/: hidden dir, node_modules, regular file, and dir without package.json skipped.
	mustWriteFile(t, filepath.Join(root, "apps", ".hidden", "package.json"), `{"scripts":{"dev":"x"}}`)
	mustWriteFile(t, filepath.Join(root, "apps", "node_modules", "package.json"), `{"scripts":{"dev":"x"}}`)
	mustWriteFile(t, filepath.Join(root, "apps", "README.md"), "not a dir\n")
	if err := os.MkdirAll(filepath.Join(root, "apps", "empty-app"), 0o755); err != nil {
		t.Fatal(err)
	}
	mustWriteFile(t, filepath.Join(root, "apps", "zeta", "bun.lockb"), "bun")
	mustWriteFile(t, filepath.Join(root, "apps", "zeta", "package.json"), `{"scripts":{"dev":"bun dev"}}`)
	// Priority sorting test: alpha/zeta (unprioritized) vs prioritized keys.
	mustWriteFile(t, filepath.Join(root, "apps", "alpha", "package.json"), `{
  "scripts": {
    "zebra": "echo z",
    "alpha": "echo a",
    "format": "prettier .",
    "check": "tsc --noEmit",
    "start": "node .",
    "build": "vite build"
  }
}`)

	// GNUmakefile fallback with duplicate targets, non-target lines, and long ## description.
	longDesc := strings.Repeat("d", maxDescBytes+40)
	gnuDir := t.TempDir()
	mustWriteFile(t, filepath.Join(gnuDir, "GNUmakefile"), strings.Join([]string{
		"FOO = bar",
		"PHONY: all",
		".secret:",
		"\t@echo no",
		"_hidden:",
		"\t@echo no",
		"lint: ## " + longDesc,
		"\t@echo lint1",
		"lint: ## duplicate ignored",
		"\t@echo lint2",
		"all: lint",
	}, "\n"))

	// Lowercase makefile candidate + compose.yaml.
	lowerMakeDir := t.TempDir()
	mustWriteFile(t, filepath.Join(lowerMakeDir, "makefile"), "verify:\n\t@echo ok\n")
	mustWriteFile(t, filepath.Join(lowerMakeDir, "compose.yaml"), "services: {}\n")

	// Python edge cases: requirements.txt + .ruff.toml + pyproject [tool.uv], plus venv/bin fallback.
	pyReqDir := t.TempDir()
	mustWriteFile(t, filepath.Join(pyReqDir, "requirements.txt"), "pytest\n")
	mustWriteFile(t, filepath.Join(pyReqDir, ".ruff.toml"), "line-length = 100\n")
	mustWriteFile(t, filepath.Join(pyReqDir, "pyproject.toml"), "[tool.uv]\n")

	pyIniDir := t.TempDir()
	mustWriteFile(t, filepath.Join(pyIniDir, "pytest.ini"), "[pytest]\n")
	mustWriteFile(t, filepath.Join(pyIniDir, "docker-compose.yaml"), "services: {}\n")

	pySetupDir := t.TempDir()
	mustWriteFile(t, filepath.Join(pySetupDir, "setup.py"), "from setuptools import setup\n")
	mustWriteFile(t, filepath.Join(pySetupDir, "pyproject.toml"), `dependencies = ["ruff"]`+"\n")

	pyFallbackDir := t.TempDir()
	mustWriteFile(t, filepath.Join(pyFallbackDir, "pyproject.toml"), "[tool.poetry]\n")

	// Empty scripts package.json ignored cleanly.
	emptyPkgDir := t.TempDir()
	mustWriteFile(t, filepath.Join(emptyPkgDir, "package.json"), `{"scripts":{}}`)

	ws := config.Workspace{
		ID:   "ws-edge",
		Name: "Edge",
		Path: root,
		Layers: []config.LayerConfig{
			{ID: "", Name: "SkippedEmptyID", Path: root},
			{ID: "missing", Name: "Missing", Path: missingDir},
			{ID: "mono", Name: "", Path: root},
			{ID: "mono", Name: "DuplicateLayer", Path: gnuDir},
			{ID: "gnu", Path: gnuDir},
			{ID: "lowmake", Path: lowerMakeDir},
			{ID: "pyreq", Path: pyReqDir},
			{ID: "pyini", Path: pyIniDir},
			{ID: "pysetup", Path: pySetupDir},
			{ID: "pypoetry", Path: pyFallbackDir},
			{ID: "emptypkg", Path: emptyPkgDir},
		},
	}

	got := DiscoverWorkspace(ws)
	byID := make(map[string]ProjectScript, len(got))
	alphaOrder := make([]string, 0, 6)
	for _, s := range got {
		if _, dup := byID[s.ID]; dup {
			t.Fatalf("duplicate discovered ID %q", s.ID)
		}
		byID[s.ID] = s
		if strings.HasPrefix(s.ID, "mono:npm:apps/alpha:") {
			alphaOrder = append(alphaOrder, s.Name)
		}
	}

	// Verify deterministic priority + alphabetical order for apps/alpha scripts.
	wantAlpha := []string{
		"apps/alpha:start",
		"apps/alpha:build",
		"apps/alpha:check",
		"apps/alpha:format",
		"apps/alpha:alpha",
		"apps/alpha:zebra",
	}
	if strings.Join(alphaOrder, ",") != strings.Join(wantAlpha, ",") {
		t.Errorf("alpha script order = %v, want %v", alphaOrder, wantAlpha)
	}

	wantCmds := map[string]string{
		"mono:npm:apps/zeta:dev":    "bun run dev",
		"mono:npm:apps/alpha:build": "npm run build",
		"gnu:make:lint":             "make lint",
		"gnu:make:all":              "make all",
		"lowmake:make:verify":       "make verify",
		"lowmake:docker:ps":         "docker compose ps",
		"pyreq:python:pytest":       "uv run pytest",
		"pyreq:python:ruff":         "uv run ruff check .",
		"pyini:python:pytest":       "pytest",
		"pyini:docker:ps":           "docker compose ps",
		"pysetup:python:pytest":     "pytest",
		"pysetup:python:ruff":       "ruff check .",
		"pypoetry:python:pytest":    "poetry run pytest",
	}
	for id, want := range wantCmds {
		sc, ok := byID[id]
		if !ok {
			t.Errorf("missing expected script %q (got %v)", id, keysOf(byID))
			continue
		}
		if sc.Command != want {
			t.Errorf("%q command = %q, want %q", id, sc.Command, want)
		}
	}

	// LayerName falls back to layer ID when omitted.
	if sc := byID["mono:npm:apps/alpha:build"]; sc.LayerName != "mono" {
		t.Errorf("LayerName fallback = %q, want %q", sc.LayerName, "mono")
	}
	// Duplicate GNUmakefile lint keeps clipped first description.
	if desc := byID["gnu:make:lint"].Description; !strings.HasSuffix(desc, "...") || len(desc) > maxDescBytes {
		t.Errorf("expected clipped lint description <= %d bytes ending with ..., got len=%d %q", maxDescBytes, len(desc), desc)
	}
	// Ensure filtered targets/dirs stayed absent.
	for _, forbidden := range []string{
		"mono:npm:apps/.hidden:dev",
		"mono:npm:apps/node_modules:dev",
		"gnu:make:PHONY",
		"gnu:make:.secret",
		"gnu:make:_hidden",
		"gnu:make:FOO",
	} {
		if _, ok := byID[forbidden]; ok {
			t.Errorf("unexpected script ID %q discovered", forbidden)
		}
	}
	// No lockfile fallback returns npm.
	if pm := detectNodePackageManager(emptyPkgDir, emptyPkgDir); pm != "npm" {
		t.Errorf("detectNodePackageManager fallback = %q, want npm", pm)
	}
	// Missing package.json is a no-op.
	called := false
	discoverNPMScripts(layerTarget{layerID: "x"}, filepath.Join(root, "nope"), root, "", func(ProjectScript) {
		called = true
	})
	if called {
		t.Errorf("expected no scripts from missing package.json")
	}
	// Missing Makefile is a no-op.
	discoverMakeTargets(layerTarget{layerID: "x"}, emptyPkgDir, func(ProjectScript) {
		called = true
	})
	if called {
		t.Errorf("expected no targets when no Makefile exists")
	}
	// Unreadable Makefile returns without panicking.
	if runtime.GOOS != "windows" {
		noReadDir := t.TempDir()
		mkPath := filepath.Join(noReadDir, "Makefile")
		mustWriteFile(t, mkPath, "build:\n\t@echo ok\n")
		if err := os.Chmod(mkPath, 0o000); err == nil {
			defer os.Chmod(mkPath, 0o644)
			discoverMakeTargets(layerTarget{layerID: "x"}, noReadDir, func(ProjectScript) {
				called = true
			})
			if called && os.Geteuid() != 0 {
				t.Errorf("expected unreadable Makefile to emit no targets")
			}
		}
	}
}

func TestResolveTargetsAndLayerPath(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}

	// Empty ws.Name with path "." falls back to "Workspace".
	targets := resolveTargets(config.Workspace{Path: "."})
	if len(targets) != 1 || targets[0].layerID != "root" || targets[0].layerName != "Workspace" {
		t.Fatalf("resolveTargets(.) = %+v", targets)
	}

	// Empty ws.Name with concrete path falls back to basename.
	dir := filepath.Join(t.TempDir(), "my-repo")
	targets = resolveTargets(config.Workspace{Path: dir})
	if len(targets) != 1 || targets[0].layerName != "my-repo" {
		t.Fatalf("resolveTargets(%q) = %+v", dir, targets)
	}

	// resolveLayerPath cases.
	if got := resolveLayerPath("/ws", ""); got != "/ws" {
		t.Errorf("empty layerPath = %q, want /ws", got)
	}
	if got := resolveLayerPath("/ws", "~"); got != filepath.Clean(home) {
		t.Errorf("~ layerPath = %q, want %q", got, home)
	}
	if got := resolveLayerPath("/ws", "~/sub/../app"); got != filepath.Join(home, "app") {
		t.Errorf("~/sub/../app = %q, want %q", got, filepath.Join(home, "app"))
	}
	absPath := filepath.Join(t.TempDir(), "svc")
	if got := resolveLayerPath("/ws", absPath); got != filepath.Clean(absPath) {
		t.Errorf("abs layerPath = %q, want %q", got, absPath)
	}
	if got := resolveLayerPath("/ws", "api/../web"); got != filepath.Clean("/ws/web") {
		t.Errorf("rel layerPath = %q, want %q", got, filepath.Clean("/ws/web"))
	}
}

func TestRunByID_NilCtxTimeoutEmptyOutputAndCancel(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX shell cancellation test")
	}

	dir := t.TempDir()
	ws := config.Workspace{
		ID:   "ws-cancel",
		Name: "Cancel",
		Path: dir,
		Layers: []config.LayerConfig{
			{ID: "nilctx", Name: "NilCtx", Path: dir, PostHook: "echo nil-ctx-ok"},
			{ID: "silent-slow", Name: "SilentSlow", Path: dir, PostHook: "sleep 30"},
		},
	}

	// nil context defaults to context.Background().
	var nilCtx context.Context
	res, err := RunByID(nilCtx, ws, "nilctx:hook:post-hook")
	if err != nil {
		t.Fatalf("RunByID(nil ctx) error: %v", err)
	}
	if !res.OK || !strings.Contains(res.Output, "nil-ctx-ok") {
		t.Errorf("RunByID(nil ctx) = %+v, want OK with nil-ctx-ok", res)
	}

	// Timeout with no stdout/stderr uses the standalone timeout message.
	tCtx, tCancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer tCancel()
	tRes, err := RunByID(tCtx, ws, "silent-slow:hook:post-hook")
	if err != nil {
		t.Fatalf("RunByID(timeout) error: %v", err)
	}
	if tRes.OK || tRes.ExitCode != 124 || tRes.Output != "Skript-Zeitlimit überschritten." {
		t.Errorf("RunByID(silent timeout) = %+v, want exitCode=124 standalone timeout message", tRes)
	}

	// Pre-canceled context hits non-ExitError failure branch (exitCode=1, error message populated).
	cCtx, cCancel := context.WithCancel(context.Background())
	cCancel()
	cRes, err := RunByID(cCtx, ws, "nilctx:hook:post-hook")
	if err != nil {
		t.Fatalf("RunByID(canceled) unexpected error: %v", err)
	}
	if cRes.OK || cRes.ExitCode != 1 || cRes.Output == "" {
		t.Errorf("RunByID(canceled) = %+v, want OK=false exitCode=1 with output", cRes)
	}

	// killProcGroup handles nil cmd and cmd with nil Process safely.
	if err := killProcGroup(nil); err != nil {
		t.Errorf("killProcGroup(nil) = %v, want nil", err)
	}
	if err := killProcGroup(&exec.Cmd{}); err != nil {
		t.Errorf("killProcGroup(no process) = %v, want nil", err)
	}
}

func TestRunByID_EmptyScriptIDError(t *testing.T) {
	_, err := RunByID(context.Background(), config.Workspace{Path: t.TempDir()}, "   ")
	if !errors.Is(err, ErrScriptNotFound) {
		t.Fatalf("RunByID(whitespace) err = %v, want ErrScriptNotFound", err)
	}
}

func TestTruncationAndBoundedTailBufferEdgeCases(t *testing.T) {
	// clipDescription with multi-byte UTF-8 rune crossing maxDescBytes-3 boundary.
	utfDesc := strings.Repeat("a", maxDescBytes-4) + "äöüßextra"
	clipped := clipDescription(utfDesc)
	if !utf8.ValidString(clipped) || !strings.HasSuffix(clipped, "...") || len(clipped) > maxDescBytes {
		t.Errorf("clipDescription UTF-8 = len=%d valid=%v %q", len(clipped), utf8.ValidString(clipped), clipped)
	}

	// truncateTailUTF8 branches.
	if got := truncateTailUTF8("hello", 0, true); got != "hello" {
		t.Errorf("maxBytes=0: got %q, want hello", got)
	}
	if got := truncateTailUTF8("hello", 10, false); got != "hello" {
		t.Errorf("short unforced: got %q, want hello", got)
	}
	forced := truncateTailUTF8("short", 100, true)
	if !strings.HasPrefix(forced, "... (Ausgabe gekürzt") || !strings.HasSuffix(forced, "short") {
		t.Errorf("short forced = %q", forced)
	}
	tiny := truncateTailUTF8("abcdef", 4, true)
	if !strings.HasSuffix(tiny, "cdef") {
		t.Errorf("keep<=0 fallback = %q, want suffix cdef", tiny)
	}
	// Multi-byte UTF-8 cut lands inside rune.
	wide := strings.Repeat("ä", 60)
	wideTrunc := truncateTailUTF8(wide, 60, false)
	if !utf8.ValidString(wideTrunc) || !strings.HasPrefix(wideTrunc, "... (Ausgabe gekürzt") {
		t.Errorf("wide UTF-8 truncation invalid: valid=%v %q", utf8.ValidString(wideTrunc), wideTrunc)
	}

	// boundedTailBuffer branches.
	defBuf := newBoundedTailBuffer(0)
	if defBuf.capBytes != maxCaptureBytes {
		t.Errorf("default capBytes = %d, want %d", defBuf.capBytes, maxCaptureBytes)
	}
	b := newBoundedTailBuffer(10)
	if n, err := b.Write(nil); err != nil || n != 0 {
		t.Errorf("empty write = (%d, %v), want (0, nil)", n, err)
	}
	if out, trunc := b.StringAndTruncated(); out != "" || trunc {
		t.Errorf("after empty write = (%q, %v), want (\"\", false)", out, trunc)
	}
	_, _ = b.Write([]byte("123456"))
	_, _ = b.Write([]byte("7890AB")) // exceeds cap by 2 -> shifts existing buffer
	if out, trunc := b.StringAndTruncated(); out != "34567890AB" || !trunc {
		t.Errorf("after shift write = (%q, %v), want (\"34567890AB\", true)", out, trunc)
	}
	_, _ = b.Write([]byte("ABCDEFGHIJKLMN")) // >= capBytes -> replaces entire buffer
	if out, trunc := b.StringAndTruncated(); out != "EFGHIJKLMN" || !trunc {
		t.Errorf("after overwrite write = (%q, %v), want (\"EFGHIJKLMN\", true)", out, trunc)
	}
}

func TestParseScriptDotEnvAndBuildScriptEnvEdgeCases(t *testing.T) {
	dir := t.TempDir()
	envFile := filepath.Join(dir, ".env")
	content := strings.Join([]string{
		"",
		"  # comment line",
		"NO_EQUALS_LINE",
		"1BAD_KEY=skip",
		"BAD-KEY=skip",
		"export EXPORTED=yes",
		"INLINE_COMMENT=val # trailing comment",
		"HASH_NO_SPACE=foo#bar",
		`ESCAPED="line1\nline2\r\t\"\\\x"`,
		`SINGLE='literal\nvalue'`,
		"MULTI_DBL=\"hello\nworld\\n!\"",
		"MULTI_SGL='first\nsecond'",
		"NUL_VAL=bad\x00value",
		`UNTERM_DBL="oops\nEOF`,
	}, "\r\n")
	mustWriteFile(t, envFile, content)

	kvs := parseScriptDotEnv(envFile)
	got := make(map[string]string, len(kvs))
	for _, kv := range kvs {
		got[kv.key] = kv.val
	}

	want := map[string]string{
		"EXPORTED":       "yes",
		"INLINE_COMMENT": "val",
		"HASH_NO_SPACE":  "foo#bar",
		"ESCAPED":        "line1\nline2\r\t\"\\\\x",
		"SINGLE":         `literal\nvalue`,
		"MULTI_DBL":      "hello\nworld\n!",
		"MULTI_SGL":      "first\nsecond",
		"UNTERM_DBL":     "oops\nEOF",
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("env[%q] = %q, want %q", k, got[k], w)
		}
	}
	for _, bad := range []string{"1BAD_KEY", "BAD-KEY", "NUL_VAL"} {
		if _, ok := got[bad]; ok {
			t.Errorf("expected key %q to be rejected", bad)
		}
	}

	// Empty and missing files return nil.
	emptyFile := filepath.Join(dir, ".env.empty")
	mustWriteFile(t, emptyFile, "")
	if parseScriptDotEnv(emptyFile) != nil {
		t.Errorf("expected nil for empty env file")
	}
	if parseScriptDotEnv(filepath.Join(dir, ".env.missing")) != nil {
		t.Errorf("expected nil for missing env file")
	}

	// Unterminated single-quoted value reaches EOF intact.
	untermSgl := filepath.Join(dir, ".env.local")
	mustWriteFile(t, untermSgl, "UNTERM_SGL='lineA\nlineB")
	sglKVs := parseScriptDotEnv(untermSgl)
	if len(sglKVs) != 1 || sglKVs[0].key != "UNTERM_SGL" || sglKVs[0].val != "lineA\nlineB" {
		t.Errorf("unterminated single-quote = %+v", sglKVs)
	}

	// buildScriptEnv deduplicates when repoPath == wsPath and handles empty paths.
	merged := buildScriptEnv(dir, dir)
	countExported := 0
	for _, entry := range merged {
		if entry == "EXPORTED=yes" {
			countExported++
		}
	}
	if countExported != 1 {
		t.Errorf("expected EXPORTED=yes once in merged env, got %d", countExported)
	}
	if len(buildScriptEnv("", "")) == 0 && len(os.Environ()) > 0 {
		t.Errorf("expected buildScriptEnv(\"\", \"\") to preserve os.Environ()")
	}
	// Protected directory does not load .env files.
	_ = buildScriptEnv("/etc", "")
}
