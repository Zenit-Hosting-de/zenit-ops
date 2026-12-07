package selfdev

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
)

type daemonController interface {
	GetStatus(dataDir string, port int) daemon.Status
	Stop(dataDir string) (int, error)
	Start(dataDir, exePath, host string, port int) (int, string, error)
}

type realDaemonController struct{}

func (realDaemonController) GetStatus(dataDir string, port int) daemon.Status {
	return daemon.GetStatus(dataDir, port)
}

func (realDaemonController) Stop(dataDir string) (int, error) {
	return daemon.StopBackground(dataDir)
}

func (realDaemonController) Start(dataDir, exePath, host string, port int) (int, string, error) {
	return daemon.StartBackground(dataDir, exePath, host, port)
}

func (m *Manager) getDaemonCtrl() daemonController {
	if m != nil && m.daemonCtrl != nil {
		return m.daemonCtrl
	}
	return realDaemonController{}
}

func (m *Manager) resolvePromoteTarget(explicit string) (target, backup string, err error) {
	if strings.TrimSpace(explicit) != "" {
		resolved, valErr := validateExplicitTarget(explicit)
		if valErr != nil {
			return "", "", valErr
		}
		return resolved, resolved + ".prev", nil
	}
	target, backup, _ = ResolveTargetBinary("")
	if target == "" {
		return "", "", errors.New("unable to resolve target binary path")
	}
	return target, backup, nil
}

func (m *Manager) resolvePort(requested int) (int, error) {
	port := requested
	if port <= 0 && m != nil && m.port > 0 {
		port = m.port
	}
	if port <= 0 {
		port = defaultProdPort
	}
	if port < 1 || port > 65535 {
		return 0, fmt.Errorf("invalid port %d (expected 1-65535)", port)
	}
	return port, nil
}

func (m *Manager) runPromotePipeline(
	ctx context.Context,
	run *Run,
	repoPath string,
	opts PromoteOptions,
) (bool, string) {
	if !IsZenitOpsRepo(repoPath) {
		return false, ErrNotZenitOpsRepo.Error()
	}

	target, backup, err := m.resolvePromoteTarget(opts.TargetBinary)
	if err != nil {
		return false, err.Error()
	}
	port, err := m.resolvePort(opts.Port)
	if err != nil {
		return false, err.Error()
	}

	if err := ensureWritableDir(filepath.Dir(target)); err != nil {
		return false, fmt.Sprintf("Zielverzeichnis %q ist nicht beschreibbar: %v", filepath.Dir(target), err)
	}

	// Step 1: Full verification gate unless explicitly skipped (e.g. after AutoLoop just verified).
	if !opts.SkipVerify {
		ok, diag := m.runVerifyPipeline(ctx, run, repoPath, VerifyOptions{
			Fast:        opts.Fast,
			SkipTests:   opts.SkipTests,
			WithBrowser: opts.WithBrowser,
		}, 0)
		if !ok {
			return false, "Verifikation vor Promote fehlgeschlagen (aktive Binary blieb unberührt):\n" + diag
		}
	}

	// Step 2: Build candidate production binary to <target>.new
	newBin := target + ".new"
	defer func() {
		_ = os.Remove(newBin)
	}()

	buildVersion := deriveBuildVersion(ctx, repoPath)
	ldflags := fmt.Sprintf("-s -w -X main.version=%s", buildVersion)
	buildCmdStr := fmt.Sprintf("go build -trimpath -ldflags %q -o %s ./cmd/zenit-ops", ldflags, newBin)

	st, ok := m.executeStep(ctx, run, "promote-build", "Produktions-Binary bauen", "promote", 0, buildCmdStr, func() (int, string, bool, error) {
		res, buildErr := m.runCmd(ctx, cmdSpec{
			Dir:  repoPath,
			Name: "go",
			Args: []string{"build", "-trimpath", "-ldflags", ldflags, "-o", newBin, "./cmd/zenit-ops"},
		})
		if buildErr != nil || res.ExitCode != 0 {
			return res.ExitCode, res.Output, false, buildErr
		}
		if !fileExists(newBin) {
			msg := fmt.Sprintf("gebaute Binary %s wurde nicht erzeugt", newBin)
			return 1, msg, false, errors.New(msg)
		}
		if runtime.GOOS != "windows" {
			_ = os.Chmod(newBin, 0o755)
		}
		out := fmt.Sprintf("Gebaut: %s (Version %s)", newBin, buildVersion)
		if res.Output != "" {
			out = res.Output + "\n" + out
		}
		return 0, out, false, nil
	})
	if !ok {
		return false, formatStepFailure(st)
	}

	// Step 3: Smoke-test & ephemeral /api/health probe BEFORE touching active binary!
	smokeCmdStr := fmt.Sprintf("%s version && ephemeral --headless /api/health", newBin)
	st, ok = m.executeStep(ctx, run, "promote-smoke", "Pre-Swap Smoke- & Ephemeral-Healthcheck", "promote", 0, smokeCmdStr, func() (int, string, bool, error) {
		verRes, verErr := m.runCmd(ctx, cmdSpec{
			Dir:  repoPath,
			Name: newBin,
			Args: []string{"version"},
		})
		if verErr != nil || verRes.ExitCode != 0 {
			return maxExit(verRes.ExitCode), "version check failed: " + verRes.Output, false, verErr
		}
		if strings.TrimSpace(verRes.Output) == "" {
			msg := "neue Binary lieferte leere Versionsausgabe"
			return 1, msg, false, errors.New(msg)
		}

		if m.ephemeralVerifier != nil {
			if err := m.ephemeralVerifier(ctx, newBin); err != nil {
				return 1, fmt.Sprintf("Ephemeral-Healthcheck fehlgeschlagen: %v", err), false, err
			}
			return 0, fmt.Sprintf("Version: %s\nEphemeral /api/health: OK (HTTP 200)", firstLine(verRes.Output)), false, nil
		}

		baseURL, cleanup, err := m.startEphemeralServer(ctx, newBin)
		if err != nil {
			return 1, fmt.Sprintf("Ephemeral-Healthcheck fehlgeschlagen: %v", err), false, err
		}
		cleanup()
		return 0, fmt.Sprintf("Version: %s\nEphemeral %s/api/health: OK (HTTP 200)", firstLine(verRes.Output), baseURL), false, nil
	})
	if !ok {
		return false, formatStepFailure(st)
	}

	// Step 4: Atomic backup (<target>.prev) & swap (<target>.new -> <target>)
	var hadBackup bool
	swapCmdStr := fmt.Sprintf("backup %s -> %s && rename %s -> %s", target, backup, newBin, target)
	st, ok = m.executeStep(ctx, run, "promote-swap", "Atomarer Backup & Binary-Tausch", "promote", 0, swapCmdStr, func() (int, string, bool, error) {
		hb, swapErr := atomicBackupAndSwap(newBin, target, backup)
		if swapErr != nil {
			return 1, fmt.Sprintf("Atomarer Binary-Tausch fehlgeschlagen: %v", swapErr), false, swapErr
		}
		hadBackup = hb
		msg := fmt.Sprintf("Installiert: %s", target)
		if hadBackup {
			msg += fmt.Sprintf("\nBackup gesichert: %s", backup)
		}
		return 0, msg, false, nil
	})
	if !ok {
		return false, formatStepFailure(st)
	}

	m.updateRun(run, func(r *Run) {
		r.PromotedBinary = target
		if hadBackup || fileExists(backup) {
			r.BackupBinary = backup
		}
	}, "promote_swapped", fmt.Sprintf("Binary atomar installiert: %s", target))

	// Step 5: Restart & live health check (with automatic rollback on failure)
	if opts.NoRestart {
		m.executeStep(ctx, run, "promote-restart", "Daemon-Neustart", "promote", 0, "skipped (--no-restart)", func() (int, string, bool, error) {
			return 0, "Daemon-Neustart übersprungen (--no-restart). Ephemeral-Healthcheck bestanden.", true, nil
		})
		m.updateRun(run, func(r *Run) {
			r.HealthOK = true
		}, "promote_complete", fmt.Sprintf("Self-Promote abgeschlossen (ohne Neustart): %s", target))
		return true, fmt.Sprintf("Binary erfolgreich installiert (%s) — Neustart übersprungen (--no-restart).", target)
	}

	if opts.InProcessSelfRestart {
		var scheduled bool
		st, ok = m.executeStep(ctx, run, "promote-restart", "Geplanter In-Process Self-Restart", "promote", 0, fmt.Sprintf("%s daemon restart --port %d", target, port), func() (int, string, bool, error) {
			if m.inProcessRestarter != nil {
				if err := m.inProcessRestarter(ctx, target, port); err != nil {
					return 1, err.Error(), false, err
				}
				scheduled = true
				return 0, fmt.Sprintf("Self-Restart für Port %d eingeplant.", port), false, nil
			}

			ds := m.getDaemonCtrl().GetStatus(m.dataDir, port)
			if !m.disableSelfRestart && ds.Running && ds.BackgroundRunning {
				scheduleDetachedSelfRestart(target, port)
				scheduled = true
				return 0, fmt.Sprintf("Detached Daemon-Neustart für Port %d in 600ms eingeplant (HTTP-Antwort wird sauber ausgeliefert).", port), false, nil
			}

			return 0, fmt.Sprintf("Binary installiert & Ephemeral-Healthcheck bestanden. Da Zenit Ops nicht als Hintergrund-Daemon läuft (Modus: %s), starte den Prozess manuell neu oder führe '%s daemon restart --port %d' aus.", nonEmpty(ds.Mode, "foreground"), target, port), false, nil
		})
		if !ok {
			return false, formatStepFailure(st)
		}
		m.updateRun(run, func(r *Run) {
			r.HealthOK = true
			r.RestartScheduled = scheduled
		}, "promote_complete", fmt.Sprintf("Self-Promote abgeschlossen: %s", target))
		if scheduled {
			return true, fmt.Sprintf("Binary installiert (%s) — Daemon-Neustart auf Port %d wurde eingeplant.", target, port)
		}
		return true, fmt.Sprintf("Binary installiert (%s) — Ephemeral-Healthcheck bestanden (manueller Neustart erforderlich).", target)
	}

	// CLI mode: Stop existing daemon, start new binary, verify /api/health, auto-rollback on failure!
	bindHost, healthURL := m.daemonBindAndHealthURL(port)
	ctrl := m.getDaemonCtrl()

	restartCmdStr := fmt.Sprintf("daemon stop && daemon start %s --port %d && GET %s", target, port, healthURL)
	st, ok = m.executeStep(ctx, run, "promote-restart", "Daemon-Neustart & Live-Healthcheck", "promote", 0, restartCmdStr, func() (int, string, bool, error) {
		_, _ = ctrl.Stop(m.dataDir)
		pid, logPath, startErr := ctrl.Start(m.dataDir, target, bindHost, port)
		if startErr != nil {
			return 1, fmt.Sprintf("Start des neuen Daemons fehlgeschlagen: %v", startErr), false, startErr
		}
		if !m.waitForHealthURL(ctx, healthURL) {
			msg := fmt.Sprintf("Live-Healthcheck %s nach %s fehlgeschlagen (PID %d, Log: %s)", healthURL, m.getHealthTimeout(), pid, logPath)
			return 1, msg, false, errors.New(msg)
		}
		return 0, fmt.Sprintf("Daemon gestartet (PID %d) und %s ist gesund (HTTP 200).", pid, healthURL), false, nil
	})
	if ok {
		m.updateRun(run, func(r *Run) {
			r.HealthOK = true
		}, "promote_complete", fmt.Sprintf("Self-Promote erfolgreich & Healthcheck bestanden auf Port %d", port))
		return true, fmt.Sprintf("Self-Promote erfolgreich: %s läuft gesund auf Port %d.", target, port)
	}

	// Automatic rollback on restart/healthcheck failure!
	failureReason := formatStepFailure(st)
	_, _ = ctrl.Stop(m.dataDir)

	if hadBackup && fileExists(backup) {
		rbCmd := fmt.Sprintf("restore %s -> %s && daemon start --port %d", backup, target, port)
		rbStep, _ := m.executeStep(ctx, run, "promote-rollback", "Automatischer Rollback auf vorherige Binary", "rollback", 0, rbCmd, func() (int, string, bool, error) {
			if err := restoreBackupBinary(target, backup); err != nil {
				return 1, fmt.Sprintf("Rollback fehlgeschlagen: %v", err), false, err
			}
			pid, _, startErr := ctrl.Start(m.dataDir, target, bindHost, port)
			if startErr != nil {
				return 1, fmt.Sprintf("Vorherige Binary wiederhergestellt (%s), aber Neustart fehlgeschlagen: %v", target, startErr), false, startErr
			}
			if !m.waitForHealthURL(ctx, healthURL) {
				return 1, fmt.Sprintf("Vorherige Binary wiederhergestellt (PID %d), aber %s antwortet noch nicht gesund.", pid, healthURL), false, errors.New("rollback healthcheck failed")
			}
			return 0, fmt.Sprintf("Vorherige gesunde Binary wiederhergestellt (PID %d) und auf %s verifiziert.", pid, healthURL), false, nil
		})
		m.updateRun(run, func(r *Run) {
			r.RolledBack = true
			r.HealthOK = false
		}, "promote_rolled_back", fmt.Sprintf("Promote fehlgeschlagen — automatischer Rollback durchgeführt (%s)", rbStep.Status))
		return false, failureReason + "\nAutomatischer Rollback durchgeführt: " + rbStep.Output
	}

	return false, failureReason + "\nKein Backup (.prev) für automatischen Rollback vorhanden."
}

func (m *Manager) runRollbackPipeline(
	ctx context.Context,
	run *Run,
	opts RollbackOptions,
) (bool, string) {
	target, backup, err := m.resolvePromoteTarget(opts.TargetBinary)
	if err != nil {
		return false, err.Error()
	}
	port, err := m.resolvePort(opts.Port)
	if err != nil {
		return false, err.Error()
	}
	if !fileExists(backup) {
		return false, ErrBackupNotFound.Error()
	}

	// Step 1: Atomically restore backup -> target (saving broken binary to <target>.failed briefly)
	restoreCmd := fmt.Sprintf("restore %s -> %s", backup, target)
	st, ok := m.executeStep(ctx, run, "rollback-restore", "Backup-Binary (.prev) wiederherstellen", "rollback", 0, restoreCmd, func() (int, string, bool, error) {
		if err := restoreBackupBinary(target, backup); err != nil {
			return 1, fmt.Sprintf("Wiederherstellung fehlgeschlagen: %v", err), false, err
		}
		return 0, fmt.Sprintf("Backup %s atomar nach %s wiederhergestellt.", backup, target), false, nil
	})
	if !ok {
		return false, formatStepFailure(st)
	}

	m.updateRun(run, func(r *Run) {
		r.PromotedBinary = target
		r.BackupBinary = backup
		r.RolledBack = true
	}, "rollback_restored", fmt.Sprintf("Backup wiederhergestellt: %s", target))

	if opts.NoRestart {
		m.executeStep(ctx, run, "rollback-restart", "Daemon-Neustart", "rollback", 0, "skipped (--no-restart)", func() (int, string, bool, error) {
			return 0, "Daemon-Neustart übersprungen (--no-restart).", true, nil
		})
		m.updateRun(run, func(r *Run) {
			r.HealthOK = true
		}, "rollback_complete", fmt.Sprintf("Rollback abgeschlossen (ohne Neustart): %s", target))
		return true, fmt.Sprintf("Rollback erfolgreich (%s) — Neustart übersprungen (--no-restart).", target)
	}

	bindHost, healthURL := m.daemonBindAndHealthURL(port)
	ctrl := m.getDaemonCtrl()
	restartCmd := fmt.Sprintf("daemon stop && daemon start %s --port %d && GET %s", target, port, healthURL)
	st, ok = m.executeStep(ctx, run, "rollback-restart", "Daemon mit Backup-Binary neu starten", "rollback", 0, restartCmd, func() (int, string, bool, error) {
		_, _ = ctrl.Stop(m.dataDir)
		pid, logPath, startErr := ctrl.Start(m.dataDir, target, bindHost, port)
		if startErr != nil {
			return 1, fmt.Sprintf("Neustart nach Rollback fehlgeschlagen: %v", startErr), false, startErr
		}
		if !m.waitForHealthURL(ctx, healthURL) {
			msg := fmt.Sprintf("Healthcheck %s nach Rollback fehlgeschlagen (PID %d, Log: %s)", healthURL, pid, logPath)
			return 1, msg, false, errors.New(msg)
		}
		return 0, fmt.Sprintf("Vorherige Binary gestartet (PID %d) und auf %s verifiziert.", pid, healthURL), false, nil
	})
	if !ok {
		m.updateRun(run, func(r *Run) {
			r.HealthOK = false
		}, "rollback_failed", "Rollback-Binary wiederhergestellt, aber Daemon-Healthcheck fehlgeschlagen")
		return false, formatStepFailure(st)
	}

	m.updateRun(run, func(r *Run) {
		r.HealthOK = true
	}, "rollback_complete", fmt.Sprintf("Rollback & Healthcheck auf Port %d erfolgreich", port))
	return true, fmt.Sprintf("Rollback erfolgreich: %s läuft gesund auf Port %d.", target, port)
}

func deriveBuildVersion(ctx context.Context, repoPath string) string {
	verCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if out, err := runQuickCommand(verCtx, repoPath, "git", "describe", "--tags", "--always", "--dirty"); err == nil {
		if v := firstLine(out); v != "" {
			return v
		}
	}
	return "dev"
}

func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".zenit-write-probe-*")
	if err != nil {
		return err
	}
	probePath := f.Name()
	_ = f.Close()
	_ = os.Remove(probePath)
	return nil
}

// atomicBackupAndSwap preserves an existing target binary at backup (.prev) and atomically
// installs newBin at target on both Unix and Windows.
func atomicBackupAndSwap(newBin, target, backup string) (bool, error) {
	if !fileExists(newBin) {
		return false, fmt.Errorf("candidate binary does not exist: %s", newBin)
	}
	targetExists := fileExists(target)

	if runtime.GOOS == "windows" {
		hadBackup := false
		if targetExists {
			_ = os.Remove(backup)
			if err := os.Rename(target, backup); err != nil {
				return false, fmt.Errorf("backup existing binary on windows: %w", err)
			}
			hadBackup = true
		}
		if err := os.Rename(newBin, target); err != nil {
			if hadBackup {
				_ = os.Rename(backup, target)
			}
			return false, fmt.Errorf("install new binary on windows: %w", err)
		}
		return hadBackup, nil
	}

	hadBackup := false
	if targetExists {
		if err := copyFileAtomic(target, backup, 0o755); err != nil {
			return false, fmt.Errorf("backup existing binary to %s: %w", backup, err)
		}
		hadBackup = true
	}
	if err := os.Chmod(newBin, 0o755); err != nil {
		return hadBackup, fmt.Errorf("chmod new binary: %w", err)
	}
	if err := os.Rename(newBin, target); err != nil {
		return hadBackup, fmt.Errorf("swap binary into place: %w", err)
	}
	return hadBackup, nil
}

// restoreBackupBinary atomically restores backup (.prev) over target, briefly saving any
// broken target binary to <target>.failed so rollback stays atomic and recoverable.
func restoreBackupBinary(target, backup string) error {
	if !fileExists(backup) {
		return ErrBackupNotFound
	}
	failedBin := target + ".failed"
	movedTarget := false
	if fileExists(target) {
		_ = os.Remove(failedBin)
		if err := os.Rename(target, failedBin); err != nil {
			return fmt.Errorf("move broken binary aside: %w", err)
		}
		movedTarget = true
	}

	if err := os.Rename(backup, target); err != nil {
		if movedTarget {
			_ = os.Rename(failedBin, target)
		}
		return fmt.Errorf("restore backup binary: %w", err)
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(target, 0o755)
	}
	if movedTarget {
		_ = os.Remove(failedBin)
	}
	return nil
}

func copyFileAtomic(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	dir := filepath.Dir(dst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(dst)+".*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return err
	}
	if runtime.GOOS != "windows" {
		if err := tmp.Chmod(mode); err != nil {
			_ = tmp.Close()
			return err
		}
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, dst); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// daemonBindAndHealthURL returns the bind host the daemon was running with (read before Stop clears
// daemon.json) and the matching local health URL.
func (m *Manager) daemonBindAndHealthURL(port int) (bindHost, healthURL string) {
	bindHost = "0.0.0.0"
	if meta, err := daemon.ReadMetadata(m.dataDir); err == nil && strings.TrimSpace(meta.Host) != "" {
		bindHost = strings.TrimSpace(meta.Host)
	}
	probeHost := strings.Trim(bindHost, "[]")
	if probeHost == "0.0.0.0" || probeHost == "::" {
		probeHost = "127.0.0.1"
	}
	return bindHost, "http://" + net.JoinHostPort(probeHost, strconv.Itoa(port)) + "/api/health"
}

func scheduleDetachedSelfRestart(targetBinary string, port int) {
	go func() {
		time.Sleep(600 * time.Millisecond)
		cmd := exec.Command(targetBinary, "daemon", "restart", "--port", strconv.Itoa(port))
		cmd.Stdin = nil
		cmd.Stdout = nil
		cmd.Stderr = nil
		detachProcess(cmd)
		if err := cmd.Start(); err == nil && cmd.Process != nil {
			_ = cmd.Process.Release()
		}
	}()
}

func nonEmpty(v, fallback string) string {
	if strings.TrimSpace(v) != "" {
		return strings.TrimSpace(v)
	}
	return fallback
}
