package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envarch"
)

var (
	defaultInitAIClients = []string{"agents", "cursor"}
	validInitAIClients   = map[string]bool{
		"agents":      true,
		"cursor":      true,
		"vscode":      true,
		"project_mcp": true,
		"antigravity": true,
		"gemini_cli":  true,
		"codex":       true,
	}
	validInitAIClientsOrder = []string{
		"agents",
		"cursor",
		"vscode",
		"project_mcp",
		"antigravity",
		"gemini_cli",
		"codex",
	}
)

func runInitAI(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."
	pathSet := false
	var stacks []string
	var hint string
	var devURL string
	var clients []string
	clientsExplicit := false
	var explicitMCPs []string
	installHook := false
	dryRun := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--stack":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --stack benötigt eine kommagetrennte Liste (z. B. --stack angular,go,postgres).")
				return 2
			}
			i++
			stacks = append(stacks, splitCSVArg(args[i])...)
		case strings.HasPrefix(arg, "--stack="):
			stacks = append(stacks, splitCSVArg(strings.TrimPrefix(arg, "--stack="))...)
		case arg == "--hint":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --hint benötigt eine Projektbeschreibung.")
				return 2
			}
			i++
			hint = args[i]
		case strings.HasPrefix(arg, "--hint="):
			hint = strings.TrimPrefix(arg, "--hint=")
		case arg == "--dev-url":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --dev-url benötigt eine URL (z. B. http://127.0.0.1:4200).")
				return 2
			}
			i++
			devURL = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--dev-url="):
			devURL = strings.TrimSpace(strings.TrimPrefix(arg, "--dev-url="))
		case arg == "--clients":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "Fehler: --clients benötigt eine Liste (%s).\n", strings.Join(validInitAIClientsOrder, ", "))
				return 2
			}
			i++
			clientsExplicit = true
			clients = append(clients, splitCSVArg(args[i])...)
		case strings.HasPrefix(arg, "--clients="):
			clientsExplicit = true
			clients = append(clients, splitCSVArg(strings.TrimPrefix(arg, "--clients="))...)
		case arg == "--mcps":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --mcps benötigt eine kommagetrennte Liste von MCP-Server-IDs.")
				return 2
			}
			i++
			explicitMCPs = append(explicitMCPs, splitCSVArg(args[i])...)
		case strings.HasPrefix(arg, "--mcps="):
			explicitMCPs = append(explicitMCPs, splitCSVArg(strings.TrimPrefix(arg, "--mcps="))...)
		case arg == "--hook":
			installHook = true
		case strings.HasPrefix(arg, "--hook="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--hook="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --hook: %s\n", arg)
				return 2
			}
			installHook = v
		case arg == "--dry-run":
			dryRun = true
		case strings.HasPrefix(arg, "--dry-run="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--dry-run="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --dry-run: %s\n", arg)
				return 2
			}
			dryRun = v
		case arg == "--help" || arg == "-h":
			printInitAIUsage(stdout)
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für init-ai: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	if !clientsExplicit {
		clients = append([]string{}, defaultInitAIClients...)
	} else {
		clients = dedupeLowerStrings(clients)
		if len(clients) == 0 {
			fmt.Fprintf(stderr, "Fehler: --clients darf nicht leer sein (erlaubt: %s).\n", strings.Join(validInitAIClientsOrder, ", "))
			return 2
		}
	}
	for i, c := range clients {
		if c == "agent" {
			clients[i] = "agents"
			c = "agents"
		}
		if isProtectedClientName(c) {
			fmt.Fprintf(stderr, "Fehler: Ziel-Client %q ist gesperrt – geschützter Ziel-Client.\n", c)
			return 2
		}
		if !validInitAIClients[c] {
			fmt.Fprintf(stderr, "Fehler: unbekannter MCP-Client %q (erlaubt: %s).\n", c, strings.Join(validInitAIClientsOrder, ", "))
			return 2
		}
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	binaryPath := resolveCLIBinaryPath()
	explicitMCPs = dedupeLowerStrings(explicitMCPs)
	if len(explicitMCPs) > 0 {
		catalog := envarch.MCPCatalog(absPath, binaryPath)
		knownIDs := make(map[string]bool, len(catalog))
		validOrder := make([]string, 0, len(catalog))
		for _, spec := range catalog {
			knownIDs[spec.ID] = true
			validOrder = append(validOrder, spec.ID)
		}
		for _, id := range explicitMCPs {
			if !knownIDs[id] {
				fmt.Fprintf(stderr, "Fehler: unbekannter MCP-Server %q (verfügbar: %s).\n", id, strings.Join(validOrder, ", "))
				return 2
			}
		}
	}

	resolvedDataDir := resolveDataDir(dataDir)
	ws := resolveWorkspaceForInitAI(resolvedDataDir, absPath)

	beforeAudit := codegraph.AuditRepo(ws.ID, "", absPath)

	profile := envarch.DetectWorkspace(ws, envarch.AnalyzeRequest{
		ProjectHint:    strings.TrimSpace(hint),
		SelectedStacks: dedupeLowerStrings(stacks),
		DevServerURL:   devURL,
		BinaryPath:     binaryPath,
	})
	selectedMCPs := envarch.ResolveSelectedMCPs(profile, binaryPath, explicitMCPs, nil)

	contextFiles, createdCtx, updatedCtx, skippedCtx, err := envarch.WriteContextArtifacts(profile, selectedMCPs, dryRun)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Generieren der .agent/-Kontextartefakte: %v\n", err)
		return 1
	}

	mcpFiles, writtenClients, err := envarch.WriteMCPConfigs(absPath, "", clients, selectedMCPs, dryRun)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Generieren der MCP-Konfigurationen: %v\n", err)
		return 1
	}

	var optRes codegraph.RepoOptimizeResult
	if !dryRun {
		optRes, err = codegraph.OptimizeRepo(ws.ID, "", absPath, codegraph.OptimizeOptions{
			InstallGitHook: installHook,
			RebuildGraph:   true,
		})
		if err != nil {
			fmt.Fprintf(stderr, "Fehler bei der Code-Graph- & Repo-Optimierung: %v\n", err)
			return 1
		}
	}

	if dryRun {
		fmt.Fprintf(stdout, "Zenit Ops AI-Umgebung (Dry-Run Vorschau): %s\n", absPath)
	} else {
		fmt.Fprintf(stdout, "Zenit Ops AI-Umgebung initialisiert: %s\n", absPath)
	}
	fmt.Fprintln(stdout, "================================================================")

	fmt.Fprintf(stdout, "  Projekt-Typ:     %s\n", profile.ProjectType)
	if len(profile.Languages) > 0 {
		fmt.Fprintf(stdout, "  Sprachen:        %s\n", strings.Join(profile.Languages, ", "))
	}
	if len(profile.Frameworks) > 0 {
		fmt.Fprintf(stdout, "  Frameworks:      %s\n", strings.Join(profile.Frameworks, ", "))
	}
	if len(profile.Databases) > 0 {
		fmt.Fprintf(stdout, "  Datenbanken:     %s\n", strings.Join(profile.Databases, ", "))
	}
	if profile.DevServerURL != "" {
		fmt.Fprintf(stdout, "  Dev-Server URL:  %s\n", profile.DevServerURL)
	}

	fmt.Fprintf(stdout, "\nAusgewählte MCP-Server (%d):\n", len(selectedMCPs))
	for _, spec := range selectedMCPs {
		reason := strings.TrimSpace(spec.Reason)
		if reason == "" {
			reason = spec.Description
		}
		if len(spec.RequiredEnv) > 0 {
			fmt.Fprintf(stdout, "  - %-20s %s (Env: %s)\n", spec.ID, reason, strings.Join(spec.RequiredEnv, ", "))
		} else {
			fmt.Fprintf(stdout, "  - %-20s %s\n", spec.ID, reason)
		}
	}

	clientList := clients
	if !dryRun && len(writtenClients) > 0 {
		clientList = writtenClients
	}
	fmt.Fprintf(stdout, "\nZiel-Clients:      %s\n", strings.Join(clientList, ", "))

	if dryRun {
		fmt.Fprintf(stdout, "\nGeplante Kontext-Dateien (%d neu, %d aktualisiert, %d unverändert):\n", createdCtx, updatedCtx, skippedCtx)
	} else {
		fmt.Fprintf(stdout, "\nKontext-Dateien (%d erstellt, %d aktualisiert, %d unverändert):\n", createdCtx, updatedCtx, skippedCtx)
	}
	for _, f := range contextFiles {
		fmt.Fprintf(stdout, "  %s %-36s (%s)\n", actionSymbol(f.Action), f.Path, f.Category)
	}

	if dryRun {
		fmt.Fprintf(stdout, "\nGeplante MCP-Konfigurationen (%d):\n", len(mcpFiles))
	} else {
		fmt.Fprintf(stdout, "\nGeschriebene MCP-Konfigurationen (%d):\n", len(mcpFiles))
	}
	for _, f := range mcpFiles {
		fmt.Fprintf(stdout, "  %s %s\n", actionSymbol(f.Action), f.Path)
	}

	if dryRun {
		fmt.Fprintln(stdout, "\nGeplante Code-Graph- & Optimierungs-Artefakte:")
		fmt.Fprintln(stdout, "  + .zenit-graph/graph.json & .zenit-graph/GRAPH_REPORT.md")
		if _, statErr := os.Stat(filepath.Join(absPath, ".agent", "memory.md")); os.IsNotExist(statErr) {
			fmt.Fprintln(stdout, "  + .agent/memory.md")
		}
		if installHook {
			fmt.Fprintln(stdout, "  + .zenit-graph/refresh-hook.sh & .git/hooks/post-commit")
		}
		fmt.Fprintf(stdout, "\nAI-Readiness Score: %d/100 (Note %s) — Dry-Run: keine Dateien geschrieben.\n",
			beforeAudit.Score, beforeAudit.Grade)
	} else {
		if optRes.Graph != nil {
			fmt.Fprintf(stdout, "\nCode Knowledge Graph: %d Knoten, %d Kanten, %d Subsysteme\n",
				optRes.Graph.NodeCount, optRes.Graph.EdgeCount, optRes.Graph.SubsystemCount)
		}
		if len(optRes.Created) > 0 {
			fmt.Fprintf(stdout, "  Optimierer erstellt (%d): %s\n", len(optRes.Created), strings.Join(optRes.Created, ", "))
		}
		fmt.Fprintf(stdout, "\nAI-Readiness Score: %d/100 (Note %s) -> %d/100 (Note %s)\n",
			beforeAudit.Score, beforeAudit.Grade, optRes.Audit.Score, optRes.Audit.Grade)
	}

	fmt.Fprintln(stdout, "Agent-Layout:      .agent/ (sensible Pfade .git/, .env, Keys bleiben geschützt)")
	return 0
}

func printInitAIUsage(w io.Writer) {
	fmt.Fprintln(w, `Verwendung: zenit-ops init-ai [pfad] [optionen]

Optionen:
  --stack <csv>      Explizite Stack-IDs (z. B. --stack angular,go,postgres)
  --hint "<text>"    Freitext-Projektbeschreibung zur Stack- & MCP-Erkennung
  --dev-url <url>    Dev-Server-URL für Browser-QA-Regeln (z. B. http://127.0.0.1:4200)
  --clients <csv>    MCP-Ziel-Clients (Standard: agents,cursor)
                     Erlaubt: agents, cursor, vscode, project_mcp, antigravity, gemini_cli, codex
  --mcps <csv>       Explizite MCP-Server-IDs (leer = automatische Stack-Empfehlung)
  --hook             Zusätzlich .git/hooks/post-commit Code-Graph-Refresh installieren
  --dry-run          Nur Vorschau aller geplanten Dateien & MCP-Konfigurationen ohne Schreiben
  --help, -h         Diese Hilfe anzeigen`)
}

func splitCSVArg(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func dedupeLowerStrings(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, raw := range items {
		norm := strings.ToLower(strings.TrimSpace(raw))
		if norm == "" || seen[norm] {
			continue
		}
		seen[norm] = true
		out = append(out, norm)
	}
	return out
}

func isProtectedClientName(client string) bool {
	if config.IsProtectedPath(client) {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(client)) {
	case "claude", "claude-code", "claude_code", "claude-desktop", "claude_desktop":
		return true
	default:
		return false
	}
}

func resolveCLIBinaryPath() string {
	exe, err := os.Executable()
	if err != nil || strings.TrimSpace(exe) == "" {
		return "zenit-ops"
	}
	return exe
}

func resolveWorkspaceForInitAI(dataDir, repoPath string) config.Workspace {
	cleanRepo := filepath.Clean(repoPath)
	cfgPath := filepath.Join(dataDir, "config.json")
	if _, err := os.Stat(cfgPath); err == nil {
		if cfgStore, err := config.NewStore(dataDir); err == nil {
			for _, ws := range cfgStore.ListWorkspaces() {
				if filepath.Clean(ws.Path) == cleanRepo {
					return ws
				}
			}
		}
	}
	wsID, wsName := resolveWorkspaceIdentity(dataDir, cleanRepo)
	return config.Workspace{
		ID:   wsID,
		Name: wsName,
		Path: cleanRepo,
	}
}

func actionSymbol(action string) string {
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "create":
		return "+"
	case "update", "merge":
		return "~"
	default:
		return "="
	}
}
