package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codeindex"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/quality"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
)

const (
	cliWave2DefaultFederatedHops = 4
	cliWave2DefaultSearchLimit   = 100
	cliWave2DefaultTodoLimit     = 200
)

// ---------------------------------------------------------------------------
// 1. zenit-ops graph-api [path] [--federated] [--strict] [--json]
// ---------------------------------------------------------------------------

func runGraphAPI(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."
	pathSet := false
	federated := false
	strict := false
	refresh := false
	asJSON := false
	var workspaceSelectors []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--federated" || arg == "-f":
			federated = true
		case strings.HasPrefix(arg, "--federated="):
			v, err := parseCLIBoolArg(arg, "--federated=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --federated: %s\n", arg)
				return 2
			}
			federated = v
		case arg == "--workspaces" || arg == "-w":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --workspaces benötigt eine kommaseparierte Liste von Workspace-IDs.")
				return 2
			}
			i++
			workspaceSelectors = append(workspaceSelectors, splitCSVItems(args[i])...)
			federated = true
		case strings.HasPrefix(arg, "--workspaces="):
			workspaceSelectors = append(workspaceSelectors, splitCSVItems(strings.TrimPrefix(arg, "--workspaces="))...)
			federated = true
		case arg == "--strict":
			strict = true
		case strings.HasPrefix(arg, "--strict="):
			v, err := parseCLIBoolArg(arg, "--strict=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --strict: %s\n", arg)
				return 2
			}
			strict = v
		case arg == "--refresh":
			refresh = true
		case strings.HasPrefix(arg, "--refresh="):
			v, err := parseCLIBoolArg(arg, "--refresh=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --refresh: %s\n", arg)
				return 2
			}
			refresh = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := parseCLIBoolArg(arg, "--json=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-api [pfad] [--federated] [--workspaces id1,id2] [--strict] [--refresh] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph-api: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für graph-api: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	resolvedDataDir := resolveDataDir(dataDir)
	var (
		connMap codegraph.APIConnectionMap
		label   string
	)

	if len(workspaceSelectors) > 0 {
		workspaces, err := resolveWorkspacesBySelectors(resolvedDataDir, workspaceSelectors)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 1
		}
		fed, err := codegraph.BuildMultiWorkspaceGraph(workspaces, nil)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler beim Aufbau des föderierten API-Graphs: %v\n", err)
			return 1
		}
		if fed.APIConnections != nil {
			connMap = *fed.APIConnections
		} else {
			connMap = codegraph.AnalyzeFederatedAPIConnections(fed)
		}
		label = fed.WorkspaceName
	} else {
		absPath, err := resolveExistingDir(repoArg)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 1
		}
		label = absPath
		if federated {
			ws := resolveWorkspaceConfigForCLI(resolvedDataDir, absPath)
			fed, err := codegraph.BuildFederatedGraph(ws, nil)
			if err != nil {
				fmt.Fprintf(stderr, "Fehler beim Aufbau des föderierten API-Graphs: %v\n", err)
				return 1
			}
			if fed.APIConnections != nil {
				connMap = *fed.APIConnections
			} else {
				connMap = codegraph.AnalyzeFederatedAPIConnections(fed)
			}
		} else {
			g, err := loadGraphV2ForCLI(absPath, refresh)
			if err != nil {
				fmt.Fprintf(stderr, "Fehler beim Laden des Code Knowledge Graph: %v\n", err)
				return 1
			}
			connMap = codegraph.AnalyzeAPIConnections(g, absPath)
		}
	}

	strictFailed := strict && (connMap.Summary.BrokenCallCount > 0 || connMap.Summary.MethodMismatchCount > 0)

	if asJSON {
		if code := writeCLIJSON(stdout, connMap); code != 0 {
			return code
		}
		if strictFailed {
			return 1
		}
		return 0
	}

	printGraphAPIConnectionReport(stdout, label, federated, connMap)
	if strictFailed {
		return 1
	}
	return 0
}

func printGraphAPIConnectionReport(stdout io.Writer, label string, federated bool, connMap codegraph.APIConnectionMap) {
	mode := ""
	if federated {
		mode = " (Föderiert)"
	}
	s := connMap.Summary
	fmt.Fprintf(stdout, "Zenit Ops API-Connections & Drift%s: %s\n", mode, label)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  API-Coverage:       %d%% (Note %s)\n", s.CoveragePercent, fallbackDash(s.HealthGrade))
	fmt.Fprintf(stdout, "  Endpunkte:          %d | Backend-Routen: %d | Frontend-Aufrufe: %d\n",
		s.TotalEndpoints, s.TotalBackendRoutes, s.TotalFrontendCalls)
	fmt.Fprintf(stdout, "  Status:             %d gematcht | %d Methoden-Mismatches | %d defekte Aufrufe | %d ungenutzte Routen\n",
		s.MatchedCount, s.MethodMismatchCount, s.BrokenCallCount, s.UnusedRouteCount)
	if federated || s.CrossRepoConnections > 0 {
		fmt.Fprintf(stdout, "  Cross-Repo-Links:   %d\n", s.CrossRepoConnections)
	}
	if strings.TrimSpace(s.Summary) != "" {
		fmt.Fprintf(stdout, "  Zusammenfassung:    %s\n", s.Summary)
	}

	if len(s.Groups) > 0 {
		fmt.Fprintf(stdout, "\nDomain-Gruppen (%d):\n", len(s.Groups))
		for _, grp := range s.Groups {
			fmt.Fprintf(stdout, "  %-28s Endpunkte: %2d  |  OK: %2d  |  Mismatch: %2d  |  Broken: %2d  |  Unused: %2d  |  Callers: %2d\n",
				truncateCell(grp.Group, 28), grp.TotalEndpoints, grp.MatchedCount,
				grp.MethodMismatchCount, grp.BrokenCallCount, grp.UnusedRouteCount, grp.CallerCount)
		}
	}

	if len(connMap.Endpoints) == 0 {
		fmt.Fprintln(stdout, "\nKeine API-Endpunkte oder Frontend-API-Aufrufe erkannt.")
		return
	}

	fmt.Fprintf(stdout, "\nAPI-Endpunkte (%d):\n", len(connMap.Endpoints))
	for _, ep := range connMap.Endpoints {
		badge := apiStatusBadge(ep.Status)
		routeLabel := formatContractRoute(ep.Method, ep.Path)
		backendLoc := formatAPIBackendLocation(ep)
		if backendLoc != "" {
			fmt.Fprintf(stdout, "  [%-8s] %-36s (%s)\n", badge, routeLabel, backendLoc)
		} else {
			fmt.Fprintf(stdout, "  [%-8s] %s\n", badge, routeLabel)
		}
		if len(ep.BackendQueryParams) > 0 {
			fmt.Fprintf(stdout, "             Backend-Query-Params: %s\n", strings.Join(ep.BackendQueryParams, ", "))
		}
		for _, caller := range ep.FrontendCallers {
			loc := caller.File
			if caller.Line > 0 {
				loc = fmt.Sprintf("%s:%d", caller.File, caller.Line)
			}
			if strings.TrimSpace(caller.Layer) != "" {
				loc = caller.Layer + "::" + loc
			}
			extras := ""
			if len(caller.QueryParams) > 0 {
				extras += " ?[" + strings.Join(caller.QueryParams, ",") + "]"
			}
			if strings.TrimSpace(caller.Note) != "" {
				extras += " — " + caller.Note
			}
			fmt.Fprintf(stdout, "             <- %-6s %s [%s]%s\n",
				fallbackDash(strings.ToUpper(caller.Method)), loc, caller.Status, extras)
		}
		for _, d := range ep.MismatchDetails {
			fmt.Fprintf(stdout, "             ! Drift: %s\n", d)
		}
	}
}

func apiStatusBadge(status string) string {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "matched":
		return "OK"
	case "method_mismatch":
		return "MISMATCH"
	case "broken_call":
		return "BROKEN"
	case "unused_route":
		return "UNUSED"
	default:
		return strings.ToUpper(fallbackDash(status))
	}
}

func formatAPIBackendLocation(ep codegraph.APIEndpointConnection) string {
	var parts []string
	if strings.TrimSpace(ep.BackendLayer) != "" {
		parts = append(parts, ep.BackendLayer)
	}
	if strings.TrimSpace(ep.BackendFile) != "" {
		if ep.BackendLine > 0 {
			parts = append(parts, fmt.Sprintf("%s:%d", ep.BackendFile, ep.BackendLine))
		} else {
			parts = append(parts, ep.BackendFile)
		}
	}
	if strings.TrimSpace(ep.BackendHandler) != "" {
		parts = append(parts, ep.BackendHandler)
	}
	return strings.Join(parts, " · ")
}

// ---------------------------------------------------------------------------
// 2. zenit-ops graph-federated [path] [--workspaces id1,id2] [--impact <target>] [--json]
// ---------------------------------------------------------------------------

type federatedCLIOutput struct {
	*codegraph.FederatedGraphSummary
	Impact *codegraph.ImpactReport `json:"impact,omitempty"`
}

func runGraphFederated(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."
	pathSet := false
	var workspaceSelectors []string
	impactTarget := ""
	maxHops := cliWave2DefaultFederatedHops
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--workspaces" || arg == "-w":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --workspaces benötigt eine kommaseparierte Liste von Workspace-IDs.")
				return 2
			}
			i++
			workspaceSelectors = append(workspaceSelectors, splitCSVItems(args[i])...)
		case strings.HasPrefix(arg, "--workspaces="):
			workspaceSelectors = append(workspaceSelectors, splitCSVItems(strings.TrimPrefix(arg, "--workspaces="))...)
		case arg == "--impact" || arg == "-i":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --impact benötigt einen Zielknoten, Dateipfad oder eine API-Route.")
				return 2
			}
			i++
			impactTarget = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--impact="):
			impactTarget = strings.TrimSpace(strings.TrimPrefix(arg, "--impact="))
		case arg == "--hops":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --hops benötigt eine positive Ganzzahl.")
				return 2
			}
			i++
			n, err := parsePositiveIntArg(args[i])
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --hops %q (erwartet >= 1).\n", args[i])
				return 2
			}
			maxHops = n
		case strings.HasPrefix(arg, "--hops="):
			raw := strings.TrimPrefix(arg, "--hops=")
			n, err := parsePositiveIntArg(raw)
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --hops %q (erwartet >= 1).\n", raw)
				return 2
			}
			maxHops = n
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := parseCLIBoolArg(arg, "--json=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-federated [pfad] [--workspaces id1,id2] [--impact <ziel>] [--hops 4] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph-federated: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für graph-federated: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	resolvedDataDir := resolveDataDir(dataDir)
	var (
		fed *codegraph.FederatedGraphSummary
		err error
	)

	if len(workspaceSelectors) > 0 {
		workspaces, resolveErr := resolveWorkspacesBySelectors(resolvedDataDir, workspaceSelectors)
		if resolveErr != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", resolveErr)
			return 1
		}
		fed, err = codegraph.BuildMultiWorkspaceGraph(workspaces, nil)
	} else {
		absPath, dirErr := resolveExistingDir(repoArg)
		if dirErr != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", dirErr)
			return 1
		}
		ws := resolveWorkspaceConfigForCLI(resolvedDataDir, absPath)
		fed, err = codegraph.BuildFederatedGraph(ws, nil)
	}
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Aufbau des föderierten Code-Graphs: %v\n", err)
		return 1
	}

	var impactReport *codegraph.ImpactReport
	if impactTarget != "" {
		rep := codegraph.SimulateFederatedImpact(fed, impactTarget, maxHops)
		impactReport = &rep
	}

	if asJSON {
		return writeCLIJSON(stdout, federatedCLIOutput{
			FederatedGraphSummary: fed,
			Impact:                impactReport,
		})
	}

	printFederatedGraphReport(stdout, fed, impactReport)
	return 0
}

func resolveWorkspacesBySelectors(dataDir string, selectors []string) ([]config.Workspace, error) {
	if len(selectors) == 0 {
		return nil, errors.New("keine Workspaces angegeben")
	}

	var stored []config.Workspace
	cfgPath := filepath.Join(dataDir, "config.json")
	if _, err := os.Stat(cfgPath); err == nil {
		if cfgStore, err := config.NewStore(dataDir); err == nil {
			stored = cfgStore.ListWorkspaces()
		}
	}

	var out []config.Workspace
	seen := make(map[string]bool)
	addWS := func(ws config.Workspace) {
		key := strings.TrimSpace(ws.ID)
		if key == "" {
			key = filepath.Clean(ws.Path)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, ws)
	}

	for _, raw := range selectors {
		sel := strings.TrimSpace(raw)
		if sel == "" {
			continue
		}
		if sel == "*" || strings.EqualFold(sel, "all") {
			for _, ws := range stored {
				addWS(ws)
			}
			continue
		}
		matched := false
		for _, ws := range stored {
			if ws.ID == sel || strings.EqualFold(ws.Name, sel) {
				addWS(ws)
				matched = true
				break
			}
		}
		if matched {
			continue
		}
		// Fallback: allow passing existing repository directories directly in --workspaces.
		if absDir, err := resolveExistingDir(sel); err == nil {
			wsID, wsName := resolveWorkspaceIdentity(dataDir, absDir)
			addWS(config.Workspace{
				ID:   wsID,
				Name: wsName,
				Path: absDir,
			})
			continue
		}
		return nil, fmt.Errorf("Workspace %q nicht gefunden (in %s)", sel, cfgPath)
	}

	if len(out) == 0 {
		return nil, errors.New("keine gültigen Workspaces für den föderierten Graph gefunden")
	}
	return out, nil
}

func printFederatedGraphReport(stdout io.Writer, fed *codegraph.FederatedGraphSummary, impact *codegraph.ImpactReport) {
	fmt.Fprintf(stdout, "Zenit Ops Föderierter Multi-Projekt-Graph: %s (%s)\n",
		fallbackDash(fed.WorkspaceName), fallbackDash(fed.WorkspaceID))
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Layer / Projekte:   %d | Dateien: %d | Knoten: %d | Kanten: %d\n",
		fed.LayerCount, fed.TotalFiles, fed.TotalNodes, fed.TotalEdges)
	fmt.Fprintf(stdout, "  Cross-Layer-Links:  %d | Matrix-Beziehungen: %d\n",
		len(fed.CrossLayerLinks), len(fed.ProjectMatrix))
	if fed.Unified != nil && fed.Unified.Analytics != nil {
		an := fed.Unified.Analytics
		fmt.Fprintf(stdout, "  Unified Health:     %d/100 (Note %s) | Zyklen: %d\n",
			an.HealthScore, fallbackDash(an.HealthGrade), an.CycleCount)
	}

	if len(fed.Layers) > 0 {
		fmt.Fprintf(stdout, "\nLayer / Projekte (%d):\n", len(fed.Layers))
		for _, lg := range fed.Layers {
			name := strings.TrimSpace(lg.LayerName)
			if name == "" {
				name = lg.LayerID
			}
			fmt.Fprintf(stdout, "  - %-22s (%s)  Dateien: %d · Knoten: %d · Kanten: %d\n",
				name, lg.LayerID, lg.FileCount, lg.NodeCount, lg.EdgeCount)
			if strings.TrimSpace(lg.RootPath) != "" {
				fmt.Fprintf(stdout, "    Pfad: %s\n", lg.RootPath)
			}
		}
	}

	fmt.Fprintf(stdout, "\nProject Dependency Matrix (%d):\n", len(fed.ProjectMatrix))
	if len(fed.ProjectMatrix) == 0 {
		fmt.Fprintln(stdout, "  Keine Cross-Projekt-Abhängigkeiten erkannt.")
	} else {
		for _, link := range fed.ProjectMatrix {
			fmt.Fprintf(stdout, "  %s (%s)  -->  %s (%s)  [Gesamt: %d | API: %d | Imports: %d | Contracts: %d]\n",
				fallbackDash(link.FromName), link.FromLayer,
				fallbackDash(link.ToName), link.ToLayer,
				link.TotalLinks, link.APILinkCount, link.ImportLinkCount, link.ContractCount)
			if len(link.SampleEndpoints) > 0 {
				fmt.Fprintf(stdout, "      API-Beispiele:     %s\n", strings.Join(link.SampleEndpoints, ", "))
			}
			if len(link.SamplePackages) > 0 {
				fmt.Fprintf(stdout, "      Paket-Beispiele:   %s\n", strings.Join(link.SamplePackages, ", "))
			}
		}
	}

	if fed.APIConnections != nil {
		s := fed.APIConnections.Summary
		fmt.Fprintf(stdout, "\nCross-Project API-Connections:\n")
		fmt.Fprintf(stdout, "  Coverage: %d%% (Note %s) | Gematcht: %d | Mismatch: %d | Broken: %d | Unused: %d | Cross-Repo: %d\n",
			s.CoveragePercent, fallbackDash(s.HealthGrade), s.MatchedCount, s.MethodMismatchCount,
			s.BrokenCallCount, s.UnusedRouteCount, s.CrossRepoConnections)
	}

	if len(fed.CrossLayerLinks) > 0 {
		limit := min(20, len(fed.CrossLayerLinks))
		fmt.Fprintf(stdout, "\nCross-Layer Links (%d, angezeigt %d):\n", len(fed.CrossLayerLinks), limit)
		for i := 0; i < limit; i++ {
			cl := fed.CrossLayerLinks[i]
			extra := ""
			if cl.Route != "" {
				extra = " (" + cl.Route + ")"
			} else if cl.Package != "" {
				extra = " (" + cl.Package + ")"
			}
			fmt.Fprintf(stdout, "  [%s] %s  ->  %s%s\n", cl.Relation, cl.FromNode, cl.ToNode, extra)
		}
	}

	if impact != nil {
		fmt.Fprintln(stdout, "\nCross-Projekt Blast-Radius Simulation:")
		fmt.Fprintf(stdout, "  Ziel:               %s\n", strings.Join(impact.Targets, ", "))
		fmt.Fprintf(stdout, "  Risiko:             %s (Score %d/100)\n", strings.ToUpper(impact.RiskLevel), impact.RiskScore)
		fmt.Fprintf(stdout, "  Betroffen:          %d direkt | %d transitiv | %d Routen | %d Tests\n",
			impact.DirectCount, impact.TransitiveCount, len(impact.AffectedRoutes), len(impact.AffectedTests))
		if len(impact.AffectedSubsys) > 0 {
			fmt.Fprintf(stdout, "  Betroffene Layer:   %s\n", strings.Join(impact.AffectedSubsys, ", "))
		}
		if strings.TrimSpace(impact.Summary) != "" {
			fmt.Fprintf(stdout, "  Zusammenfassung:    %s\n", impact.Summary)
		}
		if len(impact.AffectedNodes) > 0 {
			limit := min(15, len(impact.AffectedNodes))
			fmt.Fprintf(stdout, "  Top betroffene Knoten (%d/%d):\n", limit, len(impact.AffectedNodes))
			for i := 0; i < limit; i++ {
				an := impact.AffectedNodes[i]
				fmt.Fprintf(stdout, "    - [Hop %d · %-10s] %s (%s)\n", an.Distance, an.ImpactKind, an.Node.ID, fallbackDash(an.Via))
			}
		}
	}
}

// ---------------------------------------------------------------------------
// 3. zenit-ops agents <list|catalog|install|delete> [args] [--path ...] [--overwrite] [--json]
// ---------------------------------------------------------------------------

type agentsListOutput struct {
	Path   string             `json:"path"`
	Count  int                `json:"count"`
	Agents []config.AgentFile `json:"agents"`
}

type agentsCatalogOutput struct {
	Count      int                       `json:"count"`
	Categories []string                  `json:"categories"`
	Templates  []config.SubagentTemplate `json:"templates"`
}

type agentsInstallOutput struct {
	Path           string                `json:"path"`
	Overwrite      bool                  `json:"overwrite"`
	InstalledCount int                   `json:"installedCount"`
	Installed      []config.SubagentSpec `json:"installed"`
}

type agentsDeleteOutput struct {
	Path    string   `json:"path"`
	Deleted []string `json:"deleted"`
}

func runAgentsCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printAgentsUsage(stdout)
		return 0
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "", "help", "--help", "-h":
		printAgentsUsage(stdout)
		return 0
	case "list", "ls":
		return runAgentsList(args[1:], stdout, stderr)
	case "catalog":
		return runAgentsCatalog(args[1:], stdout, stderr)
	case "install", "add":
		return runAgentsInstall(args[1:], stdout, stderr)
	case "delete", "rm", "remove":
		return runAgentsDelete(args[1:], stdout, stderr)
	default:
		if strings.HasPrefix(sub, "-") {
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für agents: %s\n", sub)
			return 2
		}
		fmt.Fprintf(stderr, "Fehler: unbekannter agents-Unterbefehl %q (verfügbar: list, catalog, install, delete).\n", sub)
		return 2
	}
}

func printAgentsUsage(w io.Writer) {
	fmt.Fprintln(w, "Zenit Ops Subagents CLI (.agent/agents/*.md & 12 Built-in-Spezialisten)")
	fmt.Fprintln(w, "=======================================================================")
	fmt.Fprintln(w, "Verwendung:")
	fmt.Fprintln(w, "  zenit-ops agents list [pfad] [--path <pfad>] [--json]")
	fmt.Fprintln(w, "      Installierte Subagents im Workspace auflisten")
	fmt.Fprintln(w, "  zenit-ops agents catalog [--category <kat>] [--recommended] [--path <pfad>] [--json]")
	fmt.Fprintln(w, "      Alle 12 kuratierten Spezialisten-Vorlagen anzeigen")
	fmt.Fprintln(w, "  zenit-ops agents install <id|all|recommended> [id2...] [--path <pfad>] [--overwrite] [--json]")
	fmt.Fprintln(w, "      Einzelne oder mehrere Spezialisten-Vorlagen installieren")
	fmt.Fprintln(w, "  zenit-ops agents delete <id> [id2...] [--path <pfad>] [--json]")
	fmt.Fprintln(w, "      Installierten Subagent aus .agent/agents/ entfernen")
}

func runAgentsList(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--path" || arg == "-p":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --path benötigt ein Verzeichnis.")
				return 2
			}
			i++
			repoArg = args[i]
			pathSet = true
		case strings.HasPrefix(arg, "--path="):
			repoArg = strings.TrimPrefix(arg, "--path=")
			pathSet = true
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := parseCLIBoolArg(arg, "--json=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops agents list [pfad] [--path <pfad>] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für agents list: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für agents list: %s\n", arg)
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

	agents, err := config.ListSubagents(absPath)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Auflisten der Subagents: %v\n", err)
		return 1
	}

	if asJSON {
		return writeCLIJSON(stdout, agentsListOutput{
			Path:   absPath,
			Count:  len(agents),
			Agents: agents,
		})
	}

	fmt.Fprintf(stdout, "Zenit Ops Subagents: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Installiert: %d Subagent(s)\n", len(agents))

	if len(agents) == 0 {
		fmt.Fprintln(stdout, "\n  Keine Subagents in .agent/agents/ gefunden.")
		fmt.Fprintln(stdout, "  Tipp: zenit-ops agents catalog  |  zenit-ops agents install recommended")
		return 0
	}

	fmt.Fprintln(stdout)
	for _, a := range agents {
		if a.Spec != nil {
			s := a.Spec
			builtinTag := ""
			if s.Builtin {
				builtinTag = " [BUILTIN]"
			}
			wtTag := ""
			if s.Worktree {
				wtTag = " [WORKTREE]"
			}
			fmt.Fprintf(stdout, "  %-24s %-12s %-15s %s%s%s\n",
				s.ID, fallbackDash(s.Category), fallbackDash(s.Access), fallbackDash(s.Title), builtinTag, wtTag)
			fmt.Fprintf(stdout, "    Datei: %s  |  Tier: %s  |  Modell: %s\n",
				a.Path, fallbackDash(s.Tier), fallbackDash(s.Model))
			if strings.TrimSpace(s.Description) != "" {
				fmt.Fprintf(stdout, "    %s\n", s.Description)
			}
		} else {
			fmt.Fprintf(stdout, "  %-24s %s\n", a.Name, a.Path)
		}
	}
	return 0
}

func runAgentsCatalog(args []string, stdout, stderr io.Writer) int {
	categoryFilter := ""
	onlyRecommended := false
	repoArg := ""
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--category" || arg == "-c":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --category benötigt eine Kategorie (z. B. security, quality, performance, ui, api).")
				return 2
			}
			i++
			categoryFilter = strings.ToLower(strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "--category="):
			categoryFilter = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(arg, "--category=")))
		case arg == "--recommended" || arg == "-r":
			onlyRecommended = true
		case strings.HasPrefix(arg, "--recommended="):
			v, err := parseCLIBoolArg(arg, "--recommended=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --recommended: %s\n", arg)
				return 2
			}
			onlyRecommended = v
		case arg == "--path" || arg == "-p":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --path benötigt ein Verzeichnis.")
				return 2
			}
			i++
			repoArg = args[i]
		case strings.HasPrefix(arg, "--path="):
			repoArg = strings.TrimPrefix(arg, "--path=")
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := parseCLIBoolArg(arg, "--json=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops agents catalog [--category <kat>] [--recommended] [--path <pfad>] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für agents catalog: %s\n", arg)
			return 2
		default:
			if repoArg != "" {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für agents catalog: %s\n", arg)
				return 2
			}
			repoArg = arg
		}
	}

	installedSet := make(map[string]bool)
	if strings.TrimSpace(repoArg) != "" {
		absPath, err := resolveExistingDir(repoArg)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 1
		}
		if existing, err := config.ListSubagents(absPath); err == nil {
			for _, a := range existing {
				if a.Spec != nil && a.Spec.ID != "" {
					installedSet[a.Spec.ID] = true
				}
			}
		}
	}

	all := config.BuiltinSubagentCatalog()
	filtered := make([]config.SubagentTemplate, 0, len(all))
	for _, tpl := range all {
		if categoryFilter != "" && !strings.EqualFold(tpl.Category, categoryFilter) {
			continue
		}
		if onlyRecommended && !tpl.Recommended {
			continue
		}
		filtered = append(filtered, tpl)
	}

	if asJSON {
		return writeCLIJSON(stdout, agentsCatalogOutput{
			Count:      len(filtered),
			Categories: config.SubagentCategories(),
			Templates:  filtered,
		})
	}

	fmt.Fprintf(stdout, "Zenit Ops Subagent-Katalog (%d/%d Vorlagen)\n", len(filtered), len(all))
	fmt.Fprintln(stdout, "================================================================")
	if len(filtered) == 0 {
		fmt.Fprintln(stdout, "  Keine passenden Vorlagen für die gewählten Filter gefunden.")
		return 0
	}

	for _, tpl := range filtered {
		recTag := ""
		if tpl.Recommended {
			recTag = " [EMPFOHLEN]"
		}
		instTag := ""
		if installedSet[tpl.ID] {
			instTag = " [INSTALLIERT]"
		}
		fmt.Fprintf(stdout, "  %-24s [%-12s] %-15s %s%s%s\n",
			tpl.ID, tpl.Category, tpl.Spec.Access, tpl.Title, recTag, instTag)
		fmt.Fprintf(stdout, "    %s\n", tpl.Description)
	}
	fmt.Fprintln(stdout, "\n  Installieren: zenit-ops agents install <id|recommended|all> [--path <pfad>] [--overwrite]")
	return 0
}

func runAgentsInstall(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	overwrite := false
	asJSON := false
	var requested []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--path" || arg == "-p":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --path benötigt ein Verzeichnis.")
				return 2
			}
			i++
			repoArg = args[i]
		case strings.HasPrefix(arg, "--path="):
			repoArg = strings.TrimPrefix(arg, "--path=")
		case arg == "--overwrite":
			overwrite = true
		case strings.HasPrefix(arg, "--overwrite="):
			v, err := parseCLIBoolArg(arg, "--overwrite=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --overwrite: %s\n", arg)
				return 2
			}
			overwrite = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := parseCLIBoolArg(arg, "--json=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops agents install <id|all|recommended> [id2...] [--path <pfad>] [--overwrite] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für agents install: %s\n", arg)
			return 2
		default:
			requested = append(requested, splitCSVItems(arg)...)
		}
	}

	if len(requested) == 0 {
		fmt.Fprintln(stderr, "Fehler: mindestens eine Vorlagen-ID ist erforderlich (z. B. security-auditor, recommended oder all).")
		return 2
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	var installed []config.SubagentSpec
	singleID := len(requested) == 1 && !strings.EqualFold(requested[0], "all") && requested[0] != "*" && !strings.EqualFold(requested[0], "recommended")
	if singleID {
		spec, err := config.InstallSubagentTemplate(absPath, requested[0], overwrite)
		if err != nil {
			if errors.Is(err, config.ErrSubagentExists) {
				fmt.Fprintf(stderr, "Fehler: Subagent %q existiert bereits (nutze --overwrite zum Überschreiben).\n", requested[0])
				return 1
			}
			fmt.Fprintf(stderr, "Fehler beim Installieren des Subagents: %v\n", err)
			return 1
		}
		installed = []config.SubagentSpec{spec}
	} else {
		specs, err := config.InstallSubagentBundle(absPath, requested, overwrite)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler beim Installieren der Subagent-Vorlagen: %v\n", err)
			return 1
		}
		installed = specs
	}

	if asJSON {
		return writeCLIJSON(stdout, agentsInstallOutput{
			Path:           absPath,
			Overwrite:      overwrite,
			InstalledCount: len(installed),
			Installed:      installed,
		})
	}

	fmt.Fprintf(stdout, "Zenit Ops Subagents installiert (%s): %d neu/aktualisiert\n", absPath, len(installed))
	if len(installed) == 0 {
		fmt.Fprintln(stdout, "  Alle ausgewählten Vorlagen waren bereits installiert (nutze --overwrite zum Überschreiben).")
		return 0
	}
	for _, s := range installed {
		fmt.Fprintf(stdout, "  + %-24s (%s) -> %s\n", s.ID, fallbackDash(s.Access), fallbackDash(s.Path))
	}
	return 0
}

func runAgentsDelete(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	asJSON := false
	var targets []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--path" || arg == "-p":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --path benötigt ein Verzeichnis.")
				return 2
			}
			i++
			repoArg = args[i]
		case strings.HasPrefix(arg, "--path="):
			repoArg = strings.TrimPrefix(arg, "--path=")
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := parseCLIBoolArg(arg, "--json=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops agents delete <id> [id2...] [--path <pfad>] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für agents delete: %s\n", arg)
			return 2
		default:
			targets = append(targets, splitCSVItems(arg)...)
		}
	}

	if len(targets) == 0 {
		fmt.Fprintln(stderr, "Fehler: mindestens eine Subagent-ID ist erforderlich (Verwendung: zenit-ops agents delete <id> [--path <pfad>]).")
		return 2
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	deleted := make([]string, 0, len(targets))
	for _, id := range targets {
		if err := config.DeleteSubagentSpec(absPath, id); err != nil {
			fmt.Fprintf(stderr, "Fehler beim Löschen von Subagent %q: %v\n", id, err)
			return 1
		}
		deleted = append(deleted, id)
	}

	if asJSON {
		return writeCLIJSON(stdout, agentsDeleteOutput{
			Path:    absPath,
			Deleted: deleted,
		})
	}

	for _, id := range deleted {
		fmt.Fprintf(stdout, "Subagent gelöscht: %s (%s)\n", id, absPath)
	}
	return 0
}

// ---------------------------------------------------------------------------
// 4. zenit-ops quality [path] [--strict] [--json]
// ---------------------------------------------------------------------------

func runQualityCommand(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."
	pathSet := false
	layerFilter := ""
	strict := false
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--layer" || arg == "-l":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --layer benötigt eine Layer-ID.")
				return 2
			}
			i++
			layerFilter = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--layer="):
			layerFilter = strings.TrimSpace(strings.TrimPrefix(arg, "--layer="))
		case arg == "--strict":
			strict = true
		case strings.HasPrefix(arg, "--strict="):
			v, err := parseCLIBoolArg(arg, "--strict=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --strict: %s\n", arg)
				return 2
			}
			strict = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := parseCLIBoolArg(arg, "--json=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops quality [pfad] [--layer <id>] [--strict] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für quality: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für quality: %s\n", arg)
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
	ws := resolveWorkspaceConfigForCLI(resolvedDataDir, absPath)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	rep, err := quality.RunWorkspace(ctx, resolvedDataDir, ws, layerFilter)
	if err != nil {
		if rep != nil && asJSON {
			_ = writeCLIJSON(stdout, rep)
		}
		fmt.Fprintf(stderr, "Fehler beim Ausführen der Quality-Gate-Checks: %v\n", err)
		return 1
	}

	strictFailed := strict && (!rep.Passed || rep.FailedChecks > 0)

	if asJSON {
		if code := writeCLIJSON(stdout, rep); code != 0 {
			return code
		}
		if strictFailed {
			return 1
		}
		return 0
	}

	printQualityReport(stdout, absPath, rep)
	if strictFailed {
		return 1
	}
	return 0
}

func printQualityReport(stdout io.Writer, absPath string, rep *quality.Report) {
	status := "BESTANDEN"
	if !rep.Passed || rep.FailedChecks > 0 {
		status = "FEHLGESCHLAGEN"
	}
	fmt.Fprintf(stdout, "Zenit Ops Quality Gate: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Status:   %s\n", status)
	fmt.Fprintf(stdout, "  Checks:   %d/%d bestanden | Fehlgeschlagen: %d | Dauer: %.2fs\n",
		rep.PassedChecks, rep.TotalChecks, rep.FailedChecks, rep.DurationSec)

	if len(rep.Checks) == 0 {
		fmt.Fprintln(stdout, "\n  Keine automatischen Quality-Checks erkannt (Tipp: .agent/quality.json anlegen).")
		return
	}

	fmt.Fprintln(stdout)
	for _, c := range rep.Checks {
		badge := "PASS"
		if !c.Passed {
			badge = "FAIL"
		}
		fmt.Fprintf(stdout, "  [%-4s] %-22s (%.2fs · Exit %d)  $ %s\n",
			badge, c.Name, c.DurationSec, c.ExitCode, c.Command)
		if !c.Passed && strings.TrimSpace(c.Output) != "" {
			lines := strings.Split(strings.TrimSpace(c.Output), "\n")
			start := 0
			if len(lines) > 15 {
				start = len(lines) - 15
				fmt.Fprintf(stdout, "         ... (%d vorherige Zeilen gekürzt)\n", start)
			}
			for _, ln := range lines[start:] {
				fmt.Fprintf(stdout, "         %s\n", ln)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// 5. zenit-ops review [path] [--scope working|staged|range:...] [--strict] [--json]
// ---------------------------------------------------------------------------

func runReviewCommand(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."
	pathSet := false
	scope := "working"
	layerFilter := ""
	strict := false
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--scope" || arg == "-s":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --scope benötigt 'working', 'staged' oder 'range:<refA>..<refB>'.")
				return 2
			}
			i++
			scope = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--scope="):
			scope = strings.TrimSpace(strings.TrimPrefix(arg, "--scope="))
		case arg == "--layer" || arg == "-l":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --layer benötigt eine Layer-ID.")
				return 2
			}
			i++
			layerFilter = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--layer="):
			layerFilter = strings.TrimSpace(strings.TrimPrefix(arg, "--layer="))
		case arg == "--strict":
			strict = true
		case strings.HasPrefix(arg, "--strict="):
			v, err := parseCLIBoolArg(arg, "--strict=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --strict: %s\n", arg)
				return 2
			}
			strict = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := parseCLIBoolArg(arg, "--json=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops review [pfad] [--scope working|staged|range:<refA>..<refB>] [--layer <id>] [--strict] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für review: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für review: %s\n", arg)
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
	ws := resolveWorkspaceConfigForCLI(resolvedDataDir, absPath)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	rep, _, err := reviewer.ScanWorkspaceWithOptions(ctx, ws, reviewer.ScanOptions{
		LayerFilter: layerFilter,
		Scope:       scope,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Diff- & Security-Review: %v\n", err)
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "scope") || strings.Contains(lower, "range") {
			return 2
		}
		return 1
	}

	strictFailed := strict && rep.CriticalCount > 0

	if asJSON {
		if code := writeCLIJSON(stdout, rep); code != 0 {
			return code
		}
		if strictFailed {
			return 1
		}
		return 0
	}

	printReviewReport(stdout, absPath, rep)
	if strictFailed {
		return 1
	}
	return 0
}

func printReviewReport(stdout io.Writer, absPath string, rep reviewer.Report) {
	safeLabel := "JA"
	if !rep.SafeToCommit {
		safeLabel = "NEIN (kritische Findings erkannt!)"
	}
	fmt.Fprintf(stdout, "Zenit Ops Diff- & Security-Review: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Scope:            %s | Repos: %d\n", fallbackDash(rep.Scope), rep.ScannedRepos)
	fmt.Fprintf(stdout, "  Änderungen:       %d Datei(en) (+%d / -%d Zeilen)\n", rep.ChangedFiles, rep.Additions, rep.Deletions)
	fmt.Fprintf(stdout, "  Safe to Commit:   %s\n", safeLabel)
	fmt.Fprintf(stdout, "  Findings:         %d (Critical: %d | Warning: %d | Info: %d)\n",
		len(rep.Findings), rep.CriticalCount, rep.WarningCount, rep.InfoCount)
	if strings.TrimSpace(rep.SuggestedCommit) != "" {
		fmt.Fprintf(stdout, "  Commit-Vorschlag: %s\n", rep.SuggestedCommit)
	}

	if len(rep.Findings) == 0 {
		fmt.Fprintln(stdout, "\n  Keine Sicherheits- oder Qualitäts-Findings erkannt.")
		return
	}

	fmt.Fprintf(stdout, "\nFindings (%d):\n", len(rep.Findings))
	for _, f := range rep.Findings {
		loc := f.File
		if f.Line > 0 {
			loc = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		fmt.Fprintf(stdout, "  [%-8s] (%s) %s — %s\n",
			strings.ToUpper(fallbackDash(f.Severity)), fallbackDash(f.Category), loc, f.Message)
		if strings.TrimSpace(f.Snippet) != "" {
			fmt.Fprintf(stdout, "             %s\n", f.Snippet)
		}
	}
}

// ---------------------------------------------------------------------------
// 6. zenit-ops search <query> [path] [--regex] [--case] [--glob <pattern>] [--todos] [--json]
// ---------------------------------------------------------------------------

type searchCLIOutput struct {
	Mode          string                  `json:"mode"`
	Query         string                  `json:"query,omitempty"`
	Path          string                  `json:"path"`
	Regex         bool                    `json:"regex,omitempty"`
	CaseSensitive bool                    `json:"caseSensitive,omitempty"`
	Glob          string                  `json:"glob,omitempty"`
	Count         int                     `json:"count"`
	Matches       []codeindex.SearchMatch `json:"matches,omitempty"`
	Todos         []codeindex.TodoItem    `json:"todos,omitempty"`
}

func runSearchCommand(args []string, stdout, stderr io.Writer, dataDir string) int {
	var (
		useRegex      bool
		caseSensitive bool
		pathGlob      string
		todosMode     bool
		asJSON        bool
		limit         int
		contextLines  int
		repoArg       string
		pathExplicit  bool
		positional    []string
	)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--regex" || arg == "-E":
			useRegex = true
		case strings.HasPrefix(arg, "--regex="):
			v, err := parseCLIBoolArg(arg, "--regex=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --regex: %s\n", arg)
				return 2
			}
			useRegex = v
		case arg == "--case" || arg == "-c" || arg == "--case-sensitive":
			caseSensitive = true
		case strings.HasPrefix(arg, "--case="):
			v, err := parseCLIBoolArg(arg, "--case=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --case: %s\n", arg)
				return 2
			}
			caseSensitive = v
		case strings.HasPrefix(arg, "--case-sensitive="):
			v, err := parseCLIBoolArg(arg, "--case-sensitive=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --case-sensitive: %s\n", arg)
				return 2
			}
			caseSensitive = v
		case arg == "--glob" || arg == "-g":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --glob benötigt ein Dateimuster (z. B. *.go oder src/**/*.ts).")
				return 2
			}
			i++
			pathGlob = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--glob="):
			pathGlob = strings.TrimSpace(strings.TrimPrefix(arg, "--glob="))
		case arg == "--todos" || arg == "-t":
			todosMode = true
		case strings.HasPrefix(arg, "--todos="):
			v, err := parseCLIBoolArg(arg, "--todos=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --todos: %s\n", arg)
				return 2
			}
			todosMode = v
		case arg == "--limit" || arg == "-l":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --limit benötigt eine positive Ganzzahl.")
				return 2
			}
			i++
			n, err := parsePositiveIntArg(args[i])
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiges Limit %q (erwartet >= 1).\n", args[i])
				return 2
			}
			limit = n
		case strings.HasPrefix(arg, "--limit="):
			raw := strings.TrimPrefix(arg, "--limit=")
			n, err := parsePositiveIntArg(raw)
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiges Limit %q (erwartet >= 1).\n", raw)
				return 2
			}
			limit = n
		case arg == "--context" || arg == "-C":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --context benötigt eine Ganzzahl >= 0.")
				return 2
			}
			i++
			n, err := parseNonNegIntArg(args[i])
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --context %q (erwartet >= 0).\n", args[i])
				return 2
			}
			contextLines = n
		case strings.HasPrefix(arg, "--context="):
			raw := strings.TrimPrefix(arg, "--context=")
			n, err := parseNonNegIntArg(raw)
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --context %q (erwartet >= 0).\n", raw)
				return 2
			}
			contextLines = n
		case arg == "--path" || arg == "-p":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --path benötigt ein Verzeichnis.")
				return 2
			}
			i++
			repoArg = args[i]
			pathExplicit = true
		case strings.HasPrefix(arg, "--path="):
			repoArg = strings.TrimPrefix(arg, "--path=")
			pathExplicit = true
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := parseCLIBoolArg(arg, "--json=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops search <query> [pfad] [--regex] [--case] [--glob <muster>] [--todos] [--limit N] [--context N] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für search: %s\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	query := ""
	if !pathExplicit {
		repoArg = "."
	}

	if todosMode {
		switch len(positional) {
		case 0:
		case 1:
			if !pathExplicit && isExistingDirPath(positional[0]) {
				repoArg = positional[0]
			} else {
				query = strings.TrimSpace(positional[0])
			}
		case 2:
			if pathExplicit {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für search --todos: %s\n", positional[1])
				return 2
			}
			if isExistingDirPath(positional[0]) && !isExistingDirPath(positional[1]) {
				repoArg = positional[0]
				query = strings.TrimSpace(positional[1])
			} else {
				query = strings.TrimSpace(positional[0])
				repoArg = positional[1]
			}
		default:
			fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für search --todos: %s\n", positional[2])
			return 2
		}
	} else {
		switch len(positional) {
		case 0:
			fmt.Fprintln(stderr, "Fehler: Suchbegriff oder --todos erforderlich. Verwendung: zenit-ops search <query> [pfad] [--regex] [--case] [--glob <muster>] [--todos] [--json]")
			return 2
		case 1:
			query = strings.TrimSpace(positional[0])
		case 2:
			if pathExplicit {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für search: %s\n", positional[1])
				return 2
			}
			query = strings.TrimSpace(positional[0])
			repoArg = positional[1]
		default:
			fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für search: %s\n", positional[2])
			return 2
		}
		if query == "" {
			fmt.Fprintln(stderr, "Fehler: Suchbegriff darf nicht leer sein.")
			return 2
		}
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	resolvedDataDir := resolveDataDir(dataDir)
	ws := resolveWorkspaceConfigForCLI(resolvedDataDir, absPath)
	targets := resolveSearchTargetsForCLI(ws)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if todosMode {
		todoLimit := limit
		if todoLimit <= 0 {
			todoLimit = cliWave2DefaultTodoLimit
		}
		todos, err := codeindex.ScanTodos(ctx, targets, todoLimit)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler beim TODO-Scan: %v\n", err)
			return 1
		}
		filtered, err := filterCLITodos(todos, query, pathGlob, useRegex, caseSensitive)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler in Suchmuster: %v\n", err)
			return 2
		}
		if asJSON {
			return writeCLIJSON(stdout, searchCLIOutput{
				Mode:          "todos",
				Query:         query,
				Path:          absPath,
				Regex:         useRegex,
				CaseSensitive: caseSensitive,
				Glob:          pathGlob,
				Count:         len(filtered),
				Todos:         filtered,
			})
		}
		printSearchTodosReport(stdout, absPath, len(targets) > 1, query, pathGlob, filtered)
		return 0
	}

	searchLimit := limit
	if searchLimit <= 0 {
		searchLimit = cliWave2DefaultSearchLimit
	}
	matches, err := codeindex.SearchReposWithOptions(ctx, targets, codeindex.SearchOptions{
		Query:         query,
		Limit:         searchLimit,
		Regex:         useRegex,
		CaseSensitive: caseSensitive,
		PathGlob:      pathGlob,
		ContextLines:  contextLines,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Fehler bei der Code-Suche: %v\n", err)
		if strings.Contains(strings.ToLower(err.Error()), "regex") {
			return 2
		}
		return 1
	}

	if asJSON {
		return writeCLIJSON(stdout, searchCLIOutput{
			Mode:          "search",
			Query:         query,
			Path:          absPath,
			Regex:         useRegex,
			CaseSensitive: caseSensitive,
			Glob:          pathGlob,
			Count:         len(matches),
			Matches:       matches,
		})
	}

	printSearchMatchesReport(stdout, absPath, len(targets) > 1, query, pathGlob, useRegex, caseSensitive, matches)
	return 0
}

func resolveSearchTargetsForCLI(ws config.Workspace) []codeindex.RepoTarget {
	if len(ws.Layers) == 0 {
		name := strings.TrimSpace(ws.Name)
		if name == "" {
			name = "main"
		}
		return []codeindex.RepoTarget{
			{
				LayerID:   "main",
				LayerName: name,
				RepoPath:  ws.Path,
			},
		}
	}

	seen := make(map[string]bool, len(ws.Layers))
	targets := make([]codeindex.RepoTarget, 0, len(ws.Layers))
	for _, l := range ws.Layers {
		resolved := config.ResolveLayerPath(ws.Path, l.Path, l.Role)
		if resolved == "" {
			continue
		}
		clean := filepath.Clean(resolved)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		name := strings.TrimSpace(l.Name)
		if name == "" {
			name = l.ID
		}
		targets = append(targets, codeindex.RepoTarget{
			LayerID:   l.ID,
			LayerName: name,
			RepoPath:  clean,
		})
	}
	if len(targets) == 0 {
		return []codeindex.RepoTarget{
			{
				LayerID:   "main",
				LayerName: fallbackDash(ws.Name),
				RepoPath:  ws.Path,
			},
		}
	}
	return targets
}

func filterCLITodos(items []codeindex.TodoItem, query, pathGlob string, useRegex, caseSensitive bool) ([]codeindex.TodoItem, error) {
	if strings.TrimSpace(query) == "" && strings.TrimSpace(pathGlob) == "" {
		if items == nil {
			return []codeindex.TodoItem{}, nil
		}
		return items, nil
	}

	var re *regexp.Regexp
	q := strings.TrimSpace(query)
	if q != "" && useRegex {
		pat := q
		if !caseSensitive && !strings.HasPrefix(pat, "(?i)") {
			pat = "(?i)" + pat
		}
		var err error
		re, err = regexp.Compile(pat)
		if err != nil {
			return nil, fmt.Errorf("ungültiger Regex %q: %w", query, err)
		}
	}

	glob := strings.TrimSpace(strings.ReplaceAll(pathGlob, "\\", "/"))
	glob = strings.TrimPrefix(strings.TrimPrefix(glob, "./"), "/")
	var globRe *regexp.Regexp
	globHasSlash := strings.Contains(glob, "/")
	if glob != "" {
		globRe = compileCLIGlobRegex(glob)
	}

	qLower := strings.ToLower(q)
	out := make([]codeindex.TodoItem, 0, len(items))
	for _, item := range items {
		if globRe != nil {
			rel := filepath.ToSlash(item.File)
			matched := false
			if globHasSlash {
				matched = globRe.MatchString(rel)
			} else {
				matched = globRe.MatchString(path.Base(rel)) || globRe.MatchString(rel)
			}
			if !matched {
				continue
			}
		}
		if q != "" {
			haystack := item.Kind + " " + item.File + " " + item.Text
			if re != nil {
				if !re.MatchString(haystack) {
					continue
				}
			} else if caseSensitive {
				if !strings.Contains(haystack, q) {
					continue
				}
			} else {
				if !strings.Contains(strings.ToLower(haystack), qLower) {
					continue
				}
			}
		}
		out = append(out, item)
	}
	return out, nil
}

func compileCLIGlobRegex(glob string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch c {
		case '*':
			if i+1 < len(glob) && glob[i+1] == '*' {
				if i+2 < len(glob) && glob[i+2] == '/' {
					b.WriteString("(?:.*/)?")
					i += 2
				} else {
					b.WriteString(".*")
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil
	}
	return re
}

func printSearchMatchesReport(stdout io.Writer, absPath string, multiLayer bool, query, pathGlob string, useRegex, caseSensitive bool, matches []codeindex.SearchMatch) {
	fmt.Fprintf(stdout, "Zenit Ops Code-Suche: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	var opts []string
	if useRegex {
		opts = append(opts, "regex")
	}
	if caseSensitive {
		opts = append(opts, "case-sensitive")
	}
	if pathGlob != "" {
		opts = append(opts, "glob="+pathGlob)
	}
	optSuffix := ""
	if len(opts) > 0 {
		optSuffix = " (" + strings.Join(opts, ", ") + ")"
	}
	fmt.Fprintf(stdout, "  Suche:    %q%s\n", query, optSuffix)
	fmt.Fprintf(stdout, "  Treffer:  %d\n", len(matches))

	if len(matches) == 0 {
		fmt.Fprintln(stdout, "\n  Keine Treffer gefunden.")
		return
	}

	fmt.Fprintln(stdout)
	for _, m := range matches {
		prefix := ""
		if multiLayer && m.LayerName != "" {
			prefix = "[" + m.LayerName + "] "
		}
		for idx, before := range m.Before {
			ln := m.Line - len(m.Before) + idx
			fmt.Fprintf(stdout, "  %s%s:%d- %s\n", prefix, m.File, ln, before)
		}
		fmt.Fprintf(stdout, "  %s%s:%d: %s\n", prefix, m.File, m.Line, m.Text)
		for idx, after := range m.After {
			ln := m.Line + idx + 1
			fmt.Fprintf(stdout, "  %s%s:%d- %s\n", prefix, m.File, ln, after)
		}
	}
}

func printSearchTodosReport(stdout io.Writer, absPath string, multiLayer bool, query, pathGlob string, todos []codeindex.TodoItem) {
	fmt.Fprintf(stdout, "Zenit Ops TODO/FIXME-Scanner: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	counts := map[string]int{}
	for _, t := range todos {
		counts[strings.ToUpper(t.Kind)]++
	}
	fmt.Fprintf(stdout, "  Gefunden: %d (TODO: %d | FIXME: %d | HACK: %d | BUG: %d)\n",
		len(todos), counts["TODO"], counts["FIXME"], counts["HACK"], counts["BUG"])
	if query != "" || pathGlob != "" {
		fmt.Fprintf(stdout, "  Filter:   query=%q glob=%q\n", query, pathGlob)
	}

	if len(todos) == 0 {
		fmt.Fprintln(stdout, "\n  Keine TODO/FIXME/HACK/BUG-Marker gefunden.")
		return
	}

	fmt.Fprintln(stdout)
	for _, t := range todos {
		prefix := ""
		if multiLayer && t.LayerName != "" {
			prefix = "[" + t.LayerName + "] "
		}
		fmt.Fprintf(stdout, "  [%-5s] %s%s:%d — %s\n",
			strings.ToUpper(fallbackDash(t.Kind)), prefix, t.File, t.Line, t.Text)
	}
}

// ---------------------------------------------------------------------------
// Shared parsing helpers
// ---------------------------------------------------------------------------

func parseCLIBoolArg(arg, prefix string) (bool, error) {
	raw := strings.TrimSpace(strings.TrimPrefix(arg, prefix))
	switch strings.ToLower(raw) {
	case "true", "1", "yes":
		return true, nil
	case "false", "0", "no":
		return false, nil
	default:
		return false, fmt.Errorf("invalid boolean %q", raw)
	}
}

func parsePositiveIntArg(raw string) (int, error) {
	var n int
	if _, err := fmt.Sscanf(strings.TrimSpace(raw), "%d", &n); err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid positive integer %q", raw)
	}
	if fmt.Sprintf("%d", n) != strings.TrimSpace(raw) {
		return 0, fmt.Errorf("invalid positive integer %q", raw)
	}
	return n, nil
}

func parseNonNegIntArg(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "0" {
		return 0, nil
	}
	return parsePositiveIntArg(trimmed)
}

func isExistingDirPath(raw string) bool {
	expanded := expandHomePath(raw)
	if expanded == "" {
		return false
	}
	info, err := os.Stat(expanded)
	return err == nil && info.IsDir()
}
