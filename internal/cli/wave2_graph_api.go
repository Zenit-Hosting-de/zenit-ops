package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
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
