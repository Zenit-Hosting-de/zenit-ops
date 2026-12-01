package cli

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
)

const (
	cliGraphV4DefaultPlanSteps = 10
)

func runGraphQuery(args []string, stdout, stderr io.Writer) int {
	showPresets := false
	refresh := false
	explicitQuery := ""
	querySet := false
	var positional []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--presets" || arg == "-p":
			showPresets = true
		case strings.HasPrefix(arg, "--presets="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--presets="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --presets: %s\n", arg)
				return 2
			}
			showPresets = v
		case arg == "--query" || arg == "-q":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "Fehler: %s benötigt eine GQL-Abfrage.\n", arg)
				return 2
			}
			i++
			explicitQuery = strings.TrimSpace(args[i])
			querySet = true
		case strings.HasPrefix(arg, "--query="):
			explicitQuery = strings.TrimSpace(strings.TrimPrefix(arg, "--query="))
			querySet = true
		case arg == "--refresh":
			refresh = true
		case strings.HasPrefix(arg, "--refresh="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--refresh="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --refresh: %s\n", arg)
				return 2
			}
			refresh = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, `Verwendung: zenit-ops graph-query [pfad] "<gql>" [--presets]`)
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph-query: %s\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	if showPresets {
		printGQLPresets(stdout, codegraph.DefaultGQLPresets())
		return 0
	}

	repoArg := "."
	query := explicitQuery

	if querySet {
		if len(positional) > 1 {
			fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", positional[1])
			return 2
		}
		if len(positional) == 1 {
			repoArg = positional[0]
		}
	} else {
		switch len(positional) {
		case 0:
			fmt.Fprintln(stderr, `Fehler: GQL-Abfrage oder --presets erforderlich. Verwendung: zenit-ops graph-query [pfad] "<gql>" [--presets]`)
			return 2
		case 1:
			candidate := positional[0]
			if info, err := os.Stat(candidate); err == nil && info.IsDir() {
				repoArg = candidate
				query = ""
			} else {
				repoArg = "."
				query = strings.TrimSpace(candidate)
			}
		case 2:
			repoArg = positional[0]
			query = strings.TrimSpace(positional[1])
		default:
			fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", positional[2])
			return 2
		}
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	g, err := loadGraphV2ForCLI(absPath, refresh)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Laden des Code Knowledge Graph: %v\n", err)
		return 1
	}

	res := codegraph.ExecuteGQL(g, nil, query)
	if strings.TrimSpace(res.Error) != "" {
		fmt.Fprintf(stderr, "Fehler in GQL-Abfrage: %s\n", res.Error)
		return 2
	}

	printGQLResultTable(stdout, absPath, res)
	return 0
}

func printGQLPresets(stdout io.Writer, presets []codegraph.GQLPreset) {
	fmt.Fprintf(stdout, "Zenit Ops Graph Query Language (GQL v4) — Presets (%d)\n", len(presets))
	fmt.Fprintln(stdout, "================================================================")
	for i, p := range presets {
		fmt.Fprintf(stdout, "  %d. %-20s [%s] %s\n", i+1, p.ID, strings.ToUpper(p.Category), p.Name)
		fmt.Fprintf(stdout, "     Abfrage:      %s\n", p.Query)
		fmt.Fprintf(stdout, "     Beschreibung: %s\n", p.Description)
	}
}

func printGQLResultTable(stdout io.Writer, absPath string, res codegraph.GQLResult) {
	displayQuery := strings.TrimSpace(res.Query)
	if displayQuery == "" {
		displayQuery = "(alle Knoten)"
	}

	fmt.Fprintf(stdout, "Zenit Ops Graph Query (GQL v4): %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Abfrage:          %s\n", displayQuery)
	fmt.Fprintf(stdout, "  Treffer:          %d angezeigt (von %d gesamt) | Kanten: %d | Sortierung: %s\n",
		len(res.Nodes), res.TotalMatch, len(res.Edges), res.SortBy)
	fmt.Fprintf(stdout, "  Ausführungszeit:  %d µs\n", res.DurationUs)
	if strings.TrimSpace(res.Summary) != "" {
		fmt.Fprintf(stdout, "  Zusammenfassung:  %s\n", res.Summary)
	}

	fmt.Fprintln(stdout)
	if len(res.Nodes) == 0 {
		fmt.Fprintln(stdout, "Keine passenden Knoten gefunden.")
		return
	}

	nodeW := len("NODE")
	kindW := len("KIND")
	subW := len("SUBSYSTEM")

	type gqlRow struct {
		node       string
		kind       string
		subsystem  string
		pr         string
		deg        int
		complexity int
	}

	rows := make([]gqlRow, 0, len(res.Nodes))
	for _, n := range res.Nodes {
		nodeLabel := strings.TrimSpace(n.File)
		if nodeLabel == "" {
			nodeLabel = strings.TrimSpace(n.ID)
		}
		if nodeLabel == "" {
			nodeLabel = strings.TrimSpace(n.Label)
		}
		nodeLabel = truncateCell(nodeLabel, 48)

		kind := strings.TrimSpace(n.Kind)
		if kind == "" {
			kind = "-"
		}
		sub := strings.TrimSpace(n.Subsystem)
		if sub == "" {
			sub = "-"
		}
		sub = truncateCell(sub, 24)

		if len(nodeLabel) > nodeW {
			nodeW = len(nodeLabel)
		}
		if len(kind) > kindW {
			kindW = len(kind)
		}
		if len(sub) > subW {
			subW = len(sub)
		}

		rows = append(rows, gqlRow{
			node:       nodeLabel,
			kind:       kind,
			subsystem:  sub,
			pr:         fmt.Sprintf("%.4f", n.PageRank),
			deg:        n.Degree,
			complexity: n.Complexity,
		})
	}

	headerFmt := fmt.Sprintf("  %%-%ds  %%-%ds  %%-%ds  %%8s  %%5s  %%10s\n", nodeW, kindW, subW)
	rowFmt := fmt.Sprintf("  %%-%ds  %%-%ds  %%-%ds  %%8s  %%5d  %%10d\n", nodeW, kindW, subW)

	fmt.Fprintf(stdout, headerFmt, "NODE", "KIND", "SUBSYSTEM", "PR", "DEG", "COMPLEXITY")
	fmt.Fprintf(stdout, headerFmt,
		strings.Repeat("-", nodeW),
		strings.Repeat("-", kindW),
		strings.Repeat("-", subW),
		"--------",
		"-----",
		"----------",
	)
	for _, r := range rows {
		fmt.Fprintf(stdout, rowFmt, r.node, r.kind, r.subsystem, r.pr, r.deg, r.complexity)
	}
}

func truncateCell(s string, maxLen int) string {
	if maxLen <= 3 || len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}

func runGraphContracts(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	strict := false
	refresh := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--strict":
			strict = true
		case strings.HasPrefix(arg, "--strict="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--strict="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --strict: %s\n", arg)
				return 2
			}
			strict = v
		case arg == "--refresh":
			refresh = true
		case strings.HasPrefix(arg, "--refresh="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--refresh="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --refresh: %s\n", arg)
				return 2
			}
			refresh = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-contracts [pfad] [--strict]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph-contracts: %s\n", arg)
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

	g, err := loadGraphV2ForCLI(absPath, refresh)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Laden des Code Knowledge Graph: %v\n", err)
		return 1
	}

	report := codegraph.AnalyzeContractDrift(g, absPath)
	printGraphContractsReport(stdout, absPath, report)

	if strict && report.BrokenCallCount > 0 {
		return 1
	}
	return 0
}

func printGraphContractsReport(stdout io.Writer, absPath string, report codegraph.ContractDriftReport) {
	fmt.Fprintf(stdout, "Zenit Ops API-Contract-Drift (Graph v4): %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Contract-Coverage:  %d%% (Note %s)\n", report.CoveragePercent, report.HealthGrade)
	fmt.Fprintf(stdout, "  Backend-Routen:     %d | Frontend-Aufrufe: %d\n", report.TotalBackendRoutes, report.TotalFrontendCalls)
	fmt.Fprintf(stdout, "  Abgleich:           %d gematcht | %d defekte Aufrufe | %d ungenutzte Routen\n",
		report.MatchedCount, report.BrokenCallCount, report.UnusedRouteCount)
	if strings.TrimSpace(report.Summary) != "" {
		fmt.Fprintf(stdout, "  Zusammenfassung:    %s\n", report.Summary)
	}

	fmt.Fprintf(stdout, "\nDefekte Frontend-Aufrufe (%d):\n", len(report.BrokenCalls))
	if len(report.BrokenCalls) == 0 {
		fmt.Fprintln(stdout, "  Keine defekten Frontend-Aufrufe erkannt.")
	} else {
		for _, link := range report.BrokenCalls {
			routeDisp := formatContractRoute(link.Method, link.Route)
			fmt.Fprintf(stdout, "  [BROKEN] %s  <-  %s\n", routeDisp, link.FrontendFile)
			if strings.TrimSpace(link.Detail) != "" {
				fmt.Fprintf(stdout, "           Grund: %s\n", link.Detail)
			}
		}
	}

	fmt.Fprintf(stdout, "\nUngenutzte Backend-Routen (%d):\n", len(report.UnusedRoutes))
	if len(report.UnusedRoutes) == 0 {
		fmt.Fprintln(stdout, "  Keine ungenutzten Backend-Routen erkannt.")
	} else {
		for _, link := range report.UnusedRoutes {
			routeDisp := formatContractRoute(link.Method, link.Route)
			loc := formatContractBackendLocation(link)
			if loc != "" {
				fmt.Fprintf(stdout, "  [UNUSED] %s  (%s)\n", routeDisp, loc)
			} else {
				fmt.Fprintf(stdout, "  [UNUSED] %s\n", routeDisp)
			}
		}
	}

	fmt.Fprintf(stdout, "\nGematchte Contracts (%d):\n", len(report.MatchedContracts))
	if len(report.MatchedContracts) == 0 {
		fmt.Fprintln(stdout, "  Keine gematchten API-Contracts erkannt.")
	} else {
		for _, link := range report.MatchedContracts {
			target := strings.TrimSpace(link.BackendRoute)
			if target == "" {
				target = formatContractRoute(link.Method, link.Route)
			}
			loc := formatContractBackendLocation(link)
			if loc != "" {
				fmt.Fprintf(stdout, "  [OK]     %s  ->  %s (%s)\n", link.FrontendFile, target, loc)
			} else {
				fmt.Fprintf(stdout, "  [OK]     %s  ->  %s\n", link.FrontendFile, target)
			}
		}
	}
}

func formatContractRoute(method, route string) string {
	m := strings.ToUpper(strings.TrimSpace(method))
	r := strings.TrimSpace(route)
	if m == "" || strings.HasPrefix(strings.ToUpper(r), m+" ") {
		return r
	}
	return m + " " + r
}

func formatContractBackendLocation(link codegraph.ContractLink) string {
	file := strings.TrimSpace(link.BackendFile)
	handler := strings.TrimSpace(link.Handler)
	var parts []string
	if file != "" {
		if link.BackendLine > 0 {
			parts = append(parts, fmt.Sprintf("%s:%d", file, link.BackendLine))
		} else {
			parts = append(parts, file)
		}
	}
	if handler != "" {
		parts = append(parts, handler)
	}
	return strings.Join(parts, " · ")
}

func runGraphPlan(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	task := ""
	var focusFiles []string
	maxSteps := cliGraphV4DefaultPlanSteps
	refresh := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--task" || arg == "-t":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "Fehler: %s benötigt eine Aufgabenbeschreibung.\n", arg)
				return 2
			}
			i++
			task = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--task="):
			task = strings.TrimSpace(strings.TrimPrefix(arg, "--task="))
		case arg == "--focus":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --focus benötigt eine kommaseparierte Liste von Dateien.")
				return 2
			}
			i++
			focusFiles = append(focusFiles, splitCSVItems(args[i])...)
		case strings.HasPrefix(arg, "--focus="):
			focusFiles = append(focusFiles, splitCSVItems(strings.TrimPrefix(arg, "--focus="))...)
		case arg == "--steps" || arg == "--max-steps":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "Fehler: %s benötigt eine positive Ganzzahl.\n", arg)
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültige Schrittanzahl %q (erwartet >= 1).\n", args[i])
				return 2
			}
			maxSteps = n
		case strings.HasPrefix(arg, "--steps="):
			raw := strings.TrimPrefix(arg, "--steps=")
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültige Schrittanzahl %q (erwartet >= 1).\n", raw)
				return 2
			}
			maxSteps = n
		case strings.HasPrefix(arg, "--max-steps="):
			raw := strings.TrimPrefix(arg, "--max-steps=")
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültige Schrittanzahl %q (erwartet >= 1).\n", raw)
				return 2
			}
			maxSteps = n
		case arg == "--refresh":
			refresh = true
		case strings.HasPrefix(arg, "--refresh="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--refresh="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --refresh: %s\n", arg)
				return 2
			}
			refresh = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, `Verwendung: zenit-ops graph-plan [pfad] --task "<aufgabe>" [--focus <csv>] [--steps 10]`)
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph-plan: %s\n", arg)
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

	if task == "" {
		fmt.Fprintln(stderr, `Fehler: --task "<aufgabe>" ist erforderlich. Verwendung: zenit-ops graph-plan [pfad] --task "<aufgabe>" [--focus <csv>] [--steps 10]`)
		return 2
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	g, err := loadGraphV2ForCLI(absPath, refresh)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Laden des Code Knowledge Graph: %v\n", err)
		return 1
	}

	plan := codegraph.PlanTaskFromGraph(g, nil, absPath, task, focusFiles, maxSteps)
	if strings.HasSuffix(plan.PlanMarkdown, "\n") {
		fmt.Fprint(stdout, plan.PlanMarkdown)
	} else {
		fmt.Fprintln(stdout, plan.PlanMarkdown)
	}
	return 0
}
