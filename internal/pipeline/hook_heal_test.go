package pipeline

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
)

func TestResolveAutoHealedHook_NPMFallbackAndSkip(t *testing.T) {
	// 1. Go repo accidentally configured with "npm test" -> auto-heals to "go test ./..."
	goRepo := t.TempDir()
	_ = os.WriteFile(filepath.Join(goRepo, "go.mod"), []byte("module example.com/app\n"), 0o644)
	res := resolveAutoHealedHook(goRepo, "npm test")
	if !res.Healed || res.Skip || res.Command != "go test ./..." {
		t.Fatalf("expected auto-heal to 'go test ./...', got %+v", res)
	}

	// 2. Empty/docs repo with "npm test" -> skips gracefully instead of exit status 254
	emptyRepo := t.TempDir()
	res = resolveAutoHealedHook(emptyRepo, "npm test")
	if !res.Healed || !res.Skip {
		t.Fatalf("expected graceful Skip on missing package.json, got %+v", res)
	}

	// 3. package.json with stub test script + build script -> auto-heals to "npm run build"
	stubRepo := t.TempDir()
	_ = os.WriteFile(filepath.Join(stubRepo, "package.json"), []byte(`{"scripts":{"test":"echo \"Error: no test specified\" && exit 1","build":"ng build"}}`), 0o644)
	res = resolveAutoHealedHook(stubRepo, "npm test")
	if !res.Healed || res.Skip || res.Command != "npm run build" {
		t.Fatalf("expected auto-heal to 'npm run build', got %+v", res)
	}

	// 4. package.json with missing build:lib -> falls back to npm run build
	res = resolveAutoHealedHook(stubRepo, "npm run build:lib")
	if !res.Healed || res.Skip || res.Command != "npm run build" {
		t.Fatalf("expected build:lib fallback to 'npm run build', got %+v", res)
	}

	// 5. Monorepo with frontend/package.json -> resolves subdir
	monoRepo := t.TempDir()
	feDir := filepath.Join(monoRepo, "frontend")
	_ = os.MkdirAll(feDir, 0o755)
	_ = os.WriteFile(filepath.Join(feDir, "package.json"), []byte(`{"scripts":{"test":"vitest run"}}`), 0o644)
	res = resolveAutoHealedHook(monoRepo, "npm test")
	if !res.Healed || res.Skip || res.Dir != feDir || res.Command != "npm test" {
		t.Fatalf("expected subdir frontend/ resolution, got %+v", res)
	}
}

func TestIsTransientProviderError(t *testing.T) {
	if !isTransientProviderError(errors.New("HTTP 429 Too Many Requests"), "") {
		t.Fatalf("expected 429 to be detected as transient")
	}
	if !isTransientProviderError(errors.New("exit status 1"), "API overloaded, please try again later") {
		t.Fatalf("expected overloaded output to be detected as transient")
	}
	if isTransientProviderError(errors.New("syntax error in main.go"), "cannot compile") {
		t.Fatalf("compile error must not be marked transient")
	}
}

func TestSkipFailedHook_AdvancesRunWithoutRerunningAgent(t *testing.T) {
	calls := 0
	prov := &scriptedProvider{
		handler: func(layerID string, callNum int, req providers.RunRequest) (string, error) {
			calls++
			return "STATUS: DONE\nSUMMARY: Backend fertig", nil
		},
	}

	eng, ws := newTestEngine(t, []config.LayerConfig{
		{ID: "backend", Name: "Backend", Role: "backend", Path: ".", Provider: "scripted", PostHook: "npm test"},
	}, prov)

	eng.SetHookRunner(func(ctx context.Context, layerDir, command string) (string, error) {
		return "npm error code ENOENT", errors.New("exit status 254")
	})

	run, err := eng.StartRun(ws, StartRequest{
		StartLayer: "backend",
		Ticket:     "Test skip failed hook",
	})
	if err != nil {
		t.Fatalf("StartRun: %v", err)
	}
	failed := waitForStatus(t, eng, run.ID, RunFailed)
	if failed.Layers["backend"].Status != StateFailedHook {
		t.Fatalf("expected FAILED_HOOK, got %s", failed.Layers["backend"].Status)
	}

	// Skip the broken postHook -> must finish as DONE without calling the LLM a second time!
	if _, err := eng.SkipFailedHook(ws.ID, run.ID, "backend"); err != nil {
		t.Fatalf("SkipFailedHook: %v", err)
	}
	done := waitForStatus(t, eng, run.ID, RunDone)
	if done.Layers["backend"].Status != StateDone || done.Layers["backend"].HookStatus != "SKIPPED" {
		t.Fatalf("expected DONE + HookStatus=SKIPPED, got status=%s hook=%s", done.Layers["backend"].Status, done.Layers["backend"].HookStatus)
	}
	if calls != 1 {
		t.Fatalf("expected LLM called exactly once (no re-run on skip-hook), got %d", calls)
	}
}

