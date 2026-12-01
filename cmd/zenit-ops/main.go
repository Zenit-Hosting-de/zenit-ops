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

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/k8s"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/releases"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/server"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/sshclient"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/updater"
)

var version = "0.1.0"

func main() {
	port := flag.Int("port", 3333, "HTTP listen port")
	host := flag.String("host", "0.0.0.0", "HTTP listen bind address")
	headless := flag.Bool("headless", false, "Do not open desktop app window automatically")
	showVersion := flag.Bool("version", false, "Print version and exit")
	checkUpdate := flag.Bool("check-update", false, "Check GitHub Releases for a newer version and exit")
	applyUpdate := flag.Bool("update", false, "Download and install the latest GitHub Release (SHA256 verified) and exit")
	flag.Parse()

	updater.CleanupOldBinary()

	if *showVersion {
		fmt.Printf("zenit-ops %s\n", version)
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

	dataDir, err := config.DefaultDataDir()
	if err != nil {
		log.Fatalf("resolve data dir: %v", err)
	}

	store, err := config.NewStore(dataDir)
	if err != nil {
		log.Fatalf("init config store: %v", err)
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

	lanIP := server.DetectLANIP()
	localURL := fmt.Sprintf("http://127.0.0.1:%d", *port)
	lanURL := fmt.Sprintf("http://%s:%d", lanIP, *port)

	srv := server.New(server.Dependencies{
		Version:    version,
		Port:       *port,
		LocalURL:   localURL,
		LANURL:     lanURL,
		Auth:       auth,
		Store:      store,
		Bus:        eventBus,
		Registry:   registry,
		Runner:     wsRunner,
		Pipeline:   pipeEngine,
		Tracker:    tracker,
		Guardian:   guardian,
		Releases:   relService,
		Kubernetes: k8sService,
		SSH:        sshStore,
		Updater:    selfUpdater,
	})

	httpServer := &http.Server{
		Addr:              fmt.Sprintf("%s:%d", *host, *port),
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	printStartupBanner(localURL, lanURL, auth, discovered)

	// Start periodic live metrics broadcast
	bgCtx, bgCancel := context.WithCancel(context.Background())
	defer bgCancel()
	go server.StartMetricsLoop(bgCtx, wsRunner, eventBus, 5*time.Second)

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
	fmt.Printf("  Local URL:     %s\n", localURL)
	fmt.Printf("  LAN URL:       %s\n", lanURL)
	fmt.Printf("  Zugangscode:   %s\n", auth.Token())
	if auth.TokenPath() != "" {
		fmt.Printf("  Token-Datei:   %s\n", auth.TokenPath())
	} else {
		fmt.Println("  Token-Quelle:  ZENIT_OPS_TOKEN (Umgebungsvariable)")
	}
	fmt.Printf("  CLI-Provider:  %s\n", provLine)
	fmt.Println("================================================================")
}
