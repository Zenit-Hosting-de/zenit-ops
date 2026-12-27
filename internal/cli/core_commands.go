package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/mcp"
)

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
