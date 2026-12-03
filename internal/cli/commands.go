package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/doctor"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/handoff"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/mcp"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
)

const defaultDaemonPort = 3333

// Run dispatches Zenit Ops CLI subcommands (status, version, doctor, quickstart, daemon, watch, completion, graph, graph-impact, graph-health, graph-pack, graph-guard, graph-export, graph-history, graph-query, graph-contracts, graph-api, graph-federated, graph-plan, graph-similar, graph-diff, graph-bench, graph-brief, optimize, init-ai, migrate-agent, agents, quality, review, search, handoff, env-check, worktree, forge, git, api-routes, audit, self-status, self-verify, self-promote, self-improve, mcp, mcp-config, mcp-probe, help / --help-cli).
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
	case "status":
		return true, runStatus(args[1:], stdout, stderr, version, dataDir)
	case "version":
		return true, runVersion(args[1:], stdout, stderr, version)
	case "completion":
		return true, runCompletion(args[1:], stdout, stderr)
	case "quickstart":
		return true, runQuickstart(args[1:], stdout, stderr, dataDir)
	case "daemon":
		return runDaemonSubcommand(args[1:], stdout, stderr, dataDir)
	case "watch":
		return true, runWatch(args[1:], stdout, stderr, dataDir)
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
	case "self-status":
		return true, runSelfStatus(args[1:], stdout, stderr, version, dataDir)
	case "self-verify":
		return true, runSelfVerify(args[1:], stdout, stderr, version, dataDir)
	case "self-promote":
		return true, runSelfPromote(args[1:], stdout, stderr, version, dataDir)
	case "self-improve":
		return true, runSelfImprove(args[1:], stdout, stderr, version, dataDir)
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

func runDoctor(args []string, stdout, stderr io.Writer, version, dataDir string, lookPath func(string) (string, error)) int {
	port := 0
	asJSON := false
	strict := false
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
		case arg == "--json":
			asJSON = true
		case arg == "--strict":
			strict = true
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops doctor [--json] [--port <port>] [--strict]")
			return 0
		default:
			fmt.Fprintf(stderr, "Fehler: unbekanntes Argument für doctor: %s\n", arg)
			return 2
		}
	}

	if lookPath == nil {
		lookPath = exec.LookPath
	}
	resolvedDataDir := resolveDataDir(dataDir)
	ver := displayVersion(version)

	var store *config.Store
	if _, err := os.Stat(filepath.Join(resolvedDataDir, "config.json")); err == nil {
		if s, err := config.NewStore(resolvedDataDir); err == nil {
			store = s
		}
	}

	effectivePort := port
	if effectivePort <= 0 {
		effectivePort = DiscoverDaemonPort(resolvedDataDir)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	report := doctor.RunWithOptions(ctx, doctor.Options{
		DataDir:  resolvedDataDir,
		Store:    store,
		Port:     effectivePort,
		LookPath: lookPath,
	})

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			fmt.Fprintf(stderr, "Fehler beim Schreiben der JSON-Ausgabe: %v\n", err)
			return 1
		}
		if strict && !report.OK {
			return 1
		}
		return 0
	}

	useColor := supportsColor(stdout)
	fmt.Fprintf(stdout, "%s\n", colorize(useColor, ansiBold, fmt.Sprintf("Zenit Ops Doctor (v%s)", ver)))
	fmt.Fprintln(stdout, "================================================================")

	printCategory := func(title, cat string) {
		var items []doctor.Check
		for _, c := range report.Checks {
			if c.Category == cat {
				items = append(items, c)
			}
		}
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(stdout, "\n%s:\n", colorize(useColor, ansiBold, title))
		for _, c := range items {
			badge := formatDoctorBadge(useColor, c.Status)
			label := doctorBinaryLabel(c)
			detail := c.Detail
			if c.Version != "" {
				detail = fmt.Sprintf("%s (%s)", detail, c.Version)
			}
			fmt.Fprintf(stdout, "  %s %-10s %-20s %s\n", badge, label, c.Name, detail)
		}
	}

	printCategory("AI-Agent CLIs", doctor.CategoryAICLI)
	printCategory("Toolchain", doctor.CategoryToolchain)
	printCategory("Forge CLI", doctor.CategoryForge)

	// Optional DevOps extras checked fast via lookPath
	fmt.Fprintf(stdout, "\n%s:\n", colorize(useColor, ansiBold, "Optionale DevOps-Tools"))
	for _, extra := range []struct {
		bin   string
		label string
		note  string
	}{
		{"kubectl", "Kubernetes CLI", "nicht installiert (optional für Kubernetes-Cluster)"},
		{"graphify", "Graphify CLI", "nicht installiert (optional — native Go Graph-Engine aktiv)"},
	} {
		if p, err := lookPath(extra.bin); err == nil && strings.TrimSpace(p) != "" {
			fmt.Fprintf(stdout, "  %s %-10s %-20s %s\n", formatDoctorBadge(useColor, doctor.StatusPass), extra.bin, extra.label, p)
		} else {
			fmt.Fprintf(stdout, "  %s %-10s %-20s %s\n", colorize(useColor, ansiCyan, "[OPTIONAL]"), extra.bin, extra.label, extra.note)
		}
	}

	st := daemon.GetStatus(resolvedDataDir, effectivePort)
	dataDirState := "vorhanden"
	if info, err := os.Stat(resolvedDataDir); err != nil || !info.IsDir() {
		dataDirState = "noch nicht angelegt (wird beim Start erstellt)"
	}

	fmt.Fprintf(stdout, "\n%s:\n", colorize(useColor, ansiBold, "System & Daemon-Status"))
	fmt.Fprintf(stdout, "  DataDir:     %s (%s)\n", resolvedDataDir, dataDirState)
	if st.Running {
		fmt.Fprintf(stdout, "  Daemon:      läuft (PID %d, Port %d, URL: %s)\n", st.PID, st.Port, DiscoverDaemonURL(resolvedDataDir))
	} else {
		fmt.Fprintf(stdout, "  Daemon:      gestoppt (Start mit: zenit-ops daemon start)\n")
	}
	fmt.Fprintf(stdout, "  Log-Datei:   %s\n", st.LogPath)
	if st.AutostartEnabled {
		fmt.Fprintf(stdout, "  Autostart:   aktiv (%s)\n", st.AutostartMethod)
	} else {
		fmt.Fprintf(stdout, "  Autostart:   inaktiv (Aktivieren mit: zenit-ops --install-autostart)\n")
	}

	printCategory("Workspaces", doctor.CategoryWorkspaces)

	fmt.Fprintf(stdout, "\nZusammenfassung: %d OK · %d Warnungen · %d Fehler\n",
		report.Summary.Pass, report.Summary.Warn, report.Summary.Fail)

	// Pre-compute readiness flags across all checks before collecting actionable tips.
	gitOK := false
	ghOK := false
	aiFound := false
	for _, c := range report.Checks {
		if c.ID == "toolchain-git" && c.Status == doctor.StatusPass {
			gitOK = true
		}
		if c.ID == "forge-gh" && c.Status == doctor.StatusPass {
			ghOK = true
		}
		if c.Category == doctor.CategoryAICLI && c.ID != "ai-cli-availability" && c.Status == doctor.StatusPass {
			aiFound = true
		}
	}

	seenHint := make(map[string]bool)
	var tips []string
	for _, c := range report.Checks {
		if c.Status == doctor.StatusPass || strings.TrimSpace(c.FixHint) == "" {
			continue
		}
		// Skip individual missing AI CLI hints when at least one AI CLI is already available.
		if c.Category == doctor.CategoryAICLI && c.ID != "ai-cli-availability" && aiFound {
			continue
		}
		if !seenHint[c.FixHint] {
			seenHint[c.FixHint] = true
			tips = append(tips, c.FixHint)
		}
	}

	fmt.Fprintf(stdout, "\n%s:\n", colorize(useColor, ansiBold, "Hinweise & Empfehlungen"))
	if gitOK && ghOK && aiFound {
		fmt.Fprintln(stdout, "  Alle wichtigen AI- & DevOps-Werkzeuge sind einsatzbereit.")
	}
	for _, tip := range tips {
		fmt.Fprintf(stdout, "  - %s\n", tip)
	}

	if strict && !report.OK {
		return 1
	}
	return 0
}

func doctorBinaryLabel(c doctor.Check) string {
	switch c.ID {
	case "ai-agy":
		return "agy"
	case "ai-claude":
		return "claude"
	case "ai-codex":
		return "codex"
	case "ai-gemini":
		return "gemini"
	case "ai-cli-availability":
		return "ai-cli"
	case "toolchain-git":
		return "git"
	case "toolchain-go":
		return "go"
	case "toolchain-node":
		return "node"
	case "toolchain-npm":
		return "npm"
	case "toolchain-docker":
		return "docker"
	case "toolchain-chrome":
		return "chrome"
	case "forge-gh":
		return "gh"
	default:
		return c.Category
	}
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
  zenit-ops status [--json] [--port <port>]
      1-Kommando-Überblick: Daemon-Status (PID/URL/Erreichbarkeit), registrierte
      Workspaces (inkl. Steuerer-Hub / Layer-Anzahl & Pfad-Status), aktive
      Pipelines sowie heutiger Token-/Kostenverbrauch.

  zenit-ops quickstart [pfad] [--name <name>] [--group <gruppe>] [--no-harness] [--json]
      Intelligentes 1-Kommando-Onboarding: Erkennt Multi-Repo-Ordner (>=2
      Git-Repos wie backend, frontend, zenitd, zenit-ui) und legt automatisch
      einen Steuerer-Hub Solution-Workspace (Read-Only Hub + Spoke-Repos mit
      frontend -> zenit-ui Ausnahme) an — oder registriert ein Einzel-Repo,
      initialisiert .agent/ und gibt die UI-URL aus.

  zenit-ops doctor [--json] [--port <port>] [--strict]
      Prüft Toolchain (git, go, node, npm, docker, chrome), AI-CLIs (agy,
      claude, codex, gemini), GitHub CLI (gh + Auth), Daemon & Workspaces.

  zenit-ops daemon <start|stop|restart|status|logs> [--port <port>] [--host <addr>] [--tail <n>]
      Verwaltet den Zenit Ops Hintergrund-Daemon direkt per Subcommand.

  zenit-ops open [--port <port>]
      Öffnet die Zenit Ops Web-/Desktop-UI im Browser oder App-Fenster.

  zenit-ops watch [--workspace <id>] [--run <id>] [--layer <id>] [--types <csv>] [--exclude <csv>] [--json]
      Streamt gefilterte Live-Events per SSE vom laufenden Daemon ins Terminal
      (sauberes Beenden mit Ctrl+C).

  zenit-ops completion <bash|zsh|fish|powershell>
      Generiert fertige Shell-Completion-Skripte für alle Zenit-Ops-Befehle.

  zenit-ops version [--json]
      Gibt die installierte Zenit Ops Version aus (Alias für --version).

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

  zenit-ops self-status [pfad] [--port <port>] [--strict] [--json]
      Prüft Zenit-Ops-Repository, Toolchain (Go/Node/npm/Chrome), .agent/-Harness,
      isolierten Dev-Stack (:3334/:4200), Produktiv-Daemon sowie Ziel-Binary &
      Backup (*.prev). Mit --strict Exit-Code 1 falls Repo oder Harness unvollständig.

  zenit-ops self-verify [pfad] [--fast] [--css-only] [--skip-tests] [--browser] [--browser-url <url>] [--json]
      Führt die plattformübergreifende 6-Gate-Self-Verification-Pipeline (Pure-Go
      CSS/zenit-ui-Token-Audit, ngc, Angular Build+Embed, go vet, go test -race,
      Single-Binary-Build & optionales Live-Browser-QA) ohne Bash aus.

  zenit-ops self-promote [pfad] [--target <bin>] [--port 3333] [--fast] [--skip-tests] [--skip-verify] [--browser] [--no-restart] [--rollback] [--json]
      Baut das verifizierte Single-Binary, prüft Pre-Swap-Health, sichert die
      aktive Binary als *.prev, tauscht atomar aus, startet den Daemon neu und
      rollt bei Healthcheck-Fehler automatisch zurück (--rollback zum Wiederherstellen).

  zenit-ops self-improve <aufgabe> [--path <pfad>] [--provider <id>] [--model <m>] [--effort <e>] [--max-iterations 3] [--fast] [--browser] [--browser-url <url>] [--auto-promote] [--port 3333] [--json]
      Startet den autonomen KI-Self-Improvement-Loop (Implementieren → 6-Gate-
      Verifikation → Auto-Fix → optionaler Safe Self-Promote) direkt im Terminal.

  zenit-ops mcp [--workspace <pfad>]
      Startet den nativen MCP JSON-RPC 2.0 Stdio-Server (80 Tools + native MCP
      Prompts für Code-Graph & Graph Intelligence v2/v3/v4/v5, globale Suche,
      Pipeline-Status, Git-Client, GitHub & GitLab Custom Instances inkl.
      Token-Sync & Release-Publishing, Subagent-Orchestrierung, Langzeit-Speicher,
      Handoffs, Kanban, Browser-QA & Audit, API-Studio, KI-Umgebung & Migration,
      DevStack, Git-Worktrees, Secret-Hygiene & Self-Development).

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

// --- DX Subcommands: version, status, daemon, completion, quickstart, watch ---

const (
	ansiReset  = "\x1b[0m"
	ansiBold   = "\x1b[1m"
	ansiGreen  = "\x1b[32m"
	ansiYellow = "\x1b[33m"
	ansiRed    = "\x1b[31m"
	ansiCyan   = "\x1b[36m"
	ansiDim    = "\x1b[2m"
)

func supportsColor(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func colorize(enabled bool, code, text string) string {
	if !enabled {
		return text
	}
	return code + text + ansiReset
}

func formatDoctorBadge(useColor bool, status string) string {
	switch status {
	case doctor.StatusPass:
		return colorize(useColor, ansiGreen, "[OK]      ")
	case doctor.StatusWarn:
		return colorize(useColor, ansiYellow, "[WARN]    ")
	case doctor.StatusFail:
		return colorize(useColor, ansiRed, "[FEHLT]   ")
	default:
		return "[INFO]    "
	}
}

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

func runCompletion(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, "Fehler: Shell angeben (bash, zsh, fish, powershell).")
		fmt.Fprintln(stderr, "Verwendung: zenit-ops completion <bash|zsh|fish|powershell>")
		return 2
	}
	shell := strings.ToLower(strings.TrimSpace(args[0]))
	switch shell {
	case "--help", "-h", "help":
		fmt.Fprintln(stdout, `Verwendung: zenit-ops completion <bash|zsh|fish|powershell>

Beispiele:
  Bash:       eval "$(zenit-ops completion bash)"
  Zsh:        eval "$(zenit-ops completion zsh)"
  Fish:       zenit-ops completion fish | source
  PowerShell: zenit-ops completion powershell | Out-String | Invoke-Expression`)
		return 0
	case "bash":
		fmt.Fprint(stdout, bashCompletionScript())
		return 0
	case "zsh":
		fmt.Fprint(stdout, zshCompletionScript())
		return 0
	case "fish":
		fmt.Fprint(stdout, fishCompletionScript())
		return 0
	case "powershell", "pwsh":
		fmt.Fprint(stdout, powershellCompletionScript())
		return 0
	default:
		fmt.Fprintf(stderr, "Fehler: unbekannte Shell %q (unterstützt: bash, zsh, fish, powershell).\n", args[0])
		return 2
	}
}

var allCLISubcommands = []string{
	"status", "version", "doctor", "quickstart", "daemon", "open", "watch", "completion",
	"graph", "graph-impact", "graph-health", "graph-pack", "graph-guard", "graph-export",
	"graph-history", "graph-query", "graph-contracts", "graph-api", "graph-federated",
	"graph-plan", "graph-similar", "graph-diff", "graph-bench", "graph-brief",
	"optimize", "init-ai", "migrate-agent", "agents", "quality", "review", "search",
	"handoff", "env-check", "worktree", "forge", "git", "api-routes", "audit",
	"self-status", "self-verify", "self-promote", "self-improve",
	"mcp", "mcp-config", "mcp-probe", "help",
}

func bashCompletionScript() string {
	cmds := strings.Join(allCLISubcommands, " ")
	return fmt.Sprintf(`# bash completion for zenit-ops
_zenit_ops_completions() {
    local cur prev words cword
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"

    local commands="%s"
    local global_flags="--port --host --headless --version --check-update --update --daemon --stop-daemon --daemon-status --install-autostart --uninstall-autostart --help --help-cli"

    if [[ ${COMP_CWORD} -eq 1 ]]; then
        if [[ "${cur}" == -* ]]; then
            COMPREPLY=( $(compgen -W "${global_flags}" -- "${cur}") )
        else
            COMPREPLY=( $(compgen -W "${commands}" -- "${cur}") )
        fi
        return 0
    fi

    case "${COMP_WORDS[1]}" in
        daemon)
            COMPREPLY=( $(compgen -W "start stop restart status logs --port --host --tail --json --help" -- "${cur}") )
            return 0
            ;;
        completion)
            COMPREPLY=( $(compgen -W "bash zsh fish powershell" -- "${cur}") )
            return 0
            ;;
        doctor)
            COMPREPLY=( $(compgen -W "--json --port --strict --help" -- "${cur}") )
            return 0
            ;;
        status)
            COMPREPLY=( $(compgen -W "--json --port --url --help" -- "${cur}") )
            return 0
            ;;
        quickstart)
            COMPREPLY=( $(compgen -W "--name --group --provider --no-harness --json --help" -- "${cur}") )
            return 0
            ;;
        watch)
            COMPREPLY=( $(compgen -W "--workspace --run --layer --types --exclude --agent --url --json --help" -- "${cur}") )
            return 0
            ;;
        agents)
            COMPREPLY=( $(compgen -W "list catalog install delete --path --overwrite --json --help" -- "${cur}") )
            return 0
            ;;
        worktree)
            COMPREPLY=( $(compgen -W "list create diff merge remove prune --help" -- "${cur}") )
            return 0
            ;;
        forge)
            COMPREPLY=( $(compgen -W "list add remove test detect issues prs ci status fetch pull push tag changelog release --help" -- "${cur}") )
            return 0
            ;;
        git)
            COMPREPLY=( $(compgen -W "clone init status stage unstage commit log show branches merge rebase cherry-pick revert stash remotes --help" -- "${cur}") )
            return 0
            ;;
        self-status)
            COMPREPLY=( $(compgen -W "--port --strict --json --help" -- "${cur}") )
            return 0
            ;;
        self-verify)
            COMPREPLY=( $(compgen -W "--fast --css-only --skip-tests --browser --browser-url --json --help" -- "${cur}") )
            return 0
            ;;
        self-promote)
            COMPREPLY=( $(compgen -W "--target --port --fast --skip-tests --skip-verify --browser --no-restart --rollback --json --help" -- "${cur}") )
            return 0
            ;;
        self-improve)
            COMPREPLY=( $(compgen -W "--path --provider --model --effort --max-iterations --fast --browser --browser-url --auto-promote --port --json --help" -- "${cur}") )
            return 0
            ;;
    esac

    COMPREPLY=( $(compgen -f -- "${cur}") )
}

complete -F _zenit_ops_completions zenit-ops
`, cmds)
}

func zshCompletionScript() string {
	var sb strings.Builder
	sb.WriteString(`#compdef zenit-ops

_zenit_ops() {
    local -a commands
    commands=(
        'status:Daemon-, Workspace-, Pipeline- und Kosten-Überblick'
        'version:Installierte Version ausgeben'
        'doctor:System-, Toolchain-, AI-CLI- und Workspace-Diagnose'
        'quickstart:1-Kommando-Onboarding (Single-Repo oder Steuerer-Hub Multi-Repo)'
        'daemon:Hintergrund-Daemon verwalten (start|stop|restart|status|logs)'
        'open:Zenit Ops Web-/Desktop-UI öffnen'
        'watch:Live-Events per SSE vom Daemon streamen'
        'completion:Shell-Completion-Skript generieren (bash|zsh|fish|powershell)'
        'graph:Code Knowledge Graph erzeugen'
        'graph-impact:Blast-Radius-Analyse berechnen'
        'graph-health:Architektur-Gesundheit prüfen'
        'graph-pack:Token-budgetierten Kontext packen'
        'graph-guard:Architektur-Regeln prüfen'
        'graph-export:Graph als Mermaid/DOT/Markdown exportieren'
        'graph-history:Architektur-Trend-Historie anzeigen'
        'graph-query:GQL-Abfrage gegen den Code-Graph ausführen'
        'graph-contracts:API-Contract-Drift prüfen'
        'graph-api:Frontend/Backend API-Verbindungen analysieren'
        'graph-federated:Föderierten Multi-Projekt-Graph bauen'
        'graph-plan:Deterministischen Ausführungsplan erstellen'
        'graph-similar:Semantische Ähnlichkeit und Duplikate suchen'
        'graph-diff:Strukturellen Git-Architektur-Diff berechnen'
        'graph-bench:Graph-Engine Benchmark ausführen'
        'graph-brief:Kompaktes Architektur-Briefing erzeugen'
        'optimize:1-Klick AI-Repo-Optimierung (.agent/)'
        'init-ai:Projekt-Stack erkennen und AI-Harness generieren'
        'migrate-agent:Legacy-Agent-Ordner nach .agent/ migrieren'
        'agents:Spezialisten-Subagents verwalten'
        'quality:Quality-Gate-Checks ausführen'
        'review:Diff-Review und Secret-Scan ausführen'
        'search:Cross-Repo-Code-Suche und TODO-Scanner'
        'handoff:Session-Handoff erstellen und synchronisieren'
        'env-check:.env-Drift und Secret-Hygiene prüfen'
        'worktree:Git-Worktree-Sandboxes verwalten'
        'forge:GitHub & GitLab Integration'
        'git:Vollständiger Git-Client im Terminal'
        'api-routes:HTTP-API-Routen statisch erkennen'
        'audit:Headless-Browser Lighthouse-Audit ausführen'
        'self-status:Zenit-Ops Self-Development-Status (Toolchain, Harness, Dev-Stack, Backup)'
        'self-verify:Plattformübergreifende 6-Gate-Self-Verification ausführen'
        'self-promote:Sicheres atomares Self-Promote mit Healthcheck & Auto-Rollback'
        'self-improve:Autonomer KI-Self-Improvement-Loop (Implementieren → Verify → Fix)'
        'mcp:MCP JSON-RPC 2.0 Stdio-Server starten'
        'mcp-config:MCP-Konfigurations-Snippets ausgeben'
        'mcp-probe:MCP-Server per Live-Handshake prüfen'
        'help:CLI-Kurzreferenz anzeigen'
    )

    if (( CURRENT == 2 )); then
        _describe -t commands 'zenit-ops subcommand' commands
        return
    fi

    case "${words[2]}" in
        daemon)
            _values 'daemon action' start stop restart status logs
            ;;
        completion)
            _values 'shell' bash zsh fish powershell
            ;;
        agents)
            _values 'agents action' list catalog install delete
            ;;
        worktree)
            _values 'worktree action' list create diff merge remove prune
            ;;
        forge)
            _values 'forge action' list add remove test detect issues prs ci status fetch pull push tag changelog release
            ;;
        git)
            _values 'git action' clone init status stage unstage commit log show branches merge rebase cherry-pick revert stash remotes
            ;;
        self-status)
            _values 'self-status options' --port --strict --json --help
            ;;
        self-verify)
            _values 'self-verify options' --fast --css-only --skip-tests --browser --browser-url --json --help
            ;;
        self-promote)
            _values 'self-promote options' --target --port --fast --skip-tests --skip-verify --browser --no-restart --rollback --json --help
            ;;
        self-improve)
            _values 'self-improve options' --path --provider --model --effort --max-iterations --fast --browser --browser-url --auto-promote --port --json --help
            ;;
        *)
            _files
            ;;
    esac
}

compdef _zenit_ops zenit-ops
`)
	return sb.String()
}

func fishCompletionScript() string {
	var sb strings.Builder
	sb.WriteString("# fish completion for zenit-ops\n")
	sb.WriteString("complete -c zenit-ops -f\n")
	for _, cmd := range allCLISubcommands {
		fmt.Fprintf(&sb, "complete -c zenit-ops -n '__fish_use_subcommand' -a '%s'\n", cmd)
	}
	sb.WriteString(`
# daemon subcommands
complete -c zenit-ops -n '__fish_seen_subcommand_from daemon' -a 'start stop restart status logs'
# completion shells
complete -c zenit-ops -n '__fish_seen_subcommand_from completion' -a 'bash zsh fish powershell'
# doctor flags
complete -c zenit-ops -n '__fish_seen_subcommand_from doctor' -l json -d 'JSON-Ausgabe'
complete -c zenit-ops -n '__fish_seen_subcommand_from doctor' -l port -d 'Daemon-Port'
complete -c zenit-ops -n '__fish_seen_subcommand_from doctor' -l strict -d 'Exit-Code 1 bei Fehlern'
# status flags
complete -c zenit-ops -n '__fish_seen_subcommand_from status' -l json -d 'JSON-Ausgabe'
complete -c zenit-ops -n '__fish_seen_subcommand_from status' -l port -d 'Daemon-Port'
# quickstart flags
complete -c zenit-ops -n '__fish_seen_subcommand_from quickstart' -l name -d 'Workspace-Name'
complete -c zenit-ops -n '__fish_seen_subcommand_from quickstart' -l group -d 'Workspace-Gruppe'
complete -c zenit-ops -n '__fish_seen_subcommand_from quickstart' -l no-harness -d 'Kein .agent/ Harness anlegen'
complete -c zenit-ops -n '__fish_seen_subcommand_from quickstart' -l json -d 'JSON-Ausgabe'
# watch flags
complete -c zenit-ops -n '__fish_seen_subcommand_from watch' -l workspace -d 'Workspace-ID Filter'
complete -c zenit-ops -n '__fish_seen_subcommand_from watch' -l run -d 'Pipeline-Run-ID Filter'
complete -c zenit-ops -n '__fish_seen_subcommand_from watch' -l layer -d 'Layer-ID Filter'
complete -c zenit-ops -n '__fish_seen_subcommand_from watch' -l types -d 'Kommagetrennte Event-Typen'
complete -c zenit-ops -n '__fish_seen_subcommand_from watch' -l exclude -d 'Auszuschließende Event-Typen'
complete -c zenit-ops -n '__fish_seen_subcommand_from watch' -l json -d 'JSONL-Ausgabe'
# self-status flags
complete -c zenit-ops -n '__fish_seen_subcommand_from self-status' -l port -d 'Produktiv-Daemon-Port'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-status' -l strict -d 'Exit-Code 1 falls kein Zenit-Ops-Repo oder Harness unvollständig'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-status' -l json -d 'JSON-Ausgabe'
# self-verify flags
complete -c zenit-ops -n '__fish_seen_subcommand_from self-verify' -l fast -d 'Go-Tests ohne -race ausführen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-verify' -l css-only -d 'Nur Pure-Go CSS & zenit-ui Token-Audit'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-verify' -l skip-tests -d 'Go-Tests überspringen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-verify' -l browser -d 'Live-Browser-QA aktivieren'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-verify' -l browser-url -d 'Basis-URL für Live-Browser-QA'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-verify' -l json -d 'JSON-Ausgabe'
# self-promote flags
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l target -d 'Ziel-Binary-Pfad'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l port -d 'Produktiv-Daemon-Port'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l fast -d 'Go-Tests ohne -race ausführen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l skip-tests -d 'Go-Tests überspringen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l skip-verify -d 'Verifikation überspringen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l browser -d 'Live-Browser-QA aktivieren'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l no-restart -d 'Daemon-Neustart überspringen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l rollback -d 'Vorheriges *.prev-Backup wiederherstellen'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-promote' -l json -d 'JSON-Ausgabe'
# self-improve flags
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l path -d 'Pfad zum Zenit-Ops-Repository'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l provider -d 'KI-Provider-ID'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l model -d 'KI-Modell'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l effort -d 'Reasoning-Effort'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l max-iterations -d 'Maximale Auto-Fix-Runden (1-5)'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l fast -d 'Zwischenrunden ohne -race'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l browser -d 'Live-Browser-QA aktivieren'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l browser-url -d 'Basis-URL für Live-Browser-QA'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l auto-promote -d 'Nach bestandener Verifikation automatisch promoten'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l port -d 'Produktiv-Daemon-Port'
complete -c zenit-ops -n '__fish_seen_subcommand_from self-improve' -l json -d 'JSON-Ausgabe'
`)
	return sb.String()
}

func powershellCompletionScript() string {
	quoted := make([]string, len(allCLISubcommands))
	for i, c := range allCLISubcommands {
		quoted[i] = "'" + c + "'"
	}
	return fmt.Sprintf(`# PowerShell completion for zenit-ops
Register-ArgumentCompleter -Native -CommandName zenit-ops -ScriptBlock {
    param($wordToComplete, $commandAst, $cursorPosition)

    $commands = @(%s)
    $elements = $commandAst.CommandElements
    $count = $elements.Count

    if ($count -le 1 -or ($count -eq 2 -and $wordToComplete -ne '')) {
        $commands | Where-Object { $_ -like "$wordToComplete*" } | ForEach-Object {
            [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
        }
        return
    }

    $sub = $elements[1].Extent.Text
    $subOptions = switch ($sub) {
        'daemon'       { @('start', 'stop', 'restart', 'status', 'logs', '--port', '--host', '--tail', '--json') }
        'completion'   { @('bash', 'zsh', 'fish', 'powershell') }
        'doctor'       { @('--json', '--port', '--strict', '--help') }
        'status'       { @('--json', '--port', '--url', '--help') }
        'quickstart'   { @('--name', '--group', '--provider', '--no-harness', '--json', '--help') }
        'watch'        { @('--workspace', '--run', '--layer', '--types', '--exclude', '--agent', '--url', '--json', '--help') }
        'agents'       { @('list', 'catalog', 'install', 'delete') }
        'worktree'     { @('list', 'create', 'diff', 'merge', 'remove', 'prune') }
        'forge'        { @('list', 'add', 'remove', 'test', 'detect', 'issues', 'prs', 'ci', 'status', 'fetch', 'pull', 'push', 'tag', 'changelog', 'release') }
        'git'          { @('clone', 'init', 'status', 'stage', 'unstage', 'commit', 'log', 'show', 'branches', 'merge', 'rebase', 'cherry-pick', 'revert', 'stash', 'remotes') }
        'self-status'  { @('--port', '--strict', '--json', '--help') }
        'self-verify'  { @('--fast', '--css-only', '--skip-tests', '--browser', '--browser-url', '--json', '--help') }
        'self-promote' { @('--target', '--port', '--fast', '--skip-tests', '--skip-verify', '--browser', '--no-restart', '--rollback', '--json', '--help') }
        'self-improve' { @('--path', '--provider', '--model', '--effort', '--max-iterations', '--fast', '--browser', '--browser-url', '--auto-promote', '--port', '--json', '--help') }
        default        { @('--help') }
    }

    $subOptions | Where-Object { $_ -like "$wordToComplete*" } | ForEach-Object {
        [System.Management.Automation.CompletionResult]::new($_, $_, 'ParameterValue', $_)
    }
}
`, strings.Join(quoted, ", "))
}

// QuickstartResult summarizes what `zenit-ops quickstart` registered and initialized.
type QuickstartResult struct {
	Mode              string           `json:"mode"` // "steuerer-hub" | "single-repo"
	Workspace         config.Workspace `json:"workspace"`
	AlreadyRegistered bool             `json:"alreadyRegistered"`
	HarnessCreated    []string         `json:"harnessCreated,omitempty"`
	UIURL             string           `json:"uiUrl"`
	DaemonRunning     bool             `json:"daemonRunning"`
}

type quickstartRepo struct {
	Name      string
	Path      string
	TechStack []string
	Role      string
}

func runQuickstart(args []string, stdout, stderr io.Writer, dataDir string) int {
	dirArg := "."
	pathSet := false
	customName := ""
	customGroup := ""
	customProvider := ""
	initHarness := true
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--name":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --name benötigt einen Wert.")
				return 2
			}
			i++
			customName = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--name="):
			customName = strings.TrimSpace(strings.TrimPrefix(arg, "--name="))
		case arg == "--group":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --group benötigt einen Wert.")
				return 2
			}
			i++
			customGroup = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--group="):
			customGroup = strings.TrimSpace(strings.TrimPrefix(arg, "--group="))
		case arg == "--provider":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --provider benötigt einen Wert.")
				return 2
			}
			i++
			customProvider = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--provider="):
			customProvider = strings.TrimSpace(strings.TrimPrefix(arg, "--provider="))
		case arg == "--no-harness":
			initHarness = false
		case arg == "--json":
			asJSON = true
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops quickstart [dir] [--name <name>] [--group <gruppe>] [--provider <id>] [--no-harness] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für quickstart: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", arg)
				return 2
			}
			dirArg = arg
			pathSet = true
		}
	}

	absDir, err := resolveExistingDir(dirArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	resolvedDataDir := resolveDataDir(dataDir)
	store, err := config.NewStore(resolvedDataDir)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Öffnen der Konfiguration: %v\n", err)
		return 1
	}

	wsName := customName
	if wsName == "" {
		wsName = filepath.Base(absDir)
	}

	selfIsGit := isGitRepoDir(absDir)
	childRepos := scanChildGitRepos(absDir)

	var ws config.Workspace
	mode := "single-repo"
	alreadyRegistered := false

	if !selfIsGit && len(childRepos) >= 2 {
		mode = "steuerer-hub"
		group := customGroup
		if group == "" {
			group = "Solutions"
		}
		layers := buildSteuererHubLayers(wsName, absDir, childRepos, customProvider)

		// Reuse existing solution workspace if already registered for this hub parent directory.
		for _, existing := range store.ListWorkspaces() {
			if matchesHubWorkspace(existing, absDir) {
				ws = existing
				alreadyRegistered = true
				break
			}
		}
		if !alreadyRegistered {
			ws, err = store.AddSolutionWorkspace(wsName, group, customProvider, layers)
			if err != nil {
				fmt.Fprintf(stderr, "Fehler beim Registrieren des Steuerer-Hub Workspaces: %v\n", err)
				return 1
			}
		}
	} else {
		group := customGroup
		if group == "" {
			group = "Default"
		}
		for _, existing := range store.ListWorkspaces() {
			if filepath.Clean(existing.Path) == filepath.Clean(absDir) {
				ws = existing
				alreadyRegistered = true
				break
			}
		}
		if !alreadyRegistered {
			ws, err = store.AddWorkspace(wsName, absDir, group, customProvider)
			if err != nil {
				fmt.Fprintf(stderr, "Fehler beim Registrieren des Workspaces: %v\n", err)
				return 1
			}
		}
	}

	var harnessCreated []string
	if initHarness {
		if mode == "steuerer-hub" {
			seen := make(map[string]bool)
			for _, layer := range ws.Layers {
				if isQuickstartHubRole(layer.Role) {
					continue
				}
				lp := config.ResolveLayerPath(ws.Path, layer.Path, layer.Role)
				if seen[lp] || !isDirPath(lp) {
					continue
				}
				seen[lp] = true
				if !hasHarnessOrAgent(lp) {
					if res, hErr := config.SetupHarness(lp); hErr == nil && len(res.Created) > 0 {
						harnessCreated = append(harnessCreated, fmt.Sprintf("%s (%d Dateien)", layer.ID, len(res.Created)))
					}
				}
			}
		} else if !hasHarnessOrAgent(ws.Path) {
			if res, hErr := config.SetupHarness(ws.Path); hErr == nil && len(res.Created) > 0 {
				harnessCreated = append(harnessCreated, res.Created...)
			}
		}
		if refreshed, ok := store.GetWorkspace(ws.ID); ok {
			ws = refreshed
		}
	}

	uiURL := DiscoverDaemonURL(resolvedDataDir)
	st := daemon.GetStatus(resolvedDataDir, DiscoverDaemonPort(resolvedDataDir))

	result := QuickstartResult{
		Mode:              mode,
		Workspace:         ws,
		AlreadyRegistered: alreadyRegistered,
		HarnessCreated:    harnessCreated,
		UIURL:             uiURL,
		DaemonRunning:     st.Running,
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(result); err != nil {
			fmt.Fprintf(stderr, "Fehler beim Schreiben der JSON-Ausgabe: %v\n", err)
			return 1
		}
		return 0
	}

	useColor := supportsColor(stdout)
	if mode == "steuerer-hub" {
		fmt.Fprintf(stdout, "%s %s\n", colorize(useColor, ansiGreen, "[OK]"), colorize(useColor, ansiBold, "Steuerer-Hub Multi-Repo Solution eingerichtet"))
	} else {
		fmt.Fprintf(stdout, "%s %s\n", colorize(useColor, ansiGreen, "[OK]"), colorize(useColor, ansiBold, "Workspace eingerichtet"))
	}
	fmt.Fprintf(stdout, "  Workspace:   %s (%s)\n", ws.Name, ws.ID)
	if alreadyRegistered {
		fmt.Fprintln(stdout, "  Status:      bereits registriert (wiederverwendet)")
	}
	fmt.Fprintf(stdout, "  Primärpfad:  %s\n", ws.Path)
	if len(ws.Layers) > 0 {
		fmt.Fprintf(stdout, "  Layer (%d):\n", len(ws.Layers))
		for _, l := range ws.Layers {
			reqNote := ""
			if len(l.CanRequest) > 0 {
				reqNote = fmt.Sprintf(" -> [%s]", strings.Join(l.CanRequest, ", "))
			}
			fmt.Fprintf(stdout, "    - %-12s %-12s %-14s %s%s\n", l.ID, l.Role, l.Access, l.Path, reqNote)
		}
	}
	if initHarness {
		if len(harnessCreated) > 0 {
			fmt.Fprintf(stdout, "  Harness:     .agent/ initialisiert (%s)\n", strings.Join(harnessCreated, ", "))
		} else {
			fmt.Fprintln(stdout, "  Harness:     .agent/ bereits vorhanden")
		}
	}
	fmt.Fprintf(stdout, "  Web-UI URL:  %s\n", uiURL)
	if !st.Running {
		fmt.Fprintln(stdout, "  Hinweis:     Daemon läuft nicht — starte mit `zenit-ops daemon start` oder öffne direkt mit `zenit-ops`.")
	}
	return 0
}

func matchesHubWorkspace(ws config.Workspace, hubParentDir string) bool {
	cleanParent := filepath.Clean(hubParentDir)
	for _, l := range ws.Layers {
		if isQuickstartHubRole(l.Role) && filepath.Clean(l.Path) == cleanParent {
			return true
		}
	}
	return false
}

func isQuickstartHubRole(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "orchestrator", "master", "controller", "hub":
		return true
	default:
		return false
	}
}

func isGitRepoDir(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func isDirPath(p string) bool {
	if strings.TrimSpace(p) == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func hasHarnessOrAgent(dir string) bool {
	if isDirPath(filepath.Join(dir, config.AgentDirName)) {
		return true
	}
	_, err := os.Stat(filepath.Join(dir, "AGENTS.md"))
	return err == nil
}

func scanChildGitRepos(parentDir string) []quickstartRepo {
	entries, err := os.ReadDir(parentDir)
	if err != nil {
		return nil
	}
	var repos []quickstartRepo
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		switch strings.ToLower(name) {
		case "node_modules", "vendor", "dist", "build", "target":
			continue
		}
		full := filepath.Join(parentDir, name)
		if config.IsProtectedPath(full) || !isGitRepoDir(full) {
			continue
		}
		stack := detectQuickstartTechStack(full)
		repos = append(repos, quickstartRepo{
			Name:      name,
			Path:      filepath.Clean(full),
			TechStack: stack,
			Role:      inferQuickstartRepoRole(name, stack),
		})
	}
	sort.Slice(repos, func(i, j int) bool {
		ri, rj := quickstartRoleRank(repos[i].Role), quickstartRoleRank(repos[j].Role)
		if ri != rj {
			return ri < rj
		}
		return strings.ToLower(repos[i].Name) < strings.ToLower(repos[j].Name)
	})
	return repos
}

func detectQuickstartTechStack(dir string) []string {
	var stack []string
	check := func(file, label string) {
		if _, err := os.Stat(filepath.Join(dir, file)); err == nil {
			stack = append(stack, label)
		}
	}
	check("go.mod", "Go")
	check("angular.json", "Angular")
	check("frontend/angular.json", "Angular")
	check("package.json", "Node.js")
	check("Cargo.toml", "Rust")
	check("pyproject.toml", "Python")
	check("Dockerfile", "Docker")
	return stack
}

func inferQuickstartRepoRole(name string, techStack []string) string {
	n := strings.ToLower(strings.TrimSpace(name))
	norm := strings.NewReplacer("-", "", "_", "", ".", "").Replace(n)
	if strings.Contains(n, "ui-lib") || strings.Contains(n, "-ui") || strings.HasSuffix(norm, "ui") ||
		strings.Contains(n, "design") || strings.Contains(n, "components") {
		return "ui-lib"
	}
	if norm == "zenitd" || (strings.HasSuffix(n, "d") && (strings.Contains(n, "zenit") || strings.Contains(n, "node"))) ||
		strings.Contains(n, "daemon") || strings.Contains(n, "wings") || strings.Contains(n, "agent") {
		return "daemon"
	}
	if strings.Contains(n, "worker") || strings.Contains(n, "queue") || strings.Contains(n, "job") ||
		strings.Contains(n, "cron") || strings.Contains(n, "billing") {
		return "worker"
	}
	if strings.Contains(n, "front") || strings.Contains(n, "web") || strings.Contains(n, "panel") ||
		strings.Contains(n, "client") || strings.Contains(n, "portal") {
		return "frontend"
	}
	if strings.Contains(n, "back") || strings.Contains(n, "api") || strings.Contains(n, "server") ||
		strings.Contains(n, "core") {
		return "backend"
	}
	for _, t := range techStack {
		switch t {
		case "Angular", "React", "Next.js", "Vue":
			return "frontend"
		case "Go", "Rust", "Python", "Java":
			return "backend"
		}
	}
	return "service"
}

func quickstartRoleRank(role string) int {
	switch role {
	case "backend":
		return 0
	case "frontend":
		return 1
	case "daemon":
		return 2
	case "ui-lib":
		return 3
	case "worker":
		return 4
	default:
		return 5
	}
}

func buildSteuererHubLayers(solutionName, parentDir string, repos []quickstartRepo, provider string) []config.LayerConfig {
	roleCount := make(map[string]int, len(repos))
	for _, r := range repos {
		roleCount[r.Role]++
	}

	usedIDs := map[string]bool{"steuerer": true}
	assignID := func(r quickstartRepo) string {
		candidate := ""
		switch {
		case r.Role == "ui-lib":
			candidate = strings.ToLower(sanitizeWorkspaceSlug(r.Name))
		case r.Role != "service" && roleCount[r.Role] == 1:
			candidate = r.Role
		default:
			candidate = strings.ToLower(sanitizeWorkspaceSlug(r.Name))
		}
		if candidate == "" || usedIDs[candidate] {
			candidate = strings.ToLower(sanitizeWorkspaceSlug(r.Name))
		}
		base := candidate
		for n := 2; usedIDs[candidate]; n++ {
			candidate = fmt.Sprintf("%s-%d", base, n)
		}
		usedIDs[candidate] = true
		return candidate
	}

	type assignedRepo struct {
		quickstartRepo
		id string
	}
	assigned := make([]assignedRepo, 0, len(repos))
	spokeIDs := make([]string, 0, len(repos))
	uiLibIDs := make([]string, 0, 2)
	for _, r := range repos {
		id := assignID(r)
		assigned = append(assigned, assignedRepo{quickstartRepo: r, id: id})
		spokeIDs = append(spokeIDs, id)
		if r.Role == "ui-lib" {
			uiLibIDs = append(uiLibIDs, id)
		}
	}

	hubName := strings.TrimSpace(solutionName)
	if hubName == "" {
		hubName = "Zenit"
	}

	layers := make([]config.LayerConfig, 0, len(assigned)+1)
	layers = append(layers, config.LayerConfig{
		ID:           "steuerer",
		Name:         hubName + " Steuerer (Hub)",
		Role:         "orchestrator",
		AgentProfile: "architect",
		Access:       config.AccessReadOnly,
		RolePrompt: fmt.Sprintf(
			"Du bist der zentrale Steuerer (Hub-Orchestrator) für %s. Arbeite strikt READ-ONLY, analysiere Ticket und Cross-Repo-Abhängigkeiten über alle Repos (%s) und verteile fokussierte Teilaufträge. Die Spoke-Repos kommunizieren nicht direkt untereinander (einzige Ausnahme: frontend -> ui-lib).",
			hubName, strings.Join(spokeIDs, ", "),
		),
		Path:        parentDir,
		Provider:    provider,
		UseWorktree: false,
		Triggers:    append([]string(nil), spokeIDs...),
		CanRequest:  append([]string(nil), spokeIDs...),
		MaxHops:     6,
	})

	for _, r := range assigned {
		canReq := []string{"steuerer"}
		if r.Role == "frontend" && len(uiLibIDs) > 0 {
			// Explicit Steuerer-Hub exception: frontend may request UI components directly from ui-lib (e.g. zenit-ui).
			canReq = append(append([]string(nil), uiLibIDs...), "steuerer")
		}
		contractFile := "CONTRACTS.md"
		if r.Role == "ui-lib" {
			contractFile = ""
		}
		layers = append(layers, config.LayerConfig{
			ID:               r.id,
			Name:             r.Name,
			Role:             r.Role,
			Access:           config.AccessWorktreeWrite,
			Path:             r.Path,
			Provider:         provider,
			ContractFile:     contractFile,
			UseWorktree:      true,
			Triggers:         []string{},
			CanRequest:       canReq,
			RequireApproval:  r.Role == "ui-lib",
			AutoBranchPrefix: "feat/agent-",
			MaxHops:          6,
		})
	}

	return layers
}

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
