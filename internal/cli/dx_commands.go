package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
)

func runVersion(args []string, stdout, stderr io.Writer, version string) int {
	asJSON := false
	for _, arg := range args {
		switch arg {
		case "--json":
			asJSON = true
		case "--help", "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops version [--json]")
			return 0
		default:
			fmt.Fprintf(stderr, "Fehler: unbekanntes Argument für version: %s\n", arg)
			return 2
		}
	}
	ver := displayVersion(version)
	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]string{"name": "zenit-ops", "version": ver})
		return 0
	}
	fmt.Fprintf(stdout, "zenit-ops %s\n", ver)
	return 0
}

// WorkspaceStatusSummary describes one registered workspace in `zenit-ops status`.
type WorkspaceStatusSummary struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Group         string `json:"group,omitempty"`
	Path          string `json:"path"`
	PathExists    bool   `json:"pathExists"`
	LayerCount    int    `json:"layerCount"`
	IsSteuererHub bool   `json:"isSteuererHub"`
	MissingLayers int    `json:"missingLayers,omitempty"`
	HasHarness    bool   `json:"hasHarness"`
}

// ActivePipelineSummary describes a live active pipeline run in `zenit-ops status`.
type ActivePipelineSummary struct {
	WorkspaceID   string `json:"workspaceId"`
	WorkspaceName string `json:"workspaceName,omitempty"`
	RunID         string `json:"runId"`
	Status        string `json:"status"`
	Ticket        string `json:"ticket"`
}

// TelemetryStatusSummary captures daily/weekly token & cost metrics in `zenit-ops status`.
type TelemetryStatusSummary struct {
	TodayTokens   int64   `json:"todayTokens"`
	TodayCostUSD  float64 `json:"todayCostUsd"`
	WeeklyTokens  int64   `json:"weeklyTokens"`
	WeeklyCostUSD float64 `json:"weeklyCostUsd"`
}

// StatusOverview is the structured output of `zenit-ops status`.
type StatusOverview struct {
	Version         string                   `json:"version"`
	DataDir         string                   `json:"dataDir"`
	Daemon          daemon.Status            `json:"daemon"`
	DaemonURL       string                   `json:"daemonUrl"`
	DaemonReachable bool                     `json:"daemonReachable"`
	DaemonVersion   string                   `json:"daemonVersion,omitempty"`
	WorkspacesCount int                      `json:"workspacesCount"`
	Workspaces      []WorkspaceStatusSummary `json:"workspaces"`
	ActivePipelines []ActivePipelineSummary  `json:"activePipelines"`
	Telemetry       *TelemetryStatusSummary  `json:"telemetry,omitempty"`
}

func runStatus(args []string, stdout, stderr io.Writer, version, dataDir string) int {
	asJSON := false
	port := 0
	customURL := ""

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			asJSON = true
		case arg == "--port" || arg == "-port":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --port benötigt eine Portnummer.")
				return 2
			}
			i++
			p, err := strconv.Atoi(args[i])
			if err != nil || p <= 0 || p > 65535 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Port %q.\n", args[i])
				return 2
			}
			port = p
		case strings.HasPrefix(arg, "--port="):
			raw := strings.TrimPrefix(arg, "--port=")
			p, err := strconv.Atoi(raw)
			if err != nil || p <= 0 || p > 65535 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Port %q.\n", raw)
				return 2
			}
			port = p
		case arg == "--url":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --url benötigt eine URL.")
				return 2
			}
			i++
			customURL = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--url="):
			customURL = strings.TrimSpace(strings.TrimPrefix(arg, "--url="))
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops status [--json] [--port <port>] [--url <url>]")
			return 0
		default:
			fmt.Fprintf(stderr, "Fehler: unbekanntes Argument für status: %s\n", arg)
			return 2
		}
	}

	resolvedDataDir := resolveDataDir(dataDir)
	effectivePort := port
	if effectivePort <= 0 {
		effectivePort = DiscoverDaemonPort(resolvedDataDir)
	}
	daemonURL := customURL
	if daemonURL == "" {
		if port > 0 {
			daemonURL = fmt.Sprintf("http://127.0.0.1:%d", port)
		} else {
			daemonURL = DiscoverDaemonURL(resolvedDataDir)
		}
	}

	st := daemon.GetStatus(resolvedDataDir, effectivePort)
	client := NewDaemonClientWithURL(daemonURL, resolvedDataDir)

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	overview := StatusOverview{
		Version:         displayVersion(version),
		DataDir:         resolvedDataDir,
		Daemon:          st,
		DaemonURL:       client.BaseURL,
		Workspaces:      []WorkspaceStatusSummary{},
		ActivePipelines: []ActivePipelineSummary{},
	}

	if health, err := client.Health(ctx); err == nil {
		overview.DaemonReachable = true
		overview.DaemonVersion = health.Version
	}

	// Load workspaces without creating config.json as a side effect.
	var workspaces []config.Workspace
	if _, err := os.Stat(filepath.Join(resolvedDataDir, "config.json")); err == nil {
		if store, err := config.NewStore(resolvedDataDir); err == nil {
			workspaces = store.ListWorkspaces()
		}
	}
	overview.WorkspacesCount = len(workspaces)

	for _, ws := range workspaces {
		wsExists := isDirPath(ws.Path)
		isHub := false
		missingLayers := 0
		for _, l := range ws.Layers {
			if strings.EqualFold(strings.TrimSpace(l.ID), "steuerer") || isQuickstartHubRole(l.Role) {
				isHub = true
			}
			lp := config.ResolveLayerPath(ws.Path, l.Path, l.Role)
			if !isDirPath(lp) {
				missingLayers++
			}
		}
		overview.Workspaces = append(overview.Workspaces, WorkspaceStatusSummary{
			ID:            ws.ID,
			Name:          ws.Name,
			Group:         ws.Group,
			Path:          ws.Path,
			PathExists:    wsExists,
			LayerCount:    len(ws.Layers),
			IsSteuererHub: isHub,
			MissingLayers: missingLayers,
			HasHarness:    ws.HasHarness || ws.HasAgentDir,
		})
	}

	if overview.DaemonReachable {
		if tel, err := client.TelemetrySummary(ctx); err == nil && tel != nil {
			overview.Telemetry = &TelemetryStatusSummary{
				TodayTokens:   tel.TodayTokens,
				TodayCostUSD:  tel.TodayCostUSD,
				WeeklyTokens:  tel.WeeklyTokens,
				WeeklyCostUSD: tel.WeeklyCostUSD,
			}
		}
		for _, ws := range workspaces {
			runs, err := client.ListPipelineRuns(ctx, ws.ID)
			if err != nil {
				continue
			}
			for _, r := range runs {
				if isActivePipelineStatus(r.Status) {
					overview.ActivePipelines = append(overview.ActivePipelines, ActivePipelineSummary{
						WorkspaceID:   ws.ID,
						WorkspaceName: ws.Name,
						RunID:         r.ID,
						Status:        string(r.Status),
						Ticket:        truncateSingleLine(r.Ticket, 72),
					})
				}
			}
		}
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(overview); err != nil {
			fmt.Fprintf(stderr, "Fehler beim Schreiben der JSON-Ausgabe: %v\n", err)
			return 1
		}
		return 0
	}

	useColor := supportsColor(stdout)
	fmt.Fprintf(stdout, "%s\n", colorize(useColor, ansiBold, fmt.Sprintf("Zenit Ops Status (v%s)", overview.Version)))
	fmt.Fprintln(stdout, "================================================================")

	fmt.Fprintf(stdout, "\n%s:\n", colorize(useColor, ansiBold, "Daemon"))
	if overview.Daemon.Running {
		reachText := colorize(useColor, ansiYellow, "nicht erreichbar")
		if overview.DaemonReachable {
			reachText = colorize(useColor, ansiGreen, "erreichbar")
		}
		fmt.Fprintf(stdout, "  Status:      %s (PID %d · Modus: %s · %s)\n",
			colorize(useColor, ansiGreen, "läuft"), overview.Daemon.PID, overview.Daemon.Mode, reachText)
		fmt.Fprintf(stdout, "  URL:         %s\n", overview.DaemonURL)
	} else if overview.DaemonReachable {
		fmt.Fprintf(stdout, "  Status:      %s (%s)\n", colorize(useColor, ansiGreen, "erreichbar"), overview.DaemonURL)
	} else {
		fmt.Fprintf(stdout, "  Status:      %s (Start mit: zenit-ops daemon start)\n", colorize(useColor, ansiYellow, "gestoppt"))
		fmt.Fprintf(stdout, "  URL:         %s\n", overview.DaemonURL)
	}
	fmt.Fprintf(stdout, "  DataDir:     %s\n", overview.DataDir)

	fmt.Fprintf(stdout, "\n%s (%d):\n", colorize(useColor, ansiBold, "Workspaces"), overview.WorkspacesCount)
	if len(overview.Workspaces) == 0 {
		fmt.Fprintln(stdout, "  Keine Workspaces registriert (Start mit: zenit-ops quickstart)")
	} else {
		for _, ws := range overview.Workspaces {
			pathBadge := colorize(useColor, ansiGreen, "[OK]")
			if !ws.PathExists || ws.MissingLayers > 0 {
				pathBadge = colorize(useColor, ansiRed, "[PFAD FEHLT]")
			}
			topo := "Single-Repo"
			if ws.IsSteuererHub {
				topo = fmt.Sprintf("Steuerer-Hub · %d Layer", ws.LayerCount)
			} else if ws.LayerCount > 0 {
				topo = fmt.Sprintf("Multi-Repo · %d Layer", ws.LayerCount)
			}
			fmt.Fprintf(stdout, "  %s %-22s %-24s %s\n", pathBadge, ws.Name, "["+topo+"]", ws.Path)
		}
	}

	if overview.DaemonReachable {
		fmt.Fprintf(stdout, "\n%s (%d):\n", colorize(useColor, ansiBold, "Aktive Pipelines"), len(overview.ActivePipelines))
		if len(overview.ActivePipelines) == 0 {
			fmt.Fprintln(stdout, "  Keine aktiven Pipelines")
		} else {
			for _, p := range overview.ActivePipelines {
				fmt.Fprintf(stdout, "  [%s] %s (%s) — %s\n", p.Status, p.RunID, p.WorkspaceName, p.Ticket)
			}
		}

		if overview.Telemetry != nil {
			fmt.Fprintf(stdout, "\n%s:\n", colorize(useColor, ansiBold, "Token- & Kostenübersicht"))
			fmt.Fprintf(stdout, "  Heute:       %s Tokens ($%.4f)\n",
				formatCompactTokens(overview.Telemetry.TodayTokens), overview.Telemetry.TodayCostUSD)
			fmt.Fprintf(stdout, "  Woche (7T):  %s Tokens ($%.4f)\n",
				formatCompactTokens(overview.Telemetry.WeeklyTokens), overview.Telemetry.WeeklyCostUSD)
		}
	}

	return 0
}

func isActivePipelineStatus(st pipeline.RunStatus) bool {
	switch st {
	case pipeline.RunRunning, pipeline.RunAwaitingApproval, pipeline.RunBlocked:
		return true
	default:
		return false
	}
}

func runDaemonSubcommand(args []string, stdout, stderr io.Writer, dataDir string) (bool, int) {
	action := "status"
	rest := args
	if len(args) > 0 {
		first := strings.TrimSpace(args[0])
		switch first {
		case "start", "stop", "restart":
			// Handled in cmd/zenit-ops/main.go using existing daemon helpers & LAN IP banner.
			return false, 0
		case "status", "logs", "help", "--help", "-h":
			action = first
			rest = args[1:]
		default:
			if strings.HasPrefix(first, "-") {
				action = "status"
				rest = args
			} else {
				fmt.Fprintf(stderr, "Fehler: unbekannter daemon-Unterbefehl %q (verfügbar: start, stop, restart, status, logs).\n", first)
				return true, 2
			}
		}
	}

	resolvedDataDir := resolveDataDir(dataDir)
	switch action {
	case "help", "--help", "-h":
		fmt.Fprintln(stdout, `Verwendung: zenit-ops daemon <start|stop|restart|status|logs> [optionen]

Unterbefehle:
  start   [--host <addr>] [--port <port>]  Startet den Hintergrund-Daemon
  stop                                     Beendet den laufenden Hintergrund-Daemon
  restart [--host <addr>] [--port <port>]  Startet den Hintergrund-Daemon neu
  status  [--port <port>] [--json]         Zeigt Daemon-, URL- & Autostart-Status
  logs    [--tail <n>]                     Zeigt die letzten Zeilen aus daemon.log`)
		return true, 0

	case "logs":
		tail := 100
		for i := 0; i < len(rest); i++ {
			arg := rest[i]
			switch {
			case arg == "--tail" || arg == "-n":
				if i+1 >= len(rest) {
					fmt.Fprintln(stderr, "Fehler: --tail benötigt eine Zeilenzahl.")
					return true, 2
				}
				i++
				n, err := strconv.Atoi(rest[i])
				if err != nil || n <= 0 {
					fmt.Fprintf(stderr, "Fehler: ungültige Zeilenzahl %q.\n", rest[i])
					return true, 2
				}
				tail = n
			case strings.HasPrefix(arg, "--tail="):
				raw := strings.TrimPrefix(arg, "--tail=")
				n, err := strconv.Atoi(raw)
				if err != nil || n <= 0 {
					fmt.Fprintf(stderr, "Fehler: ungültige Zeilenzahl %q.\n", raw)
					return true, 2
				}
				tail = n
			case arg == "--help" || arg == "-h":
				fmt.Fprintln(stdout, "Verwendung: zenit-ops daemon logs [--tail <zeilen>]")
				return true, 0
			default:
				fmt.Fprintf(stderr, "Fehler: unbekanntes Argument für daemon logs: %s\n", arg)
				return true, 2
			}
		}
		logs, err := daemon.ReadDaemonLogs(resolvedDataDir, tail)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler beim Lesen der Daemon-Logs: %v\n", err)
			return true, 1
		}
		if strings.TrimSpace(logs) == "" {
			fmt.Fprintf(stdout, "Keine Daemon-Logs vorhanden (%s).\n", daemon.LogFilePath(resolvedDataDir))
			return true, 0
		}
		fmt.Fprint(stdout, logs)
		return true, 0

	default: // status
		asJSON := false
		port := 0
		for i := 0; i < len(rest); i++ {
			arg := rest[i]
			switch {
			case arg == "--json":
				asJSON = true
			case arg == "--port" || arg == "-port":
				if i+1 >= len(rest) {
					fmt.Fprintln(stderr, "Fehler: --port benötigt eine Portnummer.")
					return true, 2
				}
				i++
				p, err := strconv.Atoi(rest[i])
				if err != nil || p <= 0 || p > 65535 {
					fmt.Fprintf(stderr, "Fehler: ungültiger Port %q.\n", rest[i])
					return true, 2
				}
				port = p
			case strings.HasPrefix(arg, "--port="):
				raw := strings.TrimPrefix(arg, "--port=")
				p, err := strconv.Atoi(raw)
				if err != nil || p <= 0 || p > 65535 {
					fmt.Fprintf(stderr, "Fehler: ungültiger Port %q.\n", raw)
					return true, 2
				}
				port = p
			case arg == "--help" || arg == "-h":
				fmt.Fprintln(stdout, "Verwendung: zenit-ops daemon status [--port <port>] [--json]")
				return true, 0
			default:
				fmt.Fprintf(stderr, "Fehler: unbekanntes Argument für daemon status: %s\n", arg)
				return true, 2
			}
		}
		if port <= 0 {
			port = DiscoverDaemonPort(resolvedDataDir)
		}
		st := daemon.GetStatus(resolvedDataDir, port)
		urlStr := DiscoverDaemonURL(resolvedDataDir)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, healthErr := NewDaemonClientWithURL(urlStr, resolvedDataDir).Health(ctx)
		cancel()
		reachable := healthErr == nil

		if asJSON {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(map[string]any{
				"status":    st,
				"url":       urlStr,
				"reachable": reachable,
			})
			return true, 0
		}

		fmt.Fprintf(stdout, "Daemon läuft:      %v (Modus: %s, PID: %d, Erreichbar: %v)\n", st.Running, st.Mode, st.PID, reachable)
		fmt.Fprintf(stdout, "URL:               %s\n", urlStr)
		fmt.Fprintf(stdout, "Daemon-Log:        %s\n", st.LogPath)
		fmt.Fprintf(stdout, "Autostart aktiv:   %v (%s)\n", st.AutostartEnabled, st.AutostartMethod)
		fmt.Fprintf(stdout, "Autostart-Datei:   %s\n", st.AutostartPath)
		return true, 0
	}
}
