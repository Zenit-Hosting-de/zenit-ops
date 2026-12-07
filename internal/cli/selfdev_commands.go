package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/selfdev"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

const (
	selfStatusUsage  = "Verwendung: zenit-ops self-status [pfad] [--port <port>] [--strict] [--json]"
	selfVerifyUsage  = "Verwendung: zenit-ops self-verify [pfad] [--fast] [--css-only] [--skip-tests] [--browser] [--browser-url <url>] [--json]"
	selfPromoteUsage = "Verwendung: zenit-ops self-promote [pfad] [--target <bin>] [--port <port>] [--fast] [--skip-tests] [--skip-verify] [--browser] [--no-restart] [--rollback] [--json]"
	selfImproveUsage = "Verwendung: zenit-ops self-improve <aufgabe> [--path <pfad>] [--provider <id>] [--model <m>] [--effort <e>] [--max-iterations 3] [--fast] [--browser] [--browser-url <url>] [--auto-promote] [--port 3333] [--json]"
)

func runSelfStatus(args []string, stdout, stderr io.Writer, version, dataDir string) int {
	repoArg := "."
	port := 0
	strict := false
	asJSON := false

	var portRaw *string
	fs := newFlagSet("self-status", stderr)
	fs.Usage = func() { fmt.Fprintln(stdout, selfStatusUsage) }
	fs.Func("port", "", func(v string) error { portRaw = &v; return nil })
	fs.BoolVar(&strict, "strict", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	if portRaw != nil {
		p, err := parseSelfDevPort(*portRaw)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 2
		}
		port = p
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	resolvedDataDir := resolveDataDir(dataDir)
	effectivePort := port
	if effectivePort <= 0 {
		effectivePort = DiscoverDaemonPort(resolvedDataDir)
	}

	mgr := selfdev.NewManager(selfdev.ManagerOptions{
		DataDir: resolvedDataDir,
		Version: displayVersion(version),
		Port:    effectivePort,
	})

	sigCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(sigCtx, 15*time.Second)
	defer cancel()

	st := mgr.DetectPath(ctx, absPath)
	strictFailed := strict && (!st.IsZenitOpsRepo || !st.HarnessReady)

	if asJSON {
		if code := writeCLIJSON(stdout, st); code != 0 {
			return code
		}
		if strictFailed {
			return 1
		}
		return 0
	}

	printSelfDevStatus(stdout, st)
	if strictFailed {
		fmt.Fprintln(stderr, "\nStrict-Check fehlgeschlagen: Zielpfad ist kein vollständiges Zenit-Ops-Repository mit bereitgestelltem .agent/-Harness.")
		return 1
	}
	return 0
}

func runSelfVerify(args []string, stdout, stderr io.Writer, version, dataDir string) int {
	repoArg := "."
	opts := selfdev.VerifyOptions{}
	asJSON := false

	fs := newFlagSet("self-verify", stderr)
	fs.Usage = func() { fmt.Fprintln(stdout, selfVerifyUsage) }
	fs.BoolVar(&opts.Fast, "fast", false, "")
	fs.BoolVar(&opts.CSSOnly, "css-only", false, "")
	fs.BoolVar(&opts.SkipTests, "skip-tests", false, "")
	fs.BoolVar(&opts.WithBrowser, "browser", false, "")
	fs.StringVar(&opts.BrowserURL, "browser-url", "", "")
	fs.BoolVar(&asJSON, "json", false, "")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	opts.BrowserURL = strings.TrimSpace(opts.BrowserURL)

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 2
	}
	if !selfdev.IsZenitOpsRepo(absPath) {
		fmt.Fprintf(stderr, "Fehler: %s ist kein Zenit-Ops-Repository (go.mod mit github.com/Zenit-Hosting-de/zenit-ops, cmd/zenit-ops/main.go und frontend/package.json erforderlich).\n", absPath)
		return 2
	}

	resolvedDataDir := resolveDataDir(dataDir)
	ws := resolveWorkspaceConfigForCLI(resolvedDataDir, absPath)
	mgr := selfdev.NewManager(selfdev.ManagerOptions{
		DataDir: resolvedDataDir,
		Version: displayVersion(version),
		Port:    DiscoverDaemonPort(resolvedDataDir),
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	run, runErr := mgr.RunVerifySync(ctx, ws, opts)
	if runErr != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", runErr)
		if errors.Is(runErr, selfdev.ErrNotZenitOpsRepo) {
			return 2
		}
		return 1
	}

	if asJSON {
		if code := writeCLIJSON(stdout, run); code != 0 {
			return code
		}
	} else {
		printSelfDevRunSummary(stdout, "Zenit Ops Self-Verify", run)
	}

	if run.Status == selfdev.StatusPassed {
		return 0
	}
	return 1
}

func runSelfPromote(args []string, stdout, stderr io.Writer, version, dataDir string) int {
	repoArg := "."
	targetBinary := ""
	port := 0
	fast := false
	skipTests := false
	skipVerify := false
	withBrowser := false
	noRestart := false
	rollback := false
	asJSON := false

	var portRaw *string
	fs := newFlagSet("self-promote", stderr)
	fs.Usage = func() { fmt.Fprintln(stdout, selfPromoteUsage) }
	fs.StringVar(&targetBinary, "target", "", "")
	fs.Func("port", "", func(v string) error { portRaw = &v; return nil })
	fs.BoolVar(&fast, "fast", false, "")
	fs.BoolVar(&skipTests, "skip-tests", false, "")
	fs.BoolVar(&skipVerify, "skip-verify", false, "")
	fs.BoolVar(&withBrowser, "browser", false, "")
	fs.BoolVar(&noRestart, "no-restart", false, "")
	fs.BoolVar(&rollback, "rollback", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	if portRaw != nil {
		p, err := parseSelfDevPort(*portRaw)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 2
		}
		port = p
	}
	targetBinary = strings.TrimSpace(targetBinary)

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 2
	}
	if !rollback && !selfdev.IsZenitOpsRepo(absPath) {
		fmt.Fprintf(stderr, "Fehler: %s ist kein Zenit-Ops-Repository (go.mod mit github.com/Zenit-Hosting-de/zenit-ops, cmd/zenit-ops/main.go und frontend/package.json erforderlich).\n", absPath)
		return 2
	}

	resolvedDataDir := resolveDataDir(dataDir)
	effectivePort := port
	if effectivePort <= 0 {
		effectivePort = DiscoverDaemonPort(resolvedDataDir)
	}

	ws := resolveWorkspaceConfigForCLI(resolvedDataDir, absPath)
	mgr := selfdev.NewManager(selfdev.ManagerOptions{
		DataDir: resolvedDataDir,
		Version: displayVersion(version),
		Port:    effectivePort,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var (
		run    selfdev.Run
		runErr error
		title  = "Zenit Ops Self-Promote"
	)

	if rollback {
		title = "Zenit Ops Self-Rollback"
		run, runErr = mgr.Rollback(ctx, ws, selfdev.RollbackOptions{
			TargetBinary: targetBinary,
			Port:         effectivePort,
			NoRestart:    noRestart,
		})
	} else {
		run, runErr = mgr.RunPromoteSync(ctx, ws, selfdev.PromoteOptions{
			TargetBinary:         targetBinary,
			Port:                 effectivePort,
			Fast:                 fast,
			SkipTests:            skipTests,
			SkipVerify:           skipVerify,
			WithBrowser:          withBrowser,
			NoRestart:            noRestart,
			InProcessSelfRestart: false,
		})
	}
	if runErr != nil {
		if errors.Is(runErr, selfdev.ErrBackupNotFound) {
			fmt.Fprintf(stderr, "Fehler: kein Backup (.prev) für Rollback vorhanden (%v).\n", runErr)
			return 1
		}
		fmt.Fprintf(stderr, "Fehler: %v\n", runErr)
		if errors.Is(runErr, selfdev.ErrNotZenitOpsRepo) {
			return 2
		}
		return 1
	}

	if asJSON {
		if code := writeCLIJSON(stdout, run); code != 0 {
			return code
		}
	} else {
		printSelfDevRunSummary(stdout, title, run)
	}

	if run.Status == selfdev.StatusPassed {
		return 0
	}
	return 1
}

func runSelfImprove(args []string, stdout, stderr io.Writer, version, dataDir string) int {
	repoArg := "."
	opts := selfdev.AutoLoopOptions{
		MaxIterations: 3,
	}
	port := 0
	asJSON := false

	var portRaw, iterRaw *string
	fs := newFlagSet("self-improve", stderr)
	fs.Usage = func() { fmt.Fprintln(stdout, selfImproveUsage) }
	fs.StringVar(&repoArg, "path", repoArg, "")
	fs.StringVar(&opts.Provider, "provider", "", "")
	fs.StringVar(&opts.Model, "model", "", "")
	fs.StringVar(&opts.Effort, "effort", "", "")
	fs.Func("max-iterations", "", func(v string) error { iterRaw = &v; return nil })
	fs.BoolVar(&opts.FastVerify, "fast", false, "")
	fs.BoolVar(&opts.WithBrowser, "browser", false, "")
	fs.StringVar(&opts.BrowserURL, "browser-url", "", "")
	fs.BoolVar(&opts.AutoPromote, "auto-promote", false, "")
	fs.Func("port", "", func(v string) error { portRaw = &v; return nil })
	fs.BoolVar(&asJSON, "json", false, "")
	taskParts, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if iterRaw != nil {
		n, err := parseSelfDevIterations(*iterRaw)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 2
		}
		opts.MaxIterations = n
	}
	if portRaw != nil {
		p, err := parseSelfDevPort(*portRaw)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 2
		}
		port = p
	}
	repoArg = strings.TrimSpace(repoArg)
	opts.Provider = strings.TrimSpace(opts.Provider)
	opts.Model = strings.TrimSpace(opts.Model)
	opts.Effort = strings.TrimSpace(opts.Effort)
	opts.BrowserURL = strings.TrimSpace(opts.BrowserURL)

	opts.Task = strings.TrimSpace(strings.Join(taskParts, " "))
	if opts.Task == "" {
		fmt.Fprintln(stderr, "Fehler: eine Aufgabenbeschreibung (<aufgabe>) ist erforderlich.")
		fmt.Fprintln(stderr, selfImproveUsage)
		return 2
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 2
	}
	if !selfdev.IsZenitOpsRepo(absPath) {
		fmt.Fprintf(stderr, "Fehler: %s ist kein Zenit-Ops-Repository (go.mod mit github.com/Zenit-Hosting-de/zenit-ops, cmd/zenit-ops/main.go und frontend/package.json erforderlich).\n", absPath)
		return 2
	}

	resolvedDataDir := resolveDataDir(dataDir)
	effectivePort := port
	if effectivePort <= 0 {
		effectivePort = DiscoverDaemonPort(resolvedDataDir)
	}
	opts.Port = effectivePort

	var (
		customCfg       config.CustomProviderConfig
		defaultProvider string
		tracker         *telemetry.Tracker
		guardian        *telemetry.Guardian
	)
	if store, storeErr := config.NewStore(resolvedDataDir); storeErr == nil {
		cfg := store.Snapshot()
		customCfg = cfg.CustomProvider
		defaultProvider = strings.TrimSpace(cfg.DefaultProvider)
		if tr, trErr := telemetry.NewTracker(resolvedDataDir); trErr == nil {
			tracker = tr
			guardian = telemetry.NewGuardian(tr, store)
		}
	}

	registry := providers.NewRegistry(customCfg)
	ws := resolveWorkspaceConfigForCLI(resolvedDataDir, absPath)
	if opts.Provider == "" && ws.DefaultProvider == "" && defaultProvider != "" {
		ws.DefaultProvider = defaultProvider
	}

	mgr := selfdev.NewManager(selfdev.ManagerOptions{
		DataDir:  resolvedDataDir,
		Version:  displayVersion(version),
		Port:     effectivePort,
		Registry: registry,
		Tracker:  tracker,
		Guardian: guardian,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	run, runErr := mgr.RunAutoLoopSync(ctx, ws, opts)
	if runErr != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", runErr)
		if errors.Is(runErr, selfdev.ErrNotZenitOpsRepo) {
			return 2
		}
		return 1
	}

	if asJSON {
		if code := writeCLIJSON(stdout, run); code != 0 {
			return code
		}
	} else {
		printSelfDevRunSummary(stdout, "Zenit Ops Self-Improve", run)
	}

	if run.Status == selfdev.StatusPassed || run.Status == selfdev.StatusReadyToPromote {
		return 0
	}
	return 1
}

func printSelfDevStatus(w io.Writer, st selfdev.Status) {
	fmt.Fprintf(w, "Zenit Ops Self-Development Status: %s\n", st.RepoPath)
	fmt.Fprintln(w, "================================================================")

	repoState := "Nein (kein Zenit-Ops-Checkout)"
	if st.IsZenitOpsRepo {
		repoState = "Ja (verifiziertes Zenit-Ops-Repository)"
	}
	fmt.Fprintf(w, "  Repo-Status:      %s\n", repoState)
	fmt.Fprintf(w, "  Version:          %s\n", st.CurrentVersion)

	branchLabel := st.GitBranch
	if branchLabel == "" {
		branchLabel = "-"
	}
	if st.GitCommit != "" {
		branchLabel += " (" + st.GitCommit + ")"
	}
	if st.GitDirty {
		branchLabel += fmt.Sprintf(" [DIRTY: %d Änderung(en)]", len(st.ChangedFiles))
	} else if st.GitBranch != "" {
		branchLabel += " [sauber]"
	}
	fmt.Fprintf(w, "  Git-Branch:       %s\n", branchLabel)
	if len(st.ChangedFiles) > 0 {
		limit := min(len(st.ChangedFiles), 8)
		for _, f := range st.ChangedFiles[:limit] {
			fmt.Fprintf(w, "                    • %s\n", f)
		}
		if len(st.ChangedFiles) > limit {
			fmt.Fprintf(w, "                    … (+%d weitere Dateien)\n", len(st.ChangedFiles)-limit)
		}
	}

	fmt.Fprintln(w, "\nToolchain:")
	fmt.Fprintf(w, "  Go:               %s\n", formatToolchainEntry(st.Toolchain.GoFound, st.Toolchain.GoVersion, "nicht gefunden"))
	fmt.Fprintf(w, "  Node.js:          %s\n", formatToolchainEntry(st.Toolchain.NodeFound, st.Toolchain.NodeVersion, "nicht gefunden"))
	fmt.Fprintf(w, "  npm:              %s\n", formatToolchainEntry(st.Toolchain.NpmFound, st.Toolchain.NpmVersion, "nicht gefunden"))
	fmt.Fprintf(w, "  node_modules:     %s\n", formatToolchainEntry(st.Toolchain.HasNodeModules, "frontend/node_modules vorhanden", "fehlt (cd frontend && npm ci)"))
	if st.Toolchain.HasChrome {
		fmt.Fprintf(w, "  Chrome/Chromium:  [OK] %s\n", st.Toolchain.ChromePath)
	} else {
		fmt.Fprintln(w, "  Chrome/Chromium:  [OPT] nicht gefunden (für --browser optional)")
	}

	fmt.Fprintln(w, "\n.agent/ Self-Improvement-Harness:")
	if st.HarnessReady {
		fmt.Fprintln(w, "  Harness-Status:   [OK] Vollständig einsatzbereit")
	} else {
		fmt.Fprintf(w, "  Harness-Status:   [WARN] Unvollständig (%d Datei(en) fehlen)\n", len(st.MissingHarnessFiles))
		for _, missing := range st.MissingHarnessFiles {
			fmt.Fprintf(w, "                    • fehlt: %s\n", missing)
		}
	}

	fmt.Fprintln(w, "\nIsolierter Dev-Stack (:3334 / :4200):")
	fmt.Fprintf(w, "  Dev-Backend:      %s (%s)\n", formatServiceState(st.DevStack.BackendRunning, st.DevStack.BackendHealthy), st.DevStack.BackendURL)
	fmt.Fprintf(w, "  Dev-Frontend:     %s (%s)\n", formatServiceState(st.DevStack.FrontendRunning, st.DevStack.FrontendHealthy), st.DevStack.FrontendURL)

	fmt.Fprintln(w, "\nProduktiv-Daemon & Binary:")
	prodDetails := fmt.Sprintf("Port %d", st.Prod.Port)
	if st.Prod.PID > 0 {
		prodDetails += fmt.Sprintf(", PID %d", st.Prod.PID)
	}
	if st.Prod.Mode != "" {
		prodDetails += ", Modus: " + st.Prod.Mode
	}
	fmt.Fprintf(w, "  Produktiv-Daemon: %s (%s)\n", formatServiceState(st.Prod.Running, st.Prod.Healthy), prodDetails)
	fmt.Fprintf(w, "  Ziel-Binary:      %s\n", nonEmptyCLI(st.TargetBinary, "-"))
	if st.RunningExecutable != "" {
		fmt.Fprintf(w, "  Aktive Binary:    %s\n", st.RunningExecutable)
	}
	if st.HasBackup {
		fmt.Fprintf(w, "  Backup (*.prev):  [OK] %s\n", st.BackupBinary)
	} else {
		fmt.Fprintf(w, "  Backup (*.prev):  [NEIN] %s\n", nonEmptyCLI(st.BackupBinary, "kein Backup vorhanden"))
	}

	if st.ActiveRun != nil {
		fmt.Fprintf(w, "\nAktiver Lauf:       %s (%s, Status: %s)\n", st.ActiveRun.ID, st.ActiveRun.Kind, st.ActiveRun.Status)
	} else if st.LastRun != nil {
		fmt.Fprintf(w, "\nLetzter Lauf:       %s (%s, Status: %s, %.2fs)\n", st.LastRun.ID, st.LastRun.Kind, st.LastRun.Status, st.LastRun.DurationSec)
		if st.LastRun.Summary != "" {
			fmt.Fprintf(w, "  Zusammenfassung:  %s\n", truncateSingleLine(st.LastRun.Summary, 110))
		}
	}
}

func printSelfDevRunSummary(w io.Writer, title string, run selfdev.Run) {
	fmt.Fprintf(w, "%s: %s\n", title, run.RepoPath)
	fmt.Fprintln(w, "================================================================")
	fmt.Fprintf(w, "  Run-ID:           %s\n", run.ID)
	fmt.Fprintf(w, "  Status:           %s\n", run.Status)
	fmt.Fprintf(w, "  Dauer:            %.2fs\n", run.DurationSec)

	if run.Task != "" {
		fmt.Fprintf(w, "  Aufgabe:          %s\n", truncateSingleLine(run.Task, 100))
	}
	if run.Provider != "" {
		provLine := run.Provider
		if run.Model != "" {
			provLine += " / " + run.Model
		}
		if run.Effort != "" {
			provLine += " (effort=" + run.Effort + ")"
		}
		fmt.Fprintf(w, "  Provider:         %s\n", provLine)
	}
	if run.MaxIterations > 0 {
		fmt.Fprintf(w, "  Iterationen:      %d/%d\n", run.Iteration, run.MaxIterations)
	}

	if run.Kind == selfdev.KindPromote || run.Kind == selfdev.KindRollback || run.PromotedBinary != "" || run.BackupBinary != "" {
		fmt.Fprintf(w, "  Ziel-Binary:      %s\n", nonEmptyCLI(run.PromotedBinary, "-"))
		fmt.Fprintf(w, "  Backup (*.prev):  %s\n", nonEmptyCLI(run.BackupBinary, "-"))
		healthLabel := "Nicht bestanden"
		if run.HealthOK {
			healthLabel = "OK"
		}
		fmt.Fprintf(w, "  Healthcheck:      %s\n", healthLabel)
		rolledBackLabel := "Nein"
		if run.RolledBack {
			rolledBackLabel = "Ja"
		}
		fmt.Fprintf(w, "  RolledBack:       %s\n", rolledBackLabel)
		if run.RestartScheduled {
			fmt.Fprintln(w, "  Daemon-Neustart:  Eingeplant")
		}
	}

	if len(run.Steps) > 0 {
		fmt.Fprintf(w, "\nSchritte (%d):\n", len(run.Steps))
		for _, st := range run.Steps {
			badge := stepStatusBadge(st.Status)
			iterPrefix := ""
			if st.Iteration > 0 {
				iterPrefix = fmt.Sprintf("[Runde %d] ", st.Iteration)
			}
			fmt.Fprintf(w, "  %-6s %s%s (%.2fs)\n", badge, iterPrefix, st.Name, st.DurationSec)
			if st.Status == selfdev.StepStatusFailed && strings.TrimSpace(st.Output) != "" {
				for _, line := range snippetLines(st.Output, 12, 900) {
					fmt.Fprintf(w, "         %s\n", line)
				}
			}
		}
	}

	if len(run.BrowserResults) > 0 {
		fmt.Fprintf(w, "\nBrowser-QA Audits (%d):\n", len(run.BrowserResults))
		for _, b := range run.BrowserResults {
			badge := "[OK]"
			if !b.Passed {
				badge = "[FAIL]"
			}
			fmt.Fprintf(w, "  %-6s %-14s Score %3d/100 (Note %s) | ConsoleErrors=%d NetworkErrors=%d",
				badge, b.Route, b.Score, nonEmptyCLI(b.Grade, "-"), b.ConsoleErrors, b.NetworkErrors)
			if b.Summary != "" {
				fmt.Fprintf(w, " — %s", truncateSingleLine(b.Summary, 80))
			}
			fmt.Fprintln(w)
		}
	}

	if run.Summary != "" {
		fmt.Fprintf(w, "\nErgebnis: %s\n", run.Summary)
	}
	if run.Status == selfdev.StatusReadyToPromote {
		fmt.Fprintf(w, "Nächster Schritt: zenit-ops self-promote %s\n", run.RepoPath)
	}
	if run.Error != "" && run.Error != run.Summary {
		lines := snippetLines(run.Error, 6, 500)
		if len(lines) > 0 {
			fmt.Fprintln(w, "Fehlerdetails:")
			for _, line := range lines {
				fmt.Fprintf(w, "  %s\n", line)
			}
		}
	}
}

func parseSelfDevPort(raw string) (int, error) {
	p, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || p <= 0 || p > 65535 {
		return 0, fmt.Errorf("ungültiger Port %q (erwartet 1-65535)", raw)
	}
	return p, nil
}

func parseSelfDevIterations(raw string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || n < 1 || n > 5 {
		return 0, fmt.Errorf("ungültiger Wert für --max-iterations %q (erwartet 1-5)", raw)
	}
	return n, nil
}

func stepStatusBadge(status string) string {
	switch status {
	case selfdev.StepStatusPassed:
		return "[OK]"
	case selfdev.StepStatusFailed:
		return "[FAIL]"
	case selfdev.StepStatusSkipped:
		return "[SKIP]"
	case selfdev.StepStatusRunning:
		return "[RUN]"
	default:
		return "[PEND]"
	}
}

func formatToolchainEntry(ok bool, detail, missingMsg string) string {
	if ok {
		if strings.TrimSpace(detail) != "" {
			return "[OK] " + strings.TrimSpace(detail)
		}
		return "[OK]"
	}
	return "[FEHLT] " + missingMsg
}

func formatServiceState(running, healthy bool) string {
	switch {
	case running && healthy:
		return "[OK] läuft & gesund"
	case running:
		return "[WARN] läuft (Healthcheck nicht grün)"
	default:
		return "[AUS] gestoppt"
	}
}

func nonEmptyCLI(val, fallback string) string {
	if trimmed := strings.TrimSpace(val); trimmed != "" {
		return trimmed
	}
	return fallback
}

func snippetLines(raw string, maxLines, maxChars int) []string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if maxChars > 0 {
		runes := []rune(trimmed)
		if len(runes) > maxChars {
			trimmed = string(runes[:maxChars]) + "…"
		}
	}
	rawLines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	out := make([]string, 0, min(len(rawLines), maxLines+1))
	for _, line := range rawLines {
		clean := strings.TrimRight(line, " \t")
		if clean == "" {
			continue
		}
		if len(out) >= maxLines {
			out = append(out, "… (weitere Ausgabe gekürzt)")
			break
		}
		out = append(out, clean)
	}
	return out
}
