package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/apistudio"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/autopilot"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/cli"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/environments"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/k8s"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/releases"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scheduler"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/selfdev"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/server"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/updater"
)

var version = "0.1.0"

func main() {
	if len(os.Args) > 1 {
		dataDir, _ := config.DefaultDataDir()
		if handled, code := cli.Run(os.Args[1:], os.Stdout, os.Stderr, version, dataDir); handled {
			os.Exit(code)
		}
		if handled, code := dispatchMainSubcommand(os.Args[1:], dataDir); handled {
			os.Exit(code)
		}
	}

	port := flag.Int("port", 3333, "HTTP listen port")
	host := flag.String("host", "0.0.0.0", "HTTP listen bind address")
	headless := flag.Bool("headless", false, "Do not open desktop app window automatically")
	showVersion := flag.Bool("version", false, "Print version and exit")
	checkUpdate := flag.Bool("check-update", false, "Check GitHub Releases for a newer version and exit")
	applyUpdate := flag.Bool("update", false, "Download and install the latest GitHub Release (SHA256 verified) and exit")
	runDaemon := flag.Bool("daemon", false, "Start Zenit Ops detached in the background")
	stopDaemon := flag.Bool("stop-daemon", false, "Stop a running background Zenit Ops daemon")
	daemonStatus := flag.Bool("daemon-status", false, "Show background daemon and autostart status")
	installAutostart := flag.Bool("install-autostart", false, "Register Zenit Ops to start automatically in background on login")
	uninstallAutostart := flag.Bool("uninstall-autostart", false, "Remove Zenit Ops from OS login autostart")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, `Zenit Ops v%s — DevOps & AI Workstation

Verwendung:
  zenit-ops [flags]
  zenit-ops <befehl> [argumente]

Wichtigste Befehle:
  status        Daemon-, Workspace-, Pipeline- und Kosten-Überblick
  quickstart    1-Kommando-Onboarding (Single-Repo oder Steuerer-Hub Multi-Repo)
  doctor        Toolchain-, AI-CLI-, Forge-, Daemon- und Workspace-Diagnose
  daemon        Hintergrund-Daemon steuern (start | stop | restart | status | logs)
  open          Zenit Ops Web-/Desktop-UI öffnen
  watch         Live-Events per SSE vom Daemon streamen
  self-status   Self-Dev Status (Harness, Toolchain, Dev-Stack, Produktion)
  self-verify   Self-Dev Compiler-, Test-, CSS- & optional Browser-QA-Gates
  self-promote  Atomares Self-Promote inkl. Healthcheck & Auto-Rollback
  self-improve  Autonomer Self-Improvement-Loop (KI -> Verify -> Fix -> Promote)
  completion    Shell-Completion generieren (bash | zsh | fish | powershell)
  version       Version ausgeben
  help          Vollständige CLI-Referenz (Graph, Git, Forge, MCP, QA, ...)

Server- & Daemon-Flags:
`, version)
		flag.PrintDefaults()
	}

	flag.Parse()

	if flag.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "Unbekannter Befehl: %q\nNutze 'zenit-ops help' für alle verfügbaren CLI-Befehle oder 'zenit-ops --help' für Server-Flags.\n", flag.Arg(0))
		os.Exit(2)
	}

	updater.CleanupOldBinary()

	if *showVersion {
		fmt.Printf("zenit-ops %s\n", version)
		return
	}

	dataDir, err := config.DefaultDataDir()
	if err != nil {
		log.Fatalf("resolve data dir: %v", err)
	}

	if *installAutostart {
		p, err := daemon.InstallAutostart("", *host, *port)
		if err != nil {
			log.Fatalf("Autostart einrichten fehlgeschlagen: %v", err)
		}
		fmt.Printf("Autostart aktiviert (%s).\nZenit Ops startet künftig automatisch im Hintergrund auf Port %d.\n", p, *port)
		return
	}

	if *uninstallAutostart {
		if err := daemon.UninstallAutostart(); err != nil {
			log.Fatalf("Autostart entfernen fehlgeschlagen: %v", err)
		}
		fmt.Println("Autostart entfernt.")
		return
	}

	if *daemonStatus {
		st := daemon.GetStatus(dataDir, *port)
		fmt.Printf("Daemon läuft:      %v (Modus: %s, PID: %d)\n", st.BackgroundRunning, st.Mode, st.PID)
		fmt.Printf("Daemon-Log:        %s\n", st.LogPath)
		fmt.Printf("Autostart aktiv:   %v (%s)\n", st.AutostartEnabled, st.AutostartMethod)
		fmt.Printf("Autostart-Datei:   %s\n", st.AutostartPath)
		return
	}

	if *stopDaemon {
		pid, err := daemon.StopBackground(dataDir)
		if err != nil {
			log.Fatalf("Stoppen fehlgeschlagen: %v", err)
		}
		fmt.Printf("Zenit Ops Daemon (PID %d) gestoppt.\n", pid)
		return
	}

	if *runDaemon {
		pid, logPath, err := daemon.StartBackground(dataDir, "", *host, *port)
		if err != nil {
			log.Fatalf("Hintergrund-Start fehlgeschlagen: %v", err)
		}
		fmt.Printf("Zenit Ops läuft jetzt im Hintergrund (PID %d).\n", pid)
		fmt.Printf("Local URL (ohne Code): http://127.0.0.1:%d\n", *port)
		fmt.Printf("LAN URL (mit Code):    http://%s:%d\n", server.DetectLANIP(), *port)
		fmt.Printf("Log-Datei:             %s\n", logPath)
		return
	}

	selfUpdater := updater.New(version)

	if *checkUpdate {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		chk := selfUpdater.Check(ctx)
		if chk.Error != "" {
			log.Fatalf("Update-Prüfung fehlgeschlagen: %s", chk.Error)
		}
		if chk.UpdateAvailable {
			fmt.Printf("Update verfügbar: v%s -> v%s\nRelease: %s\nInstallieren mit: zenit-ops --update\n", chk.CurrentVersion, chk.LatestVersion, chk.ReleaseURL)
		} else {
			fmt.Printf("Zenit Ops v%s ist bereits aktuell.\n", chk.CurrentVersion)
		}
		return
	}

	if *applyUpdate {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		fmt.Printf("Prüfe und installiere Update für Zenit Ops v%s...\n", version)
		res, err := selfUpdater.Apply(ctx, "")
		if err != nil {
			log.Fatalf("Update fehlgeschlagen: %v", err)
		}
		fmt.Println(res.Message)
		return
	}

	store, err := config.NewStore(dataDir)
	if err != nil {
		log.Fatalf("init config store: %v", err)
	}
	if migrated := store.MigrateAllWorkspaces(); migrated > 0 {
		log.Printf("[zenit-ops] Automatische Agent-Migration (.agent/) für %d Workspace(s) abgeschlossen.", migrated)
	}

	auth, err := server.NewAuthenticator(dataDir)
	if err != nil {
		log.Fatalf("init access token: %v", err)
	}

	eventBus := bus.New(filepath.Join(dataDir, "logs"))
	tracker, err := telemetry.NewTracker(dataDir)
	if err != nil {
		log.Fatalf("init telemetry tracker: %v", err)
	}
	guardian := telemetry.NewGuardian(tracker, store)
	collector := telemetry.NewMetricsCollector()

	cfg := store.Snapshot()
	registry := providers.NewRegistry(cfg.CustomProvider)

	// Run initial provider auto-discovery
	discCtx, discCancel := context.WithTimeout(context.Background(), 6*time.Second)
	discovered := registry.DiscoverAll(discCtx)
	discCancel()

	wsRunner := runner.New(eventBus, registry, store, tracker, guardian, collector)
	pipeEngine := pipeline.NewEngine(eventBus, registry, store, tracker, guardian)

	relService, err := releases.NewService(dataDir)
	if err != nil {
		log.Fatalf("init releases service: %v", err)
	}
	k8sService := k8s.NewService()
	sshStore, err := sshclient.NewStore(dataDir)
	if err != nil {
		log.Fatalf("init ssh store: %v", err)
	}
	k8sService.SetSSHRunner(sshStore, func(hostID string) (string, bool) {
		h, ok := sshStore.Get(hostID)
		if !ok {
			return "", false
		}
		return h.Name, true
	})
	envStore, err := environments.NewStore(dataDir)
	if err != nil {
		log.Fatalf("init environments store: %v", err)
	}
	memStore, err := memory.NewStore(dataDir)
	if err != nil {
		log.Fatalf("init long-term memory store: %v", err)
	}
	taskStore, err := tasks.NewStore(dataDir)
	if err != nil {
		log.Fatalf("init task board store: %v", err)
	}
	handoffStore, err := handoff.NewStore(dataDir)
	if err != nil {
		log.Fatalf("init handoff store: %v", err)
	}
	schedEngine, err := scheduler.NewEngine(
		dataDir,
		eventBus,
		scheduler.NewExecutorWithOptions(scheduler.ExecutorOptions{
			Store:    store,
			Runner:   wsRunner,
			Handoff:  handoffStore,
			Tracker:  tracker,
			SSHStore: sshStore,
			DeployRunner: func(ctx context.Context, ws config.Workspace, task scheduler.Task) (string, error) {
				spec := strings.TrimSpace(task.Prompt)
				env := "dev"
				dryRun := false
				releaseTag := ""
				if spec != "" {
					parts := strings.SplitN(spec, "|", 2)
					envPart := strings.TrimSpace(parts[0])
					if len(parts) == 2 {
						releaseTag = strings.TrimSpace(parts[1])
					}
					if strings.HasSuffix(strings.ToLower(envPart), ":dry-run") {
						dryRun = true
						envPart = strings.TrimSpace(envPart[:len(envPart)-len(":dry-run")])
					}
					if envPart != "" {
						env = strings.ToLower(envPart)
					}
				}
				targetRunID, err := latestAutoDeployableRun(pipeEngine.ListRuns(ws.ID), ws.Name)
				if err != nil {
					return "", err
				}
				var layerIDs []string
				if lid := strings.TrimSpace(task.LayerID); lid != "" {
					layerIDs = []string{lid}
				}
				results, err := pipeEngine.DeployRunWithOptions(ctx, ws.ID, targetRunID, pipeline.DeployRunOptions{
					LayerIDs:    layerIDs,
					Environment: env,
					ReleaseTag:  releaseTag,
					DryRun:      dryRun,
				})
				if err != nil {
					return "", err
				}
				okCount, failCount := 0, 0
				for _, res := range results {
					if res.Status == "failed" {
						failCount++
					} else if res.Status == "deployed" || res.Status == "ci_triggered" || res.Status == "dry_run" {
						okCount++
					}
				}
				modeLabel := env
				if dryRun {
					modeLabel += " (Dry-Run)"
				}
				summary := fmt.Sprintf("Deploy [%s] für %s: %d OK, %d Fehler", modeLabel, targetRunID, okCount, failCount)
				if failCount > 0 {
					return summary, fmt.Errorf("%s", summary)
				}
				return summary, nil
			},
			PipelineStarter: func(ctx context.Context, ws config.Workspace, task scheduler.Task) (string, error) {
				ticket := strings.TrimSpace(task.Prompt)
				if ticket == "" {
					ticket = "Geplante Automation: " + task.Name
				}
				run, err := pipeEngine.StartRun(ws, pipeline.StartRequest{
					Ticket:         ticket,
					StartLayer:     strings.TrimSpace(task.LayerID),
					AutoRetry:      true,
					AutoPlan:       len(ws.Layers) > 1,
					EnableVerifier: true,
					VerifierAgent:  strings.TrimSpace(task.Subagent),
				})
				if err != nil {
					return "", err
				}
				return fmt.Sprintf("Pipeline %s gestartet (%s)", run.ID, run.Status), nil
			},
		}),
	)
	if err != nil {
		log.Fatalf("init scheduler engine: %v", err)
	}
	browserMgr := browser.NewManager(dataDir)
	defer func() { _ = browserMgr.Close() }()
	devstackMgr := devstack.NewManager(dataDir, eventBus)
	defer devstackMgr.StopAllGlobal()
	graphEngine := codegraph.NewEngine(store, eventBus)
	defer graphEngine.StopWatcher()
	forgeService, err := gitforge.NewService(dataDir)
	if err != nil {
		log.Fatalf("init gitforge service: %v", err)
	}
	autopilotEngine, err := autopilot.NewEngine(dataDir, store, taskStore, pipeEngine, eventBus)
	if err != nil {
		log.Fatalf("init autopilot engine: %v", err)
	}
	autopilotEngine.Start()
	defer autopilotEngine.Stop()
	selfdevMgr := selfdev.NewManager(selfdev.ManagerOptions{
		DataDir:  dataDir,
		Version:  version,
		Port:     *port,
		Bus:      eventBus,
		Registry: registry,
		DevStack: devstackMgr,
		Browser:  browserMgr,
		Tracker:  tracker,
		Guardian: guardian,
	})
	defer func() {
		for _, ws := range store.ListWorkspaces() {
			selfdevMgr.CancelWorkspace(ws.ID)
		}
		selfdevMgr.CancelWorkspace("local")
	}()

	wsRunner.SetSSHStore(sshStore)
	wsRunner.SetMemoryStore(memStore)
	wsRunner.SetHandoffStore(handoffStore)
	wsRunner.SetJobLifecycleCallback(func(wsID, jobID, status, _ string) {
		if wsID == "" || jobID == "" {
			return
		}
		if next, ok := taskStatusForJob(status); ok {
			_, _ = taskStore.UpdateByJobID(wsID, jobID, string(next))
		}
	})

	pipeEngine.SetSSHStore(sshStore)
	pipeEngine.SetMemoryStore(memStore)
	pipeEngine.SetPRCreator(pipeline.NewForgePRCreator(forgeService))
	pipeEngine.SetForgeService(forgeService)
	pipeEngine.SetRunLifecycleCallback(func(run *pipeline.PipelineRun) {
		if run == nil || run.WorkspaceID == "" || run.ID == "" {
			return
		}
		var prURLs []string
		var summaryParts []string
		for _, le := range run.Layers {
			if le == nil {
				continue
			}
			if u := strings.TrimSpace(le.PRURL); u != "" {
				prURLs = append(prURLs, u)
			}
			if s := strings.TrimSpace(le.Summary); s != "" {
				summaryParts = append(summaryParts, fmt.Sprintf("[%s] %s", le.LayerID, s))
			}
		}
		switch run.Status {
		case pipeline.RunDone:
			_, _ = taskStore.UpdateByPipelineRun(run.WorkspaceID, run.ID, string(tasks.StatusReview), prURLs)
			if len(summaryParts) > 0 || len(run.HumanAnswers) > 0 {
				qaPairs := make([][2]string, 0, len(run.HumanAnswers))
				for _, qa := range run.HumanAnswers {
					qaPairs = append(qaPairs, [2]string{qa.Question, qa.Answer})
				}
				if created, err := memStore.ExtractFromPipelineSummary(run.WorkspaceID, run.ID, run.Ticket, summaryParts, qaPairs); err == nil && len(created) > 0 {
					if ws, ok := store.GetWorkspace(run.WorkspaceID); ok && strings.TrimSpace(ws.Path) != "" {
						_ = memStore.SyncToMarkdown(ws.ID, ws.Path)
					}
				}
			}
		case pipeline.RunFailed, pipeline.RunAborted:
			_, _ = taskStore.UpdateByPipelineRun(run.WorkspaceID, run.ID, string(tasks.StatusBacklog), prURLs)
		default:
			if len(prURLs) > 0 {
				_, _ = taskStore.UpdateByPipelineRun(run.WorkspaceID, run.ID, "", prURLs)
			}
		}
		autopilotEngine.OnPipelineUpdate(run)
	})
	graphEngine.SetMemoryStore(memStore)
	if err := pipeEngine.LoadPersistedRuns(); err != nil {
		log.Printf("[zenit-ops] Hinweis: Persistierte Pipeline-Runs konnten nicht vollständig geladen werden: %v", err)
	}

	lanIP := server.DetectLANIP()
	localURL := fmt.Sprintf("http://127.0.0.1:%d", *port)
	lanURL := fmt.Sprintf("http://%s:%d", lanIP, *port)
	apistudio.RegisterSelfListenAddr(localURL)
	apistudio.RegisterSelfListenAddr(lanURL)
	browser.RegisterSelfListenAddr(localURL)
	browser.RegisterSelfListenAddr(lanURL)
	browserMgr.SetSelfListenAddr(localURL)

	srv := server.New(server.Dependencies{
		Version:      version,
		DataDir:      dataDir,
		Port:         *port,
		LocalURL:     localURL,
		LANURL:       lanURL,
		Auth:         auth,
		Store:        store,
		Bus:          eventBus,
		Registry:     registry,
		Runner:       wsRunner,
		Pipeline:     pipeEngine,
		Autopilot:    autopilotEngine,
		SelfDev:      selfdevMgr,
		Tracker:      tracker,
		Guardian:     guardian,
		Releases:     relService,
		Kubernetes:   k8sService,
		SSH:          sshStore,
		Environments: envStore,
		Memory:       memStore,
		Tasks:        taskStore,
		Handoff:      handoffStore,
		Scheduler:    schedEngine,
		Browser:      browserMgr,
		DevStack:     devstackMgr,
		GraphEngine:  graphEngine,
		Forge:        forgeService,
		Updater:      selfUpdater,
	})

	httpServer := &http.Server{
		Addr:              fmt.Sprintf("%s:%d", *host, *port),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20, // 1 MiB
	}

	// Only write/own PID metadata if no other live background daemon currently owns it.
	ownPID := false
	existingStatus := daemon.GetStatus(dataDir, *port)
	if !existingStatus.BackgroundRunning || existingStatus.PID == os.Getpid() {
		if existingStatus.BackgroundRunning && existingStatus.PID == os.Getpid() {
			_ = daemon.WriteDaemonPID(dataDir, os.Getpid(), *host, *port)
		} else {
			_ = daemon.WriteForegroundPID(dataDir, os.Getpid(), *host, *port)
		}
		ownPID = true
	}
	if ownPID {
		defer daemon.ClearPID(dataDir, os.Getpid())
	}

	printStartupBanner(localURL, lanURL, *host, auth, discovered)

	// Start periodic live metrics broadcast, scheduled automations, and live Code Graph watcher
	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	go server.StartMetricsLoop(bgCtx, wsRunner, eventBus, 5*time.Second)
	schedEngine.Start(bgCtx)
	graphEngine.StartWatcher(bgCtx, 6*time.Second)
	go graphEngine.PreWarmWorkspaces(bgCtx)
	graphEngine.StartBackgroundIntelLoop(bgCtx, 60*time.Second)

	// Launch frameless desktop app window unless --headless (after TCP listener is ready)
	if !*headless {
		go func() {
			targetAddr := fmt.Sprintf("127.0.0.1:%d", *port)
			deadline := time.Now().Add(3 * time.Second)
			for time.Now().Before(deadline) {
				conn, dialErr := net.DialTimeout("tcp", targetAddr, 150*time.Millisecond)
				if dialErr == nil {
					_ = conn.Close()
					break
				}
				time.Sleep(100 * time.Millisecond)
			}
			mode := server.OpenAppWindow(localURL)
			log.Printf("[zenit-ops] Desktop-UI gestartet (%s)", mode)
		}()
	}

	// Graceful shutdown on SIGINT / SIGTERM
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	serverErrCh := make(chan error, 1)
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErrCh <- err
		}
	}()

	select {
	case err := <-serverErrCh:
		log.Printf("[zenit-ops] Server-Fehler: %v", err)
	case <-sigCh:
		log.Println("[zenit-ops] Beende Server, aktive Pipelines und laufende Agent-Prozesse...")
	}
	bgCancel()
	if aborted := pipeEngine.AbortAllActive(); aborted > 0 {
		log.Printf("[zenit-ops] %d aktive Pipeline(s) sauber angehalten und gespeichert.", aborted)
	}
	for _, ws := range store.ListWorkspaces() {
		wsRunner.StopWorkspace(ws.ID, true)
		selfdevMgr.CancelWorkspace(ws.ID)
	}
	selfdevMgr.CancelWorkspace("local")
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer shutCancel()
	if err := httpServer.Shutdown(shutCtx); err != nil {
		_ = httpServer.Close()
	}
	// Run snapshots are written asynchronously; transitions from stopping workers must reach disk.
	pipeEngine.FlushPersistence()
}

// isLoopbackHost reports whether the --host bind address only listens on loopback.
func isLoopbackHost(host string) bool {
	h := strings.Trim(strings.TrimSpace(host), "[]")
	if strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func printStartupBanner(localURL, lanURL, bindHost string, auth *server.Authenticator, discovered []providers.ProviderStatus) {
	var foundNames []string
	for _, p := range discovered {
		if p.Found {
			foundNames = append(foundNames, fmt.Sprintf("%s (%s)", p.Name, p.Binary))
		}
	}
	provLine := "keine CLI-Agenten im PATH gefunden (Custom CLI jederzeit konfigurierbar)"
	if len(foundNames) > 0 {
		provLine = strings.Join(foundNames, ", ")
	}

	fmt.Println("================================================================")
	fmt.Printf("  Zenit Ops v%s — DevOps & AI Workstation\n", version)
	fmt.Println("================================================================")
	fmt.Printf("  Lokal (direkt): %s  (kein Zugangscode nötig)\n", localURL)
	if isLoopbackHost(bindHost) {
		fmt.Println("  LAN-Netzwerk:   deaktiviert (--host bindet nur Loopback)")
	} else {
		fmt.Printf("  LAN-Netzwerk:   %s  (Zugangscode erforderlich)\n", lanURL)
		fmt.Printf("  LAN-Code:       %s\n", auth.Token())
	}
	if auth.TokenPath() != "" {
		fmt.Printf("  Token-Datei:    %s\n", auth.TokenPath())
	} else {
		fmt.Println("  Token-Quelle:   ZENIT_OPS_TOKEN (Umgebungsvariable)")
	}
	fmt.Printf("  CLI-Provider:   %s\n", provLine)
	fmt.Println("================================================================")
}

func dispatchMainSubcommand(args []string, dataDir string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	switch strings.TrimSpace(args[0]) {
	case "daemon":
		if len(args) < 2 {
			return false, 0
		}
		switch strings.TrimSpace(args[1]) {
		case "start", "stop", "restart":
			return true, runDaemonLifecycleCommand(strings.TrimSpace(args[1]), args[2:], dataDir)
		default:
			return false, 0
		}
	case "open":
		return true, runOpenCommand(args[1:], dataDir)
	default:
		return false, 0
	}
}

func runDaemonLifecycleCommand(action string, args []string, dataDir string) int {
	if strings.TrimSpace(dataDir) == "" {
		var err error
		dataDir, err = config.DefaultDataDir()
		if err != nil {
			fmt.Fprintf(os.Stderr, "Fehler beim Auflösen des Datenverzeichnisses: %v\n", err)
			return 1
		}
	}

	defaultHost := "0.0.0.0"
	defaultPort := 3333
	if meta, err := daemon.ReadMetadata(dataDir); err == nil {
		if strings.TrimSpace(meta.Host) != "" {
			defaultHost = strings.TrimSpace(meta.Host)
		}
		if meta.Port > 0 {
			defaultPort = meta.Port
		}
	}

	fs := flag.NewFlagSet("daemon "+action, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	hostFlag := fs.String("host", defaultHost, "HTTP listen bind address")
	portFlag := fs.Int("port", defaultPort, "HTTP listen port")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "Fehler: unerwartetes Argument für 'daemon %s': %s\n", action, fs.Arg(0))
		return 2
	}

	switch action {
	case "stop":
		pid, err := daemon.StopBackground(dataDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Stoppen fehlgeschlagen: %v\n", err)
			return 1
		}
		fmt.Printf("Zenit Ops Daemon (PID %d) gestoppt.\n", pid)
		return 0

	case "start":
		pid, logPath, err := daemon.StartBackground(dataDir, "", *hostFlag, *portFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Hintergrund-Start fehlgeschlagen: %v\n", err)
			return 1
		}
		fmt.Printf("Zenit Ops läuft jetzt im Hintergrund (PID %d).\n", pid)
		fmt.Printf("Local URL (ohne Code): http://127.0.0.1:%d\n", *portFlag)
		fmt.Printf("LAN URL (mit Code):    http://%s:%d\n", server.DetectLANIP(), *portFlag)
		fmt.Printf("Log-Datei:             %s\n", logPath)
		return 0

	case "restart":
		st := daemon.GetStatus(dataDir, *portFlag)
		if st.Running {
			pid, err := daemon.StopBackground(dataDir)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Stoppen beim Neustart fehlgeschlagen: %v\n", err)
				return 1
			}
			fmt.Printf("Zenit Ops Daemon (PID %d) gestoppt.\n", pid)
		}
		pid, logPath, err := daemon.StartBackground(dataDir, "", *hostFlag, *portFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Neustart fehlgeschlagen: %v\n", err)
			return 1
		}
		fmt.Printf("Zenit Ops Daemon neu gestartet (PID %d).\n", pid)
		fmt.Printf("Local URL (ohne Code): http://127.0.0.1:%d\n", *portFlag)
		fmt.Printf("LAN URL (mit Code):    http://%s:%d\n", server.DetectLANIP(), *portFlag)
		fmt.Printf("Log-Datei:             %s\n", logPath)
		return 0
	default:
		return 2
	}
}

func runOpenCommand(args []string, dataDir string) int {
	fs := flag.NewFlagSet("open", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	portFlag := fs.Int("port", 0, "Daemon port override")
	urlFlag := fs.String("url", "", "Explicit target URL")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(os.Stderr, "Fehler: unerwartetes Argument für 'open': %s\n", fs.Arg(0))
		return 2
	}

	targetURL := strings.TrimSpace(*urlFlag)
	if targetURL == "" {
		if *portFlag > 0 {
			targetURL = fmt.Sprintf("http://127.0.0.1:%d", *portFlag)
		} else {
			targetURL = cli.DiscoverDaemonURL(dataDir)
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	_, healthErr := cli.NewDaemonClientWithURL(targetURL, dataDir).Health(ctx)
	cancel()
	if healthErr != nil {
		fmt.Fprintf(os.Stderr, "Hinweis: Zenit Ops Daemon unter %s antwortet derzeit nicht (Start mit: zenit-ops daemon start).\n", targetURL)
	}

	mode := server.OpenAppWindow(targetURL)
	fmt.Printf("Öffne Zenit Ops UI: %s (%s)\n", targetURL, mode)
	return 0
}

// latestAutoDeployableRun picks the newest DONE run (runs are newest first) for a scheduled deploy.
// An UNVERIFIED newest run is refused rather than skipped: falling back to an older run would
// deploy stale code; only a manual deploy may pick an unverified run.
func latestAutoDeployableRun(runs []*pipeline.PipelineRun, wsName string) (string, error) {
	for _, r := range runs {
		if r == nil || r.Status != pipeline.RunDone {
			continue
		}
		if r.Synthesis != nil && r.Synthesis.VerifierVerdict == pipeline.VerifierVerdictUnverified {
			return "", fmt.Errorf("neuester abgeschlossener Pipeline-Lauf %s für Workspace %s ist nicht verifiziert (UNVERIFIED) — nur manueller Deploy möglich", r.ID, wsName)
		}
		return r.ID, nil
	}
	return "", fmt.Errorf("kein abgeschlossener Pipeline-Lauf (DONE) für Workspace %s vorhanden", wsName)
}

// taskStatusForJob maps a terminal runner job status to the status of the task that launched it.
func taskStatusForJob(status string) (tasks.Status, bool) {
	switch runner.JobStatus(status) {
	case runner.JobCompleted:
		return tasks.StatusReview, true
	case runner.JobFailed, runner.JobCanceled:
		return tasks.StatusBacklog, true
	}
	return "", false
}
