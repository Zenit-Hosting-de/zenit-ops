package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/apistudio"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/cli"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/k8s"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/releases"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/scheduler"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/server"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/updater"
)

var version = "0.1.0"

func main() {
	if len(os.Args) > 1 {
		if dataDir, err := config.DefaultDataDir(); err == nil {
			if handled, code := cli.Run(os.Args[1:], os.Stdout, os.Stderr, version, dataDir); handled {
				os.Exit(code)
			}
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
	flag.Parse()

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
		fmt.Printf("Daemon läuft:      %v (PID: %d)\n", st.Running, st.PID)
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
		scheduler.DefaultExecutor(store, wsRunner, handoffStore, tracker),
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

	wsRunner.SetSSHStore(sshStore)
	wsRunner.SetMemoryStore(memStore)
	wsRunner.SetHandoffStore(handoffStore)
	pipeEngine.SetSSHStore(sshStore)
	pipeEngine.SetMemoryStore(memStore)
	pipeEngine.SetPRCreator(pipeline.NewForgePRCreator(forgeService))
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
		Version:     version,
		DataDir:     dataDir,
		Port:        *port,
		LocalURL:    localURL,
		LANURL:      lanURL,
		Auth:        auth,
		Store:       store,
		Bus:         eventBus,
		Registry:    registry,
		Runner:      wsRunner,
		Pipeline:    pipeEngine,
		Tracker:     tracker,
		Guardian:    guardian,
		Releases:    relService,
		Kubernetes:  k8sService,
		SSH:         sshStore,
		Memory:      memStore,
		Tasks:       taskStore,
		Handoff:     handoffStore,
		Scheduler:   schedEngine,
		Browser:     browserMgr,
		DevStack:    devstackMgr,
		GraphEngine: graphEngine,
		Forge:       forgeService,
		Updater:     selfUpdater,
	})

	httpServer := &http.Server{
		Addr:              fmt.Sprintf("%s:%d", *host, *port),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20, // 1 MiB
	}

	_ = daemon.WritePID(dataDir, os.Getpid())
	defer daemon.ClearPID(dataDir, os.Getpid())

	printStartupBanner(localURL, lanURL, auth, discovered)

	// Start periodic live metrics broadcast, scheduled automations, and live Code Graph watcher
	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	go server.StartMetricsLoop(bgCtx, wsRunner, eventBus, 5*time.Second)
	schedEngine.Start(bgCtx)
	graphEngine.StartWatcher(bgCtx, 6*time.Second)
	go graphEngine.PreWarmWorkspaces(bgCtx)
	graphEngine.StartBackgroundIntelLoop(bgCtx, 60*time.Second)

	// Launch frameless desktop app window unless --headless
	if !*headless {
		go func() {
			time.Sleep(450 * time.Millisecond)
			mode := server.OpenAppWindow(localURL)
			log.Printf("[zenit-ops] Desktop-UI gestartet (%s)", mode)
		}()
	}

	// Graceful shutdown on SIGINT / SIGTERM
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	<-sigCh
	log.Println("[zenit-ops] Beende Server und laufende Agent-Prozesse...")
	bgCancel()
	for _, ws := range store.ListWorkspaces() {
		wsRunner.StopWorkspace(ws.ID, true)
	}
	shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutCancel()
	_ = httpServer.Shutdown(shutCtx)
}

func printStartupBanner(localURL, lanURL string, auth *server.Authenticator, discovered []providers.ProviderStatus) {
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
	fmt.Printf("  LAN-Netzwerk:   %s  (Zugangscode erforderlich)\n", lanURL)
	fmt.Printf("  LAN-Code:       %s\n", auth.Token())
	if auth.TokenPath() != "" {
		fmt.Printf("  Token-Datei:    %s\n", auth.TokenPath())
	} else {
		fmt.Println("  Token-Quelle:   ZENIT_OPS_TOKEN (Umgebungsvariable)")
	}
	fmt.Printf("  CLI-Provider:   %s\n", provLine)
	fmt.Println("================================================================")
}
