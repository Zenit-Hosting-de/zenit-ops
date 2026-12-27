package selfdev

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
)

func TestPromoteValidationErrors(t *testing.T) {
	validRepo := createFakeZenitRepo(t)
	nonRepo := t.TempDir()
	dataDir := t.TempDir()

	mgr := NewManager(ManagerOptions{
		DataDir:            dataDir,
		Version:            "1.19.0",
		Port:               3333,
		DisableSelfRestart: true,
	})

	// Non-zenit repo rejected in StartPromote, RunPromoteSync, and runPromotePipeline.
	nonWS := config.Workspace{ID: "ws-non", Name: "Other", Path: nonRepo}
	if _, err := mgr.StartPromote(nonWS, PromoteOptions{}); !errors.Is(err, ErrNotZenitOpsRepo) {
		t.Fatalf("StartPromote non-repo err = %v, want ErrNotZenitOpsRepo", err)
	}
	if _, err := mgr.RunPromoteSync(context.Background(), nonWS, PromoteOptions{}); !errors.Is(err, ErrNotZenitOpsRepo) {
		t.Fatalf("RunPromoteSync non-repo err = %v, want ErrNotZenitOpsRepo", err)
	}
	run := &Run{ID: "sd-non", WorkspaceID: "ws-non", Kind: KindPromote}
	if ok, msg := mgr.runPromotePipeline(context.Background(), run, nonRepo, PromoteOptions{}); ok || !strings.Contains(msg, ErrNotZenitOpsRepo.Error()) {
		t.Fatalf("runPromotePipeline non-repo = (%v, %q), want ErrNotZenitOpsRepo", ok, msg)
	}

	// Invalid ports in resolvePort, RunPromoteSync, Rollback, runPromotePipeline, and runRollbackPipeline.
	var nilMgr *Manager
	if got, err := nilMgr.resolvePort(0); err != nil || got != defaultProdPort {
		t.Fatalf("nilMgr.resolvePort(0) = (%d, %v), want (%d, nil)", got, err, defaultProdPort)
	}
	if got, err := mgr.resolvePort(-5); err != nil || got != 3333 {
		t.Fatalf("mgr.resolvePort(-5) = (%d, %v), want (3333, nil)", got, err)
	}
	if got, err := mgr.resolvePort(4444); err != nil || got != 4444 {
		t.Fatalf("mgr.resolvePort(4444) = (%d, %v), want (4444, nil)", got, err)
	}
	if _, err := mgr.resolvePort(70000); err == nil {
		t.Fatal("expected error for port > 65535")
	}

	binDir := t.TempDir()
	targetBin := filepath.Join(binDir, binaryName())
	mustWriteFile(t, targetBin, "old-v1")
	mustWriteFile(t, targetBin+".prev", "prev-v0")
	ws := config.Workspace{ID: "ws-val", Name: "Zenit Ops", Path: validRepo}

	if _, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{TargetBinary: targetBin, Port: 70000}); err == nil {
		t.Fatal("expected RunPromoteSync to reject invalid port 70000")
	}
	if _, err := mgr.Rollback(context.Background(), ws, RollbackOptions{TargetBinary: targetBin, Port: 70000}); err == nil {
		t.Fatal("expected Rollback to reject invalid port 70000")
	}
	if ok, msg := mgr.runPromotePipeline(context.Background(), run, validRepo, PromoteOptions{TargetBinary: targetBin, Port: 70000}); ok || !strings.Contains(msg, "invalid port") {
		t.Fatalf("runPromotePipeline invalid port = (%v, %q)", ok, msg)
	}
	if ok, msg := mgr.runRollbackPipeline(context.Background(), run, RollbackOptions{TargetBinary: targetBin, Port: 70000}); ok || !strings.Contains(msg, "invalid port") {
		t.Fatalf("runRollbackPipeline invalid port = (%v, %q)", ok, msg)
	}

	// Directory path as target binary rejected everywhere.
	if _, _, err := mgr.resolvePromoteTarget(binDir); err == nil {
		t.Fatal("expected resolvePromoteTarget to reject directory path")
	}
	if _, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{TargetBinary: binDir}); err == nil {
		t.Fatal("expected RunPromoteSync to reject directory target")
	}
	if _, err := mgr.Rollback(context.Background(), ws, RollbackOptions{TargetBinary: binDir}); err == nil {
		t.Fatal("expected Rollback to reject directory target")
	}
	if ok, msg := mgr.runPromotePipeline(context.Background(), run, validRepo, PromoteOptions{TargetBinary: binDir}); ok || msg == "" {
		t.Fatalf("runPromotePipeline dir target = (%v, %q)", ok, msg)
	}
	if ok, msg := mgr.runRollbackPipeline(context.Background(), run, RollbackOptions{TargetBinary: binDir}); ok || msg == "" {
		t.Fatalf("runRollbackPipeline dir target = (%v, %q)", ok, msg)
	}

	// Empty explicit target resolves to fallback/detected target binary path.
	resolvedTarget, resolvedBackup, err := mgr.resolvePromoteTarget("")
	if err != nil || resolvedTarget == "" || resolvedBackup != resolvedTarget+".prev" {
		t.Fatalf("resolvePromoteTarget(\"\") = (%q, %q, %v)", resolvedTarget, resolvedBackup, err)
	}

	// Protected target rejected in Rollback.
	protectedTarget := filepath.Join(t.TempDir(), ".zenit-ops", "config.json")
	if _, err := mgr.Rollback(context.Background(), ws, RollbackOptions{TargetBinary: protectedTarget}); !errors.Is(err, config.ErrProtectedPath) {
		t.Fatalf("Rollback protected target err = %v, want ErrProtectedPath", err)
	}

	// Missing backup rejected in Rollback and runRollbackPipeline.
	noBackupTarget := filepath.Join(t.TempDir(), binaryName())
	if _, err := mgr.Rollback(context.Background(), ws, RollbackOptions{TargetBinary: noBackupTarget}); !errors.Is(err, ErrBackupNotFound) {
		t.Fatalf("Rollback missing backup err = %v, want ErrBackupNotFound", err)
	}
	if ok, msg := mgr.runRollbackPipeline(context.Background(), run, RollbackOptions{TargetBinary: noBackupTarget}); ok || !strings.Contains(msg, ErrBackupNotFound.Error()) {
		t.Fatalf("runRollbackPipeline missing backup = (%v, %q)", ok, msg)
	}

	// Unwritable target directory (parent is a regular file — fails deterministically even as root).
	blockerFile := filepath.Join(t.TempDir(), "not-a-dir")
	mustWriteFile(t, blockerFile, "blocker")
	unwritableTarget := filepath.Join(blockerFile, binaryName())
	unwritableRun, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{
		TargetBinary: unwritableTarget,
		Port:         3333,
		SkipVerify:   true,
	})
	if err != nil {
		t.Fatalf("RunPromoteSync unwritable dir returned unexpected error: %v", err)
	}
	if unwritableRun.Status != StatusFailed || !strings.Contains(unwritableRun.Error, "nicht beschreibbar") {
		t.Fatalf("expected FAILED unwritable directory diagnostic, got status=%s err=%q", unwritableRun.Status, unwritableRun.Error)
	}
}

func TestPromoteBuildAndSmokeFailurePaths(t *testing.T) {
	repo := createFakeZenitRepo(t)
	dataDir := t.TempDir()
	ws := config.Workspace{ID: "ws-build-fail", Name: "Zenit Ops", Path: repo}

	newMgr := func() (*Manager, string) {
		binDir := t.TempDir()
		targetBin := filepath.Join(binDir, binaryName())
		mustWriteFile(t, targetBin, "stable-v1")
		mgr := NewManager(ManagerOptions{
			DataDir:            dataDir,
			Version:            "1.19.0",
			Port:               3333,
			DisableSelfRestart: true,
		})
		mgr.daemonCtrl = &fakeDaemonCtrl{running: true, bgRunning: true, mode: daemon.ModeBackground, pid: 100}
		mgr.healthTimeout = 100 * time.Millisecond
		mgr.healthPollInterval = 15 * time.Millisecond
		mgr.healthProber = func(ctx context.Context, rawURL string) bool { return true }
		mgr.ephemeralVerifier = func(ctx context.Context, binPath string) error { return nil }
		return mgr, targetBin
	}

	t.Run("verify_gate_fails_before_promote", func(t *testing.T) {
		mgr, targetBin := newMgr()
		mgr.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
			if spec.Name == "go" && len(spec.Args) > 0 && spec.Args[0] == "vet" {
				return cmdResult{ExitCode: 2, Output: "vet failed"}, errors.New("exit status 2")
			}
			return makePassingMockRunner(repo, nil)(ctx, spec)
		}
		run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{
			TargetBinary: targetBin,
			Port:         3333,
			SkipVerify:   false,
		})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if run.Status != StatusFailed || !strings.Contains(run.Error, "Verifikation vor Promote fehlgeschlagen") {
			t.Fatalf("expected pre-promote verify failure, got status=%s err=%q", run.Status, run.Error)
		}
		if raw, _ := os.ReadFile(targetBin); string(raw) != "stable-v1" {
			t.Fatalf("expected target binary untouched, got %q", string(raw))
		}
	})

	t.Run("build_command_fails", func(t *testing.T) {
		mgr, targetBin := newMgr()
		mgr.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
			if spec.Name == "go" && len(spec.Args) > 0 && spec.Args[0] == "build" {
				return cmdResult{ExitCode: 1, Output: "compile error"}, errors.New("exit status 1")
			}
			return makePassingMockRunner(repo, nil)(ctx, spec)
		}
		run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{TargetBinary: targetBin, SkipVerify: true})
		if err != nil || run.Status != StatusFailed || !strings.Contains(run.Error, "compile error") {
			t.Fatalf("expected build failure, err=%v status=%s msg=%q", err, run.Status, run.Error)
		}
	})

	t.Run("build_succeeds_without_producing_binary", func(t *testing.T) {
		mgr, targetBin := newMgr()
		mgr.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
			if spec.Name == "go" && len(spec.Args) > 0 && spec.Args[0] == "build" {
				return cmdResult{ExitCode: 0, Output: "silent build"}, nil
			}
			return makePassingMockRunner(repo, nil)(ctx, spec)
		}
		run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{TargetBinary: targetBin, SkipVerify: true})
		if err != nil || run.Status != StatusFailed || !strings.Contains(run.Error, "wurde nicht erzeugt") {
			t.Fatalf("expected missing output binary failure, err=%v status=%s msg=%q", err, run.Status, run.Error)
		}
	})

	t.Run("smoke_version_command_fails", func(t *testing.T) {
		mgr, targetBin := newMgr()
		mgr.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
			if len(spec.Args) > 0 && spec.Args[0] == "version" {
				return cmdResult{ExitCode: 2, Output: "segfault"}, errors.New("exit status 2")
			}
			return makePassingMockRunner(repo, nil)(ctx, spec)
		}
		run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{TargetBinary: targetBin, SkipVerify: true})
		if err != nil || run.Status != StatusFailed || !strings.Contains(run.Error, "version check failed") {
			t.Fatalf("expected smoke version failure, err=%v status=%s msg=%q", err, run.Status, run.Error)
		}
		if fileExists(targetBin + ".new") {
			t.Fatal("expected temporary .new binary cleaned up")
		}
	})

	t.Run("smoke_version_empty_output", func(t *testing.T) {
		mgr, targetBin := newMgr()
		mgr.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
			if len(spec.Args) > 0 && spec.Args[0] == "version" {
				return cmdResult{ExitCode: 0, Output: "   \n"}, nil
			}
			return makePassingMockRunner(repo, nil)(ctx, spec)
		}
		run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{TargetBinary: targetBin, SkipVerify: true})
		if err != nil || run.Status != StatusFailed || !strings.Contains(run.Error, "leere Versionsausgabe") {
			t.Fatalf("expected empty version failure, err=%v status=%s msg=%q", err, run.Status, run.Error)
		}
	})

	t.Run("smoke_ephemeral_healthcheck_fails", func(t *testing.T) {
		mgr, targetBin := newMgr()
		mgr.cmdRunner = makePassingMockRunner(repo, nil)
		mgr.ephemeralVerifier = func(ctx context.Context, binPath string) error {
			return errors.New("health endpoint returned 503")
		}
		run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{TargetBinary: targetBin, SkipVerify: true})
		if err != nil || run.Status != StatusFailed || !strings.Contains(run.Error, "Ephemeral-Healthcheck fehlgeschlagen") {
			t.Fatalf("expected ephemeral healthcheck failure, err=%v status=%s msg=%q", err, run.Status, run.Error)
		}
		if raw, _ := os.ReadFile(targetBin); string(raw) != "stable-v1" {
			t.Fatalf("expected target binary untouched, got %q", string(raw))
		}
	})

	t.Run("healthcheck_failure_without_backup", func(t *testing.T) {
		mgr, _ := newMgr()
		freshTarget := filepath.Join(t.TempDir(), binaryName())
		mgr.cmdRunner = makePassingMockRunner(repo, nil)
		mgr.healthProber = func(ctx context.Context, rawURL string) bool { return false }

		run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{TargetBinary: freshTarget, SkipVerify: true})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if run.Status != StatusFailed || run.RolledBack || !strings.Contains(run.Error, "Kein Backup (.prev)") {
			t.Fatalf("expected failed promote without rollback, status=%s rolledBack=%v err=%q", run.Status, run.RolledBack, run.Error)
		}
	})
}

func TestPromoteRestartModesAndRollbackFailures(t *testing.T) {
	repo := createFakeZenitRepo(t)
	dataDir := t.TempDir()
	ws := config.Workspace{ID: "ws-modes", Name: "Zenit Ops", Path: repo}

	setup := func() (*Manager, *fakeDaemonCtrl, string) {
		targetBin := filepath.Join(t.TempDir(), binaryName())
		mustWriteFile(t, targetBin, "old-good-v1")
		fakeDaemon := &fakeDaemonCtrl{running: false, bgRunning: false, mode: ""}
		mgr := NewManager(ManagerOptions{
			DataDir:            dataDir,
			Version:            "1.19.0",
			Port:               3333,
			DisableSelfRestart: true,
		})
		mgr.cmdRunner = makePassingMockRunner(repo, nil)
		mgr.daemonCtrl = fakeDaemon
		mgr.healthTimeout = 80 * time.Millisecond
		mgr.healthPollInterval = 15 * time.Millisecond
		mgr.healthProber = func(ctx context.Context, rawURL string) bool { return true }
		mgr.ephemeralVerifier = func(ctx context.Context, binPath string) error { return nil }
		return mgr, fakeDaemon, targetBin
	}

	t.Run("no_restart_promote_and_rollback", func(t *testing.T) {
		mgr, fakeDaemon, targetBin := setup()
		run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{
			TargetBinary: targetBin,
			SkipVerify:   true,
			NoRestart:    true,
		})
		if err != nil || run.Status != StatusPassed || !run.HealthOK || !strings.Contains(run.Summary, "--no-restart") {
			t.Fatalf("expected passed no-restart promote, err=%v run=%+v", err, run)
		}
		if fakeDaemon.startCalls != 0 || fakeDaemon.stopCalls != 0 {
			t.Fatalf("expected no daemon calls on --no-restart, got start=%d stop=%d", fakeDaemon.startCalls, fakeDaemon.stopCalls)
		}

		rb, err := mgr.Rollback(context.Background(), ws, RollbackOptions{
			TargetBinary: targetBin,
			NoRestart:    true,
		})
		if err != nil || rb.Status != StatusPassed || !rb.RolledBack || !rb.HealthOK {
			t.Fatalf("expected passed no-restart rollback, err=%v run=%+v", err, rb)
		}
		if raw, _ := os.ReadFile(targetBin); string(raw) != "old-good-v1" {
			t.Fatalf("expected old-good-v1 restored, got %q", string(raw))
		}
	})

	t.Run("in_process_restarter_error", func(t *testing.T) {
		mgr, _, targetBin := setup()
		mgr.inProcessRestarter = func(ctx context.Context, target string, port int) error {
			return errors.New("restart hook boom")
		}
		run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{
			TargetBinary:         targetBin,
			SkipVerify:           true,
			InProcessSelfRestart: true,
		})
		if err != nil || run.Status != StatusFailed || !strings.Contains(run.Error, "restart hook boom") {
			t.Fatalf("expected in-process restart error, err=%v run=%+v", err, run)
		}
	})

	t.Run("in_process_manual_restart_fallback", func(t *testing.T) {
		mgr, _, targetBin := setup()
		run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{
			TargetBinary:         targetBin,
			SkipVerify:           true,
			InProcessSelfRestart: true,
		})
		if err != nil || run.Status != StatusPassed || !run.HealthOK || run.RestartScheduled {
			t.Fatalf("expected manual restart fallback, err=%v run=%+v", err, run)
		}
		if !strings.Contains(run.Summary, "manueller Neustart erforderlich") {
			t.Fatalf("unexpected summary: %q", run.Summary)
		}
	})

	t.Run("start_error_triggers_auto_rollback", func(t *testing.T) {
		mgr, fakeDaemon, targetBin := setup()
		fakeDaemon.failStartErr = errors.New("bind failed")
		run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{
			TargetBinary: targetBin,
			SkipVerify:   true,
		})
		if err != nil || run.Status != StatusFailed || !run.RolledBack || run.HealthOK {
			t.Fatalf("expected rollback after start error, err=%v run=%+v", err, run)
		}
		if !strings.Contains(run.Error, "Start des neuen Daemons fehlgeschlagen") ||
			!strings.Contains(run.Error, "Neustart fehlgeschlagen") {
			t.Fatalf("unexpected rollback error output: %q", run.Error)
		}
		if raw, _ := os.ReadFile(targetBin); string(raw) != "old-good-v1" {
			t.Fatalf("expected old-good-v1 restored after rollback, got %q", string(raw))
		}
	})

	t.Run("auto_rollback_healthcheck_also_fails", func(t *testing.T) {
		mgr, _, targetBin := setup()
		mgr.healthProber = func(ctx context.Context, rawURL string) bool { return false }
		run, err := mgr.RunPromoteSync(context.Background(), ws, PromoteOptions{
			TargetBinary: targetBin,
			SkipVerify:   true,
		})
		if err != nil || run.Status != StatusFailed || !run.RolledBack || run.HealthOK {
			t.Fatalf("expected failed rollback healthcheck, err=%v run=%+v", err, run)
		}
		if !strings.Contains(run.Error, "antwortet noch nicht gesund") {
			t.Fatalf("unexpected error output: %q", run.Error)
		}
	})

	t.Run("explicit_rollback_start_and_healthcheck_failures", func(t *testing.T) {
		mgr, fakeDaemon, targetBin := setup()
		mustWriteFile(t, targetBin+".prev", "backup-v0")
		fakeDaemon.failStartErr = errors.New("port busy")
		rb1, err := mgr.Rollback(context.Background(), ws, RollbackOptions{TargetBinary: targetBin})
		if err != nil || rb1.Status != StatusFailed || rb1.HealthOK || !strings.Contains(rb1.Error, "port busy") {
			t.Fatalf("expected rollback start failure, err=%v run=%+v", err, rb1)
		}

		mustWriteFile(t, targetBin+".prev", "backup-v0")
		fakeDaemon.failStartErr = nil
		mgr.healthProber = func(ctx context.Context, rawURL string) bool { return false }
		rb2, err := mgr.Rollback(context.Background(), ws, RollbackOptions{TargetBinary: targetBin})
		if err != nil || rb2.Status != StatusFailed || rb2.HealthOK || !strings.Contains(rb2.Error, "nach Rollback fehlgeschlagen") {
			t.Fatalf("expected rollback healthcheck failure, err=%v run=%+v", err, rb2)
		}
	})
}

func TestPromoteAsyncAndFileHelpers(t *testing.T) {
	repo := createFakeZenitRepo(t)
	dataDir := t.TempDir()
	ws := config.Workspace{ID: "ws-async-promote", Name: "Zenit Ops", Path: repo}
	targetBin := filepath.Join(t.TempDir(), binaryName())
	mustWriteFile(t, targetBin, "v1")

	mgr := NewManager(ManagerOptions{
		DataDir:            dataDir,
		Version:            "1.19.0",
		Port:               3333,
		DisableSelfRestart: true,
	})
	mgr.cmdRunner = makePassingMockRunner(repo, nil)
	mgr.daemonCtrl = &fakeDaemonCtrl{running: true, bgRunning: true, mode: daemon.ModeBackground}
	mgr.ephemeralVerifier = func(ctx context.Context, binPath string) error { return nil }
	mgr.healthProber = func(ctx context.Context, rawURL string) bool { return true }

	snap, err := mgr.StartPromote(ws, PromoteOptions{
		TargetBinary: targetBin,
		SkipVerify:   true,
		NoRestart:    true,
	})
	if err != nil {
		t.Fatalf("StartPromote failed: %v", err)
	}
	mgr.Wait()

	finalRun, ok := mgr.GetRun(ws.ID, snap.ID)
	if !ok || finalRun.Status != StatusPassed || !finalRun.HealthOK {
		t.Fatalf("expected async StartPromote PASSED, ok=%v run=%+v", ok, finalRun)
	}

	// CancelWorkspace on idle workspace is a safe no-op; verify DetectPath attaches history.
	mgr.CancelWorkspace(ws.ID)
	status := mgr.DetectPath(context.Background(), repo)
	if !status.IsZenitOpsRepo {
		t.Fatal("expected DetectPath to recognize fake zenit-ops repo")
	}

	// StartPromote rejects concurrent active run.
	started := make(chan struct{})
	var release atomic.Bool
	mgr.cmdRunner = func(ctx context.Context, spec cmdSpec) (cmdResult, error) {
		if spec.Name == "go" && len(spec.Args) > 0 && spec.Args[0] == "build" {
			if !release.Load() {
				close(started)
				<-ctx.Done()
				return cmdResult{ExitCode: -1, Output: "canceled"}, ctx.Err()
			}
		}
		return makePassingMockRunner(repo, nil)(ctx, spec)
	}
	activeSnap, err := mgr.StartPromote(ws, PromoteOptions{TargetBinary: targetBin, SkipVerify: true})
	if err != nil {
		t.Fatalf("StartPromote active failed: %v", err)
	}
	<-started
	if _, err := mgr.StartPromote(ws, PromoteOptions{TargetBinary: targetBin, SkipVerify: true}); !errors.Is(err, ErrRunAlreadyActive) {
		t.Fatalf("expected ErrRunAlreadyActive, got %v", err)
	}
	mgr.CancelWorkspace(ws.ID)
	mgr.Wait()
	canceled, ok := mgr.GetRun(ws.ID, activeSnap.ID)
	if !ok || canceled.Status != StatusCanceled {
		t.Fatalf("expected CANCELED after CancelWorkspace, ok=%v status=%s", ok, canceled.Status)
	}

	// File and small helper edge cases.
	if _, err := atomicBackupAndSwap(filepath.Join(t.TempDir(), "missing"), targetBin, targetBin+".prev"); err == nil {
		t.Fatal("expected atomicBackupAndSwap error for missing candidate binary")
	}
	if err := restoreBackupBinary(targetBin, filepath.Join(t.TempDir(), "missing.prev")); !errors.Is(err, ErrBackupNotFound) {
		t.Fatalf("expected ErrBackupNotFound, got %v", err)
	}
	if err := copyFileAtomic(filepath.Join(t.TempDir(), "missing-src"), filepath.Join(t.TempDir(), "dst"), 0o755); err == nil {
		t.Fatal("expected copyFileAtomic error for missing source")
	}

	srcFile := filepath.Join(t.TempDir(), "src.bin")
	dstDir := t.TempDir()
	dstFile := filepath.Join(dstDir, "dst.bin")
	mustWriteFile(t, srcFile, "binary-payload")
	if err := copyFileAtomic(srcFile, dstFile, 0o755); err != nil {
		t.Fatalf("copyFileAtomic valid failed: %v", err)
	}
	if raw, err := os.ReadFile(dstFile); err != nil || string(raw) != "binary-payload" {
		t.Fatalf("copyFileAtomic content = (%q, %v), want binary-payload", string(raw), err)
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(dstFile)
		if err != nil || info.Mode().Perm() != 0o755 {
			t.Fatalf("copyFileAtomic mode = %v (err=%v), want 0755", info.Mode().Perm(), err)
		}
	}

	blocker := filepath.Join(t.TempDir(), "blocker-file")
	mustWriteFile(t, blocker, "x")
	if err := copyFileAtomic(srcFile, filepath.Join(blocker, "dst.bin"), 0o755); err == nil {
		t.Fatal("expected copyFileAtomic error when destination parent is a file")
	}
	if err := ensureWritableDir(filepath.Join(blocker, "sub")); err == nil {
		t.Fatal("expected ensureWritableDir error when parent is a file")
	}

	// deriveBuildVersion falls back to "dev" outside a git repository.
	if got := deriveBuildVersion(context.Background(), t.TempDir()); got != "dev" {
		t.Fatalf("deriveBuildVersion(non-git) = %q, want %q", got, "dev")
	}

	var nilMgr *Manager
	if _, ok := nilMgr.getDaemonCtrl().(realDaemonController); !ok {
		t.Fatal("expected nil manager getDaemonCtrl() to return realDaemonController")
	}
	if got := nonEmpty("  ", "foreground"); got != "foreground" {
		t.Fatalf("nonEmpty blank = %q, want foreground", got)
	}
	if got := nonEmpty(" background ", "foreground"); got != "background" {
		t.Fatalf("nonEmpty populated = %q, want background", got)
	}
}
