package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/mcp"
)

const defaultDaemonPort = 3333

// Run dispatches Zenit Ops CLI subcommands (doctor, graph, graph-impact, graph-health, graph-pack, graph-guard, graph-export, graph-history, graph-query, graph-contracts, graph-api, graph-federated, graph-plan, graph-similar, graph-diff, graph-bench, graph-brief, optimize, init-ai, migrate-agent, agents, quality, review, search, handoff, env-check, worktree, forge, git, api-routes, audit, mcp, mcp-config, mcp-probe, help / --help-cli).
// If args is empty, starts with an unrecognized flag (-...), or uses an unknown subcommand,
// Run returns (false, 0) so cmd/zenit-ops/main.go can fall through to standard flag parsing.
func Run(args []string, stdout, stderr io.Writer, version, dataDir string) (handled bool, exitCode int) {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if len(args) == 0 {
		return false, 0
	}

	subcmd := strings.TrimSpace(args[0])
	if subcmd == "" {
		return false, 0
	}

	switch subcmd {
	case "doctor":
		return true, runDoctor(args[1:], stdout, stderr, version, dataDir, exec.LookPath)
	case "graph":
		return true, runGraph(args[1:], stdout, stderr)
	case "graph-impact":
		return true, runGraphImpact(args[1:], stdout, stderr)
	case "graph-health":
		return true, runGraphHealth(args[1:], stdout, stderr)
	case "graph-pack":
		return true, runGraphPack(args[1:], stdout, stderr)
	case "graph-guard":
		return true, runGraphGuard(args[1:], stdout, stderr)
	case "graph-export":
		return true, runGraphExport(args[1:], stdout, stderr)
	case "graph-history":
		return true, runGraphHistory(args[1:], stdout, stderr)
	case "graph-query":
		return true, runGraphQuery(args[1:], stdout, stderr)
	case "graph-contracts":
		return true, runGraphContracts(args[1:], stdout, stderr)
	case "graph-api":
		return true, runGraphAPI(args[1:], stdout, stderr, dataDir)
	case "graph-federated":
		return true, runGraphFederated(args[1:], stdout, stderr, dataDir)
	case "graph-plan":
		return true, runGraphPlan(args[1:], stdout, stderr)
	case "graph-similar":
		return true, runGraphSimilar(args[1:], stdout, stderr)
	case "graph-diff":
		return true, runGraphDiff(args[1:], stdout, stderr)
	case "graph-bench":
		return true, runGraphBench(args[1:], stdout, stderr)
	case "graph-brief":
		return true, runGraphBrief(args[1:], stdout, stderr)
	case "optimize":
		return true, runOptimize(args[1:], stdout, stderr)
	case "init-ai":
		return true, runInitAI(args[1:], stdout, stderr, dataDir)
	case "migrate-agent":
		return true, runMigrateAgent(args[1:], stdout, stderr)
	case "agents":
		return true, runAgentsCommand(args[1:], stdout, stderr)
	case "quality":
		return true, runQualityCommand(args[1:], stdout, stderr, dataDir)
	case "review":
		return true, runReviewCommand(args[1:], stdout, stderr, dataDir)
	case "search":
		return true, runSearchCommand(args[1:], stdout, stderr, dataDir)
	case "handoff":
		return true, runHandoff(args[1:], stdout, stderr, dataDir)
	case "env-check":
		return true, runEnvCheck(args[1:], stdout, stderr, dataDir)
	case "worktree":
		return true, runWorktree(args[1:], stdout, stderr, dataDir)
	case "forge":
		return true, runForgeCommand(args[1:], stdout, stderr, dataDir)
	case "git":
		return true, runGitCommand(args[1:], stdout, stderr, dataDir)
	case "api-routes":
		return true, runAPIRoutes(args[1:], stdout, stderr, dataDir)
	case "audit":
		return true, runAudit(args[1:], stdout, stderr, dataDir)
	case "mcp":
		return true, runMCP(args[1:], os.Stdin, stdout, stderr, version, dataDir)
	case "mcp-config":
		return true, runMCPConfig(args[1:], stdout, stderr)
	case "mcp-probe":
		return true, runMCPProbe(args[1:], stdout, stderr)
	case "help", "--help-cli":
		return true, runHelp(stdout, version)
	default:
		return false, 0
	}
}

type toolCheck struct {
	Binary      string
	Label       string
	Optional    bool
	Found       bool
	Path        string
	InstallHint string
}

func runDoctor(args []string, stdout, stderr io.Writer, version, dataDir string, lookPath func(string) (string, error)) int {
	port := defaultDaemonPort
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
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
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops doctor [--port <port>]")
			return 0
		default:
			fmt.Fprintf(stderr, "Fehler: unbekanntes Argument für doctor: %s\n", arg)
			return 2
		}
	}

	resolvedDataDir := resolveDataDir(dataDir)
	ver := displayVersion(version)

	aiTools := []toolCheck{
		{Binary: "agy", Label: "Antigravity CLI"},
		{Binary: "claude", Label: "Claude Code CLI"},
		{Binary: "codex", Label: "OpenAI Codex CLI"},
		{Binary: "gemini", Label: "Gemini CLI"},
	}
	devOpsTools := []toolCheck{
		{
			Binary:      "git",
			Label:       "Git VCS",
			InstallHint: "Git installieren (z.B. `sudo apt install git`, `brew install git` oder `winget install Git.Git`) — erforderlich für Git-Status, Worktrees & Hooks.",
		},
		{
			Binary:      "gh",
			Label:       "GitHub CLI",
			InstallHint: "GitHub CLI (`gh`) installieren (https://cli.github.com/) und mit `gh auth login` anmelden für PRs, Issues & CI-Status.",
		},
		{
			Binary:      "kubectl",
			Label:       "Kubernetes CLI",
			Optional:    true,
			InstallHint: "`kubectl` installieren, falls Kubernetes-Cluster, Pods und Logs über Zenit Ops verwaltet werden sollen.",
		},
		{
			Binary:      "graphify",
			Label:       "Graphify CLI",
			Optional:    true,
			InstallHint: "`graphify` ist optional — Zenit Ops bringt eine native Go Code-Knowledge-Graph-Engine mit (lokal & ohne LLM-Kosten).",
		},
	}

	foundAICount := 0
	for i := range aiTools {
		if p, err := lookPath(aiTools[i].Binary); err == nil {
			aiTools[i].Found = true
			aiTools[i].Path = p
			foundAICount++
		}
	}
	for i := range devOpsTools {
		if p, err := lookPath(devOpsTools[i].Binary); err == nil {
			devOpsTools[i].Found = true
			devOpsTools[i].Path = p
		}
	}

	fmt.Fprintf(stdout, "Zenit Ops Doctor (v%s)\n", ver)
	fmt.Fprintln(stdout, "================================================================")

	fmt.Fprintln(stdout, "\nAI-Agent CLIs:")
	for _, t := range aiTools {
		if t.Found {
			fmt.Fprintf(stdout, "  [OK]       %-10s %-20s %s\n", t.Binary, t.Label, t.Path)
		} else {
			fmt.Fprintf(stdout, "  [FEHLT]    %-10s %-20s nicht im PATH gefunden\n", t.Binary, t.Label)
		}
	}

	fmt.Fprintln(stdout, "\nDevOps & Graph Tools:")
	for _, t := range devOpsTools {
		if t.Found {
			fmt.Fprintf(stdout, "  [OK]       %-10s %-20s %s\n", t.Binary, t.Label, t.Path)
		} else if t.Optional {
			fmt.Fprintf(stdout, "  [OPTIONAL] %-10s %-20s nicht installiert\n", t.Binary, t.Label)
		} else {
			fmt.Fprintf(stdout, "  [FEHLT]    %-10s %-20s nicht im PATH gefunden\n", t.Binary, t.Label)
		}
	}

	st := daemon.GetStatus(resolvedDataDir, port)
	dataDirState := "vorhanden"
	if info, err := os.Stat(resolvedDataDir); err != nil || !info.IsDir() {
		dataDirState = "noch nicht angelegt (wird beim Start erstellt)"
	}

	fmt.Fprintln(stdout, "\nSystem & Daemon-Status:")
	fmt.Fprintf(stdout, "  DataDir:     %s (%s)\n", resolvedDataDir, dataDirState)
	if st.Running {
		fmt.Fprintf(stdout, "  Daemon:      läuft (PID %d, Port %d)\n", st.PID, st.Port)
	} else {
		fmt.Fprintf(stdout, "  Daemon:      gestoppt (Start mit: zenit-ops --daemon)\n")
	}
	fmt.Fprintf(stdout, "  Log-Datei:   %s\n", st.LogPath)
	if st.AutostartEnabled {
		fmt.Fprintf(stdout, "  Autostart:   aktiv (%s)\n", st.AutostartMethod)
	} else {
		fmt.Fprintf(stdout, "  Autostart:   inaktiv (Aktivieren mit: zenit-ops --install-autostart)\n")
	}

	var tips []string
	if foundAICount == 0 {
		tips = append(tips, "Keine AI-CLI (agy, claude, codex, gemini) im PATH gefunden — installiere mindestens eine Coding-Agent-CLI oder konfiguriere eine Custom-CLI in den Zenit Ops Einstellungen.")
	}
	for _, t := range devOpsTools {
		if !t.Found && t.InstallHint != "" {
			tips = append(tips, t.InstallHint)
		}
	}

	fmt.Fprintln(stdout, "\nHinweise & Empfehlungen:")
	if len(tips) == 0 {
		fmt.Fprintln(stdout, "  Alle wichtigen AI- & DevOps-Werkzeuge sind einsatzbereit.")
	} else {
		for _, tip := range tips {
			fmt.Fprintf(stdout, "  - %s\n", tip)
		}
	}
	return 0
}

func runGraph(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	quiet := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--quiet" || arg == "-q":
			quiet = true
		case strings.HasPrefix(arg, "--quiet="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--quiet="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --quiet: %s\n", arg)
				return 2
			}
			quiet = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops graph [pfad] [--quiet]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph: %s\n", arg)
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

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	summary, err := codegraph.BuildGraph(absPath)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Aufbau des Code Knowledge Graph: %v\n", err)
		return 1
	}

	graphPath, reportPath, err := codegraph.WriteArtifacts(absPath, summary)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Schreiben der Graph-Artefakte: %v\n", err)
		return 1
	}

	if quiet {
		return 0
	}

	fmt.Fprintf(stdout, "Code Knowledge Graph erstellt für: %s\n", absPath)
	fmt.Fprintf(stdout, "  Dateien:     %d\n", summary.FileCount)
	fmt.Fprintf(stdout, "  Knoten:      %d\n", summary.NodeCount)
	fmt.Fprintf(stdout, "  Kanten:      %d\n", summary.EdgeCount)
	fmt.Fprintf(stdout, "  Subsysteme:  %d\n", summary.SubsystemCount)
	if summary.EstimatedTokenSavings != "" {
		fmt.Fprintf(stdout, "  Ersparnis:   %s\n", summary.EstimatedTokenSavings)
	}
	if len(summary.GodNodes) > 0 {
		fmt.Fprintln(stdout, "  Top God Nodes:")
		limit := min(5, len(summary.GodNodes))
		for i := 0; i < limit; i++ {
			n := summary.GodNodes[i]
			fmt.Fprintf(stdout, "    - %s (%s · Grad %d)\n", n.Label, n.Subsystem, n.Degree)
		}
	}
	fmt.Fprintf(stdout, "  Graph JSON:  %s\n", graphPath)
	fmt.Fprintf(stdout, "  Report MD:   %s\n", reportPath)
	return 0
}

func runOptimize(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	installHook := false
	rebuildGraph := true

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--hook":
			installHook = true
		case strings.HasPrefix(arg, "--hook="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--hook="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --hook: %s\n", arg)
				return 2
			}
			installHook = v
		case arg == "--no-rebuild":
			rebuildGraph = false
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops optimize [pfad] [--hook]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für optimize: %s\n", arg)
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

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	before := codegraph.AuditRepo("", "", absPath)
	res, err := codegraph.OptimizeRepo("", "", absPath, codegraph.OptimizeOptions{
		InstallGitHook: installHook,
		RebuildGraph:   rebuildGraph,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Fehler bei der Repository-Optimierung: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Zenit Ops AI-Repo-Optimierung: %s\n", absPath)
	fmt.Fprintf(stdout, "  Readiness Score: %d/100 (Note %s) -> %d/100 (Note %s)\n",
		before.Score, before.Grade, res.Audit.Score, res.Audit.Grade)

	if len(res.Created) > 0 {
		fmt.Fprintf(stdout, "  Erstellt (%d):\n", len(res.Created))
		for _, f := range res.Created {
			fmt.Fprintf(stdout, "    + %s\n", f)
		}
	}
	if len(res.Updated) > 0 {
		fmt.Fprintf(stdout, "  Aktualisiert (%d):\n", len(res.Updated))
		for _, f := range res.Updated {
			fmt.Fprintf(stdout, "    ~ %s\n", f)
		}
	}
	if len(res.Skipped) > 0 {
		fmt.Fprintf(stdout, "  Unverändert:     %d Datei(en)\n", len(res.Skipped))
	}
	if res.Graph != nil {
		fmt.Fprintf(stdout, "  Code Graph:      %d Knoten, %d Kanten, %d Subsysteme\n",
			res.Graph.NodeCount, res.Graph.EdgeCount, res.Graph.SubsystemCount)
	}
	fmt.Fprintln(stdout, "  Agent-Layout:    .agent/ (sensible Pfade .git/, .env, Keys bleiben geschützt)")
	if res.Message != "" {
		fmt.Fprintf(stdout, "  Status:          %s\n", res.Message)
	}
	return 0
}

func runHandoff(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."
	pathSet := false
	title := ""
	summary := ""

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--title":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --title benötigt einen Wert.")
				return 2
			}
			i++
			title = args[i]
		case strings.HasPrefix(arg, "--title="):
			title = strings.TrimPrefix(arg, "--title=")
		case arg == "--summary":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --summary benötigt einen Wert.")
				return 2
			}
			i++
			summary = args[i]
		case strings.HasPrefix(arg, "--summary="):
			summary = strings.TrimPrefix(arg, "--summary=")
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, `Verwendung: zenit-ops handoff [pfad] [--title "..."] [--summary "..."]`)
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für handoff: %s\n", arg)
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

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	resolvedDataDir := resolveDataDir(dataDir)
	store, err := handoff.NewStore(resolvedDataDir)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Öffnen des Handoff-Stores: %v\n", err)
		return 1
	}

	wsID, wsName := resolveWorkspaceIdentity(resolvedDataDir, absPath)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	gitSt := gitops.Status(ctx, absPath)

	changedFiles := make([]string, 0, len(gitSt.ChangedFiles))
	for _, ch := range gitSt.ChangedFiles {
		changedFiles = append(changedFiles, fmt.Sprintf("%s (%s)", ch.Path, ch.Status))
		if len(changedFiles) >= 25 {
			break
		}
	}

	var recentEvents []string
	if gitSt.LastCommit != nil && gitSt.LastCommit.Short != "" {
		recentEvents = append(recentEvents, fmt.Sprintf("Letzter Commit (%s): %s", gitSt.LastCommit.Short, gitSt.LastCommit.Subject))
	}

	var graphHighlights []string
	if g, gErr := codegraph.LoadOrBuild(absPath); gErr == nil && g != nil {
		for i, node := range g.GodNodes {
			if i >= 8 {
				break
			}
			graphHighlights = append(graphHighlights, fmt.Sprintf("%s (%s · Grad %d)", node.Label, node.Subsystem, node.Degree))
		}
	}

	rec, err := store.Create(handoff.CreateInput{
		WorkspaceID:       wsID,
		WorkspaceName:     wsName,
		RepoPath:          absPath,
		Title:             title,
		Trigger:           handoff.TriggerManual,
		Branch:            gitSt.Branch,
		Summary:           summary,
		ChangedFiles:      changedFiles,
		RecentEvents:      recentEvents,
		GraphHighlights:   graphHighlights,
		SyncToRepoHandoff: true,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Erstellen des Session-Handoffs: %v\n", err)
		return 1
	}

	handoffFile := filepath.Join(absPath, ".agent", "HANDOFF.md")
	fmt.Fprintf(stdout, "Session-Handoff erstellt:\n")
	fmt.Fprintf(stdout, "  Handoff-ID:      %s\n", rec.ID)
	fmt.Fprintf(stdout, "  Titel:           %s\n", rec.Title)
	if rec.Branch != "" {
		fmt.Fprintf(stdout, "  Branch:          %s\n", rec.Branch)
	}
	fmt.Fprintf(stdout, "  Geändert:        %d Datei(en)\n", len(rec.ChangedFiles))
	fmt.Fprintf(stdout, "  Graph-Hotspots:  %d Knoten\n", len(rec.GraphHighlights))
	fmt.Fprintf(stdout, "  Token-Schätzung: ~%d Tokens\n", rec.TokenEstimate)
	fmt.Fprintf(stdout, "  Synchronisiert:  %s\n", handoffFile)
	return 0
}

func runMCP(args []string, stdin io.Reader, stdout, stderr io.Writer, version, dataDir string) int {
	var workspacePath, workspaceID string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--workspace" || arg == "-w":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --workspace benötigt einen Pfad.")
				return 2
			}
			i++
			workspacePath = args[i]
		case strings.HasPrefix(arg, "--workspace="):
			workspacePath = strings.TrimPrefix(arg, "--workspace=")
		case arg == "--workspace-id":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --workspace-id benötigt eine ID.")
				return 2
			}
			i++
			workspaceID = args[i]
		case strings.HasPrefix(arg, "--workspace-id="):
			workspaceID = strings.TrimPrefix(arg, "--workspace-id=")
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops mcp [--workspace <pfad>] [--workspace-id <id>]")
			return 0
		case !strings.HasPrefix(arg, "-") && workspacePath == "":
			workspacePath = arg
		default:
			fmt.Fprintf(stderr, "Fehler: unbekanntes Argument %q für 'mcp'.\n", arg)
			return 2
		}
	}
	if strings.TrimSpace(workspacePath) == "" {
		workspacePath = "."
	}
	workspacePath = expandHomePath(workspacePath)
	absPath, err := filepath.Abs(workspacePath)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: ungültiger Workspace-Pfad: %v\n", err)
		return 1
	}

	srv, err := mcp.NewServer(mcp.Options{
		DataDir:       resolveDataDir(dataDir),
		WorkspacePath: absPath,
		WorkspaceID:   workspaceID,
		Version:       displayVersion(version),
	})
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Starten des MCP-Servers: %v\n", err)
		return 1
	}
	if err := srv.ServeStdio(context.Background(), stdin, stdout); err != nil {
		fmt.Fprintf(stderr, "MCP-Server Fehler: %v\n", err)
		return 1
	}
	return 0
}

func runMCPConfig(args []string, stdout, stderr io.Writer) int {
	var targetPath, client string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--client" || arg == "-c":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --client benötigt einen Namen (antigravity, claude-code, codex, gemini-cli, cursor).")
				return 2
			}
			i++
			client = strings.ToLower(strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "--client="):
			client = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(arg, "--client=")))
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops mcp-config [pfad] [--client antigravity|claude-code|codex|gemini-cli|cursor]")
			return 0
		case !strings.HasPrefix(arg, "-") && targetPath == "":
			targetPath = arg
		default:
			fmt.Fprintf(stderr, "Fehler: unbekanntes Argument %q für 'mcp-config'.\n", arg)
			return 2
		}
	}
	if strings.TrimSpace(targetPath) == "" {
		targetPath = "."
	}
	targetPath = expandHomePath(targetPath)
	absPath, err := filepath.Abs(targetPath)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: ungültiger Pfad: %v\n", err)
		return 1
	}
	exePath, err := os.Executable()
	if err != nil || strings.TrimSpace(exePath) == "" {
		exePath = "zenit-ops"
	}
	info := mcp.BuildInfo(exePath, absPath)
	if client != "" {
		snippet, ok := info.Snippets[client]
		if !ok {
			fmt.Fprintf(stderr, "Fehler: unbekannter Client %q (verfügbar: antigravity, claude-code, codex, gemini-cli, cursor).\n", client)
			return 2
		}
		fmt.Fprintln(stdout, snippet)
		return 0
	}
	fmt.Fprintf(stdout, "Zenit Ops MCP-Server Konfiguration für %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	for _, key := range []string{"antigravity", "claude-code", "codex", "gemini-cli", "cursor"} {
		if snippet, ok := info.Snippets[key]; ok {
			fmt.Fprintf(stdout, "\n[%s]\n%s\n", key, snippet)
		}
	}
	return 0
}

func runHelp(stdout io.Writer, version string) int {
	ver := displayVersion(version)
	fmt.Fprintf(stdout, `Zenit Ops v%s — CLI-Kurzreferenz
================================================================

CLI-Befehle (direkt im Terminal & für Git-Hooks nutzbar):
  zenit-ops doctor [--port <port>]
      Prüft installierte AI-CLIs (agy, claude, codex, gemini), DevOps-Tools
      (git, gh, kubectl, graphify), DataDir und Daemon-Status.

  zenit-ops graph [pfad] [--quiet]
      Erzeugt .zenit-graph/graph.json und .zenit-graph/GRAPH_REPORT.md.
      Mit --quiet ohne Ausgabe bei Erfolg (ideal für .git/hooks/post-commit).

  zenit-ops graph-impact [pfad] [--target <csv> | --diff] [--hops 3]
      Berechnet den Blast-Radius für Änderungen an Dateien/Symbolen oder am
      uncommitteten Git-Diff inkl. Risiko-Score, Routen, Tests, Co-Changes
      und empfohlenen Verifikationsbefehlen.

  zenit-ops graph-health [pfad]
      Analysiert die Architektur-Gesundheit (Graph v2): Health-Note (A–F,
      0–100), Tarjan-Zyklen, Top-PageRank-Hubs, Git-Churn-Hotspots,
      Co-Change-Paare, Subsystem-Kopplung und potenzielle Orphans.

  zenit-ops graph-pack [pfad] --task "<aufgabe>" [--tokens 4000] [--snippets] [--tests]
      Packt ein token-budgetiertes, graph-geranktes Kontext-Bündel für KI-
      Aufgaben inkl. Token-Ersparnis (%%) und fertigem Prompt-Markdown.

  zenit-ops graph-guard [pfad] [--init] [--strict]
      Prüft deklarative Architektur-Regeln (.agent/arch-rules.json oder Smart
      Defaults) gegen den Code-Graph (Compliance-Score, Note, Verstöße). Mit
      --init werden Standardregeln angelegt; mit --strict liefert ein
      Regelverstoß Exit-Code 1 (CI-Pipeline-ready).

  zenit-ops graph-export [pfad] [--format mermaid|dot|markdown] [--focus <node>]
      [--subsystem <name>] [--hops 2] [--max-nodes 50] [--cluster subsystem|community|none]
      Exportiert den Code Knowledge Graph pipe-freundlich auf stdout als
      Mermaid-Flowchart, Graphviz-DOT oder Markdown-Architecture-Digest.

  zenit-ops graph-history [pfad] [--limit 20]
      Zeichnet den aktuellen Architektur-Checkpoint auf und zeigt die zeitliche
      Architektur-Trend- & Delta-Tabelle (Zeitpunkt, SHA, Health, Zyklen,
      Knoten/Kanten, Cache-Hit %%).

  zenit-ops graph-query [pfad] "<gql>" [--presets]
      Führt strukturierte GQL-v4-Abfragen gegen den Code-Graph aus (z. B.
      kind:file !has:TESTS degree:>4 sort:pagerank limit:20) und zeigt eine
      ausgerichtete Tabelle (NODE, KIND, SUBSYSTEM, PR, DEG, COMPLEXITY) inkl.
      Laufzeit in µs. Mit --presets werden alle 8 GQL-Presets gelistet.

  zenit-ops graph-contracts [pfad] [--strict]
      Prüft API-Contract-Drift zwischen Frontend-Aufrufen und Backend-Routen
      (Coverage %%, Note, defekte Aufrufe, ungenutzte Routen, gematchte
      Contracts). Mit --strict liefert jeder defekte Aufruf Exit-Code 1.

  zenit-ops graph-api [pfad] [--federated] [--strict] [--json]
      Erzeugt eine tiefe Frontend<->Backend API-Connection- & Method-/Query-Param-
      Drift-Analyse (optional --federated über alle Layer/Projekte). Mit --strict
      führen defekte Aufrufe oder Methoden-Mismatches zu Exit-Code 1.

  zenit-ops graph-federated [pfad] [--workspaces id1,id2] [--impact <ziel>] [--json]
      Baut einen Multi-Projekt-/Föderierten Code-Graph mit Project-Dependency-Matrix,
      Cross-Project-API-Links und optionaler Cross-Projekt Blast-Radius-Simulation.

  zenit-ops graph-plan [pfad] --task "<aufgabe>" [--focus <csv>] [--steps 10]
      Erzeugt einen deterministischen, abhängigkeitsgeordneten Ausführungs- &
      Testplan (PlanMarkdown) direkt aus dem Code Knowledge Graph.

  zenit-ops graph-similar [pfad] [--file <datei>] [--duplicates] [--min 0.5] [--limit 15] [--json]
      Analysiert semantische & strukturelle Code-Ähnlichkeit (TF-IDF + 5-Gramm-
      Shingles, 0 LLM-Calls). Mit --file werden ähnlichste Nachbarn gesucht;
      ohne --file oder mit --duplicates werden Near-Duplicate-Paare erkannt.

  zenit-ops graph-diff [pfad] [--base HEAD~1] [--json]
      Berechnet einen strukturellen Git-Architektur-Diff gegen eine beliebige
      Git-Ref (ohne Working-Tree-Änderung) inkl. Symbol-/Komplexitäts-/Zyklen-/
      Routen-Deltas und Risiko-Score.

  zenit-ops graph-bench [pfad] [--json]
      Führt einen Live-End-to-End-Benchmark der Graph-Engine aus und zeigt eine
      Scorecard mit Note (S/A/B/C), Cold vs. Warm ms, Speedup, Cache-Hit %%,
      Sub-Millisekunden-µs-Latenzen und Speicherverbrauch (KB).

  zenit-ops graph-brief [pfad] [--tokens 800] [--write] [--json]
      Erzeugt ein kompaktes, token-budgetiertes Architektur-Briefing (~500–800
      Tokens, 0 LLM-Calls) mit Health-Note, God Nodes, Subsystemen, API-Contracts,
      Guardrails und Warnungen. Mit --write wird .zenit-graph/agent-brief.md erzeugt.

  zenit-ops optimize [pfad] [--hook]
      Führt die nicht-destruktive 1-Klick AI-Repo-Optimierung (.agent/) aus und
      zeigt den Readiness-Score vorher/nachher. Mit --hook wird zusätzlich der
      post-commit Refresh-Hook installiert.

  zenit-ops init-ai [pfad] [--stack <csv>] [--hint "..."] [--dev-url <url>]
      [--clients <csv>] [--mcps <csv>] [--hook] [--dry-run]
      Erkennt den Projekt-Stack, generiert .agent/-Regeln, Subagents,
      Multi-Client MCP-Konfigurationen (Standard: agents,cursor) sowie den
      Code Knowledge Graph.

  zenit-ops migrate-agent [pfad] [--dry-run] [--no-claude] [--keep-legacy] [--json]
      Migriert Legacy-Agent-Ordner (.agents/, .agentsignore sowie optional
      lesend .claude/ & CLAUDE.md) nicht-destruktiv in das kanonische
      herstellerneutrale .agent/-Layout.

  zenit-ops agents <list|catalog|install|delete> [args] [--path <pfad>] [--overwrite] [--json]
      Verwaltet konfigurierbare Spezialisten-Subagents in .agent/agents/ inkl.
      12 kuratierter Built-in-Vorlagen (security-auditor, code-quality,
      performance-analyst, ui-ux-reviewer, api-architect u. v. m.).

  zenit-ops quality [pfad] [--strict] [--json]
      Führt automatisch erkannte und benutzerdefinierte Quality-Gate-Checks
      (Build, Vet, Lint, Tests, .agent/quality.json) aus. Mit --strict führt
      jeder fehlgeschlagene Check zu Exit-Code 1 (CI-Gate).

  zenit-ops review [pfad] [--scope working|staged|range:...] [--strict] [--json]
      Prüft Git-Diffs und ungetrackte Dateien auf Secret-Leaks, geschützte Pfade,
      Debug-Reste und große Dateien. Mit --strict führen kritische Findings
      zu Exit-Code 1 (CI-Gate).

  zenit-ops search <query> [pfad] [--regex] [--case] [--glob <muster>] [--todos] [--json]
      Schnelle Cross-Repo-Code-Suche (Pure Go, respektiert .gitignore/.agentignore)
      und TODO/FIXME/HACK/BUG-Scanner (--todos).

  zenit-ops handoff [pfad] [--title "..."] [--summary "..."]
      Sammelt Live-Git-Status & Code-Graph-Hotspots, speichert ein kompaktes
      Session-Handoff und synchronisiert .agent/HANDOFF.md.

  zenit-ops env-check [pfad] [--sync] [--strict] [--json]
      Prüft .env-Drift, benötigte MCP-Umgebungsvariablen, .gitignore-Schutz und
      potenzielle Secret-Leaks (100%% maskiert). Mit --sync werden fehlende Keys
      sicher in die lokale .env übernommen; mit --strict Exit-Code 1 bei Leaks
      oder ungeschützten .env-Dateien.

  zenit-ops worktree [list|create|diff|merge|remove|prune] [optionen] [pfad]
      Verwaltet isolierte Git-Worktree-Sandboxes für parallele KI-Agenten
      (list, create, diff, merge --strategy/--delete-after-merge/--delete-branch,
      remove --force/--delete-branch, prune).

  zenit-ops forge [list|add|remove|test|detect|issues|prs|ci|status|fetch|pull|push|tag|changelog|release] [optionen]
      Vollständige GitHub (github.com + GitHub Enterprise) & GitLab (gitlab.com
      + Custom Self-Hosted Instances) Integration inkl. --token-env, Token-Pull/Push,
      Tags, Changelog & 1-Klick-Release-Publishing.

  zenit-ops git [clone|init|status|stage|unstage|commit|log|show|branches|merge|rebase|cherry-pick|revert|stash|remotes]
      Vollständiger Git-Client im Terminal (Klonen mit Token/Branch/Depth/Submodules,
      git init, Staging, Commits/Amend, Historie, Merge/Rebase, Stash & Remotes).

  zenit-ops api-routes [pfad] [--method GET|POST|...] [--filter <text>]
      Erkennt HTTP-API-Routen statisch im Workspace (Go, Express, NestJS,
      FastAPI, Flask, OpenAPI) und gibt eine übersichtliche Tabelle inkl.
      Basis-URL-Hinweis aus.

  zenit-ops audit <url> [--min-score <0-100>] [--strict] [--json]
      Führt ein Lighthouse-inspiriertes Live-Audit (Barrierefreiheit/A11y,
      Performance & DOM-Hygiene) im Headless-Browser aus und zeigt Scores,
      Note (A–F), Kennzahlen sowie Findings mit CSS-Selektoren an. Mit
      --min-score / --strict Exit-Code 1 bei Unterschreitung oder Konsolenfehlern.

  zenit-ops mcp [--workspace <pfad>]
      Startet den nativen MCP JSON-RPC 2.0 Stdio-Server (75 Tools für
      Code-Graph & Graph Intelligence v2/v3/v4/v5, Git-Client, GitHub & GitLab
      Custom Instances inkl. Token-Sync & Release-Publishing, Subagent-Orchestrierung,
      Langzeit-Speicher, Handoffs, Kanban, Browser-QA & Audit, API-Studio,
      KI-Umgebung & Migration, DevStack, Git-Worktrees & Secret-Hygiene).

  zenit-ops mcp-config [pfad] [--client antigravity|claude-code|codex|gemini-cli|cursor]
      Gibt fertige MCP-Konfigurations-Snippets zum Einfügen aus.

  zenit-ops mcp-probe [pfad] [--server <id>]
      Prüft konfigurierte MCP-Server per Live-JSON-RPC-2.0-Handshake
      (initialize + tools/list) und zeigt Latenz, Protokoll & Tool-Anzahl.

  zenit-ops help | zenit-ops --help-cli
      Zeigt diese CLI-Kurzreferenz an.

Server- & Daemon-Flags:
  --port <port>          HTTP-Port (Standard: 3333)
  --host <adresse>       Bind-Adresse (Standard: 0.0.0.0)
  --headless             Kein Desktop-Fenster automatisch öffnen
  --daemon               Zenit Ops entkoppelt im Hintergrund starten
  --stop-daemon          Laufenden Hintergrund-Daemon beenden
  --daemon-status        Status von Hintergrund-Daemon & Autostart anzeigen
  --install-autostart    OS-Autostart beim Login einrichten
  --uninstall-autostart  OS-Autostart wieder entfernen
  --check-update         Auf neue GitHub-Releases prüfen
  --update               Neuestes Release (SHA256-geprüft) installieren
  --version              Version ausgeben
`, ver)
	return 0
}

func expandHomePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func resolveExistingDir(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		p = "."
	}
	p = expandHomePath(p)
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("ungültiger Pfad %q: %w", raw, err)
	}
	clean := filepath.Clean(abs)
	if config.IsProtectedPath(clean) {
		return "", config.ErrProtectedPath
	}
	info, err := os.Stat(clean)
	if err != nil {
		return "", fmt.Errorf("Verzeichnis nicht erreichbar (%s): %w", clean, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("Pfad ist kein Verzeichnis: %s", clean)
	}
	return clean, nil
}

func resolveDataDir(dataDir string) string {
	if trimmed := strings.TrimSpace(dataDir); trimmed != "" {
		return trimmed
	}
	if def, err := config.DefaultDataDir(); err == nil && strings.TrimSpace(def) != "" {
		return def
	}
	return filepath.Join(".", ".zenit-ops")
}

func resolveWorkspaceIdentity(dataDir, repoPath string) (wsID, wsName string) {
	cleanRepo := filepath.Clean(strings.TrimSpace(repoPath))

	// Best-effort match against existing Zenit Ops config without creating config.json as a side effect.
	cfgPath := filepath.Join(dataDir, "config.json")
	if _, err := os.Stat(cfgPath); err == nil {
		if cfgStore, err := config.NewStore(dataDir); err == nil {
			for _, ws := range cfgStore.ListWorkspaces() {
				if filepath.Clean(ws.Path) == cleanRepo {
					return ws.ID, ws.Name
				}
				for _, layer := range ws.Layers {
					lp := strings.TrimSpace(layer.Path)
					if lp == "" {
						continue
					}
					if !filepath.IsAbs(lp) {
						lp = filepath.Join(ws.Path, lp)
					}
					if filepath.Clean(lp) == cleanRepo {
						return ws.ID, ws.Name
					}
				}
			}
		}
	}

	base := filepath.Base(cleanRepo)
	if cleanRepo == "" || cleanRepo == "." || base == "" || base == "." || base == ".." || base == string(filepath.Separator) {
		base = "workspace"
	}
	return "local-" + sanitizeWorkspaceSlug(base), base
}

func sanitizeWorkspaceSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	slug := strings.Trim(b.String(), "-_.")
	if slug == "" || slug == "." || slug == ".." {
		return "workspace"
	}
	return slug
}

func displayVersion(version string) string {
	v := strings.TrimSpace(version)
	if v == "" {
		return "dev"
	}
	return v
}
