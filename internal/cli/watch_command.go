package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
)

func runWatch(args []string, stdout, stderr io.Writer, dataDir string) int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runWatchWithContext(ctx, args, stdout, stderr, dataDir)
}

func runWatchWithContext(ctx context.Context, args []string, stdout, stderr io.Writer, dataDir string) int {
	var wsID, runID, layerID, typesCSV, excludeCSV, agentName, customURL string
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--workspace" || arg == "-w":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --workspace benötigt eine Workspace-ID.")
				return 2
			}
			i++
			wsID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--workspace="):
			wsID = strings.TrimSpace(strings.TrimPrefix(arg, "--workspace="))
		case arg == "--run":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --run benötigt eine Run-ID.")
				return 2
			}
			i++
			runID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--run="):
			runID = strings.TrimSpace(strings.TrimPrefix(arg, "--run="))
		case arg == "--layer":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --layer benötigt eine Layer-ID.")
				return 2
			}
			i++
			layerID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--layer="):
			layerID = strings.TrimSpace(strings.TrimPrefix(arg, "--layer="))
		case arg == "--types":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --types benötigt eine kommagetrennte Liste (z. B. task,chat,error).")
				return 2
			}
			i++
			typesCSV = args[i]
		case strings.HasPrefix(arg, "--types="):
			typesCSV = strings.TrimPrefix(arg, "--types=")
		case arg == "--exclude":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --exclude benötigt eine kommagetrennte Liste.")
				return 2
			}
			i++
			excludeCSV = args[i]
		case strings.HasPrefix(arg, "--exclude="):
			excludeCSV = strings.TrimPrefix(arg, "--exclude=")
		case arg == "--agent":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --agent benötigt einen Agent-Namen.")
				return 2
			}
			i++
			agentName = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--agent="):
			agentName = strings.TrimSpace(strings.TrimPrefix(arg, "--agent="))
		case arg == "--url":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --url benötigt eine Daemon-URL.")
				return 2
			}
			i++
			customURL = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--url="):
			customURL = strings.TrimSpace(strings.TrimPrefix(arg, "--url="))
		case arg == "--json":
			asJSON = true
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops watch [--workspace <id>] [--run <id>] [--layer <id>] [--types <csv>] [--exclude <csv>] [--agent <name>] [--url <url>] [--json]")
			return 0
		default:
			fmt.Fprintf(stderr, "Fehler: unbekanntes Argument für watch: %s\n", arg)
			return 2
		}
	}

	resolvedDataDir := resolveDataDir(dataDir)
	client := NewDaemonClientWithURL(customURL, resolvedDataDir)

	filter := bus.EventFilter{
		WorkspaceID:  wsID,
		RunID:        runID,
		LayerID:      layerID,
		Types:        bus.ParseEventTypes(typesCSV),
		ExcludeTypes: bus.ParseEventTypes(excludeCSV),
		AgentName:    agentName,
	}

	useColor := supportsColor(stdout)
	err := client.StreamEvents(ctx, wsID, filter, func(ev bus.Event) error {
		if asJSON {
			raw, mErr := json.Marshal(ev)
			if mErr != nil {
				return nil
			}
			_, wErr := fmt.Fprintln(stdout, string(raw))
			return wErr
		}
		ts := ev.Timestamp.Local().Format("15:04:05")
		evType := strings.ToUpper(string(ev.Type))
		typeColor := ansiCyan
		switch ev.Type {
		case bus.EventError, bus.EventStderr:
			typeColor = ansiRed
		case bus.EventTask, bus.EventHandoff:
			typeColor = ansiGreen
		case bus.EventToolCall:
			typeColor = ansiYellow
		}
		meta := ev.WorkspaceID
		if ev.AgentName != "" {
			meta += " " + ev.AgentName
		}
		if ev.RunID != "" {
			meta += " (" + ev.RunID + ")"
		}
		_, wErr := fmt.Fprintf(stdout, "%s [%s] %s — %s\n",
			colorize(useColor, ansiDim, ts),
			colorize(useColor, typeColor, evType),
			meta,
			strings.TrimSpace(ev.Message),
		)
		return wErr
	})
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Verbinden zum Daemon Event-Stream (%s): %v\nHinweis: Starte den Daemon mit `zenit-ops daemon start`.\n", client.BaseURL, err)
		return 1
	}
	return 0
}

func formatCompactTokens(tokens int64) string {
	switch {
	case tokens >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(tokens)/1_000_000.0)
	case tokens >= 1_000:
		return fmt.Sprintf("%.1fk", float64(tokens)/1_000.0)
	default:
		return strconv.FormatInt(tokens, 10)
	}
}

func truncateSingleLine(s string, maxLen int) string {
	s = strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	runes := []rune(s)
	if len(runes) <= maxLen || maxLen <= 1 {
		return s
	}
	return string(runes[:maxLen-1]) + "…"
}
