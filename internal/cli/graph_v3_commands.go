package cli

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
)

const (
	cliGraphV3DefaultExportHops     = 2
	cliGraphV3DefaultExportMaxNodes = 50
	cliGraphV3DefaultHistoryLimit   = 20
)

func runGraphGuard(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	initRules := false
	strict := false
	refresh := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--init":
			initRules = true
		case strings.HasPrefix(arg, "--init="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--init="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --init: %s\n", arg)
				return 2
			}
			initRules = v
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
			fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-guard [pfad] [--init] [--strict]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph-guard: %s\n", arg)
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

	if initRules {
		defaults := codegraph.DefaultArchRules(g)
		savedPath, saveErr := codegraph.SaveArchRules(absPath, defaults)
		if saveErr != nil {
			fmt.Fprintf(stderr, "Fehler beim Initialisieren der Architektur-Regeln: %v\n", saveErr)
			return 1
		}
		fmt.Fprintf(stdout, "Architektur-Regeln initialisiert: %s (%d Regeln, .claude/ strikt geschützt)\n\n", savedPath, len(defaults))
	}

	report := codegraph.EvaluateArchRules(absPath, g, nil)
	printGraphGuardReport(stdout, absPath, report)

	if strict && !report.Passed {
		return 1
	}
	return 0
}

func printGraphGuardReport(stdout io.Writer, absPath string, report codegraph.ArchGuardReport) {
	statusLabel := "BESTANDEN"
	if !report.Passed {
		statusLabel = "FEHLGESCHLAGEN"
	}

	sourceLabel := "Smart Defaults"
	if report.Source == "project_file" {
		sourceLabel = "Projekt-Datei"
	} else if report.Source != "" && report.Source != "smart_defaults" {
		sourceLabel = report.Source
	}

	fmt.Fprintf(stdout, "Zenit Ops Architektur-Guard (Graph v3): %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Status:            %s\n", statusLabel)
	fmt.Fprintf(stdout, "  Compliance-Score:  %d/100 (Note %s)\n", report.ComplianceScore, report.Grade)
	fmt.Fprintf(stdout, "  Regeln:            %d/%d bestanden | %d fehlgeschlagen\n",
		report.PassedRules, report.TotalRules, report.FailedRules)
	fmt.Fprintf(stdout, "  Verstöße:          %d kritisch | %d Warnungen | %d gesamt\n",
		report.CriticalCount, report.WarningCount, len(report.Violations))
	if report.ConfigPath != "" {
		fmt.Fprintf(stdout, "  Regelquelle:       %s (%s)\n", sourceLabel, report.ConfigPath)
	} else {
		fmt.Fprintf(stdout, "  Regelquelle:       %s\n", sourceLabel)
	}
	if strings.TrimSpace(report.Summary) != "" {
		fmt.Fprintf(stdout, "  Zusammenfassung:   %s\n", report.Summary)
	}

	fmt.Fprintf(stdout, "\nArchitektur-Verstöße (%d):\n", len(report.Violations))
	if len(report.Violations) == 0 {
		fmt.Fprintln(stdout, "  Keine Architektur-Verstöße erkannt.")
		return
	}

	for _, v := range report.Violations {
		sev := strings.ToUpper(strings.TrimSpace(v.Severity))
		if sev == "" {
			sev = "WARNING"
		}
		fmt.Fprintf(stdout, "  [%-8s] (%s) %s\n", sev, v.RuleID, v.RuleName)
		if v.From != "" && v.To != "" {
			if v.Relation != "" {
				fmt.Fprintf(stdout, "             %s --[%s]--> %s\n", v.From, v.Relation, v.To)
			} else {
				fmt.Fprintf(stdout, "             %s -> %s\n", v.From, v.To)
			}
		} else if v.From != "" {
			fmt.Fprintf(stdout, "             Knoten: %s\n", v.From)
		}
		if strings.TrimSpace(v.Message) != "" {
			fmt.Fprintf(stdout, "             Grund:      %s\n", v.Message)
		}
		if strings.TrimSpace(v.Suggestion) != "" {
			fmt.Fprintf(stdout, "             Empfehlung: %s\n", v.Suggestion)
		}
	}
}

func runGraphExport(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	format := "mermaid"
	focus := ""
	subsystem := ""
	maxHops := cliGraphV3DefaultExportHops
	maxNodes := cliGraphV3DefaultExportMaxNodes
	clusterBy := "subsystem"
	var relations []string

	parseFormat := func(raw string) (string, bool) {
		norm := strings.ToLower(strings.TrimSpace(raw))
		switch norm {
		case "mermaid", "dot", "markdown", "md":
			return norm, true
		default:
			return "", false
		}
	}

	parseCluster := func(raw string) (string, bool) {
		norm := strings.ToLower(strings.TrimSpace(raw))
		switch norm {
		case "subsystem", "community", "none":
			return norm, true
		default:
			return "", false
		}
	}

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--format" || arg == "-f":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --format benötigt einen Wert (mermaid, dot oder markdown).")
				return 2
			}
			i++
			f, ok := parseFormat(args[i])
			if !ok {
				fmt.Fprintf(stderr, "Fehler: ungültiges Format %q (erlaubt: mermaid, dot, markdown).\n", args[i])
				return 2
			}
			format = f
		case strings.HasPrefix(arg, "--format="):
			raw := strings.TrimPrefix(arg, "--format=")
			f, ok := parseFormat(raw)
			if !ok {
				fmt.Fprintf(stderr, "Fehler: ungültiges Format %q (erlaubt: mermaid, dot, markdown).\n", raw)
				return 2
			}
			format = f
		case arg == "--focus":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --focus benötigt einen Knoten- oder Dateinamen.")
				return 2
			}
			i++
			focus = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--focus="):
			focus = strings.TrimSpace(strings.TrimPrefix(arg, "--focus="))
		case arg == "--subsystem":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --subsystem benötigt einen Subsystem-Namen.")
				return 2
			}
			i++
			subsystem = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--subsystem="):
			subsystem = strings.TrimSpace(strings.TrimPrefix(arg, "--subsystem="))
		case arg == "--hops" || arg == "--max-hops":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "Fehler: %s benötigt eine positive Ganzzahl.\n", arg)
				return 2
			}
			i++
			h, err := strconv.Atoi(args[i])
			if err != nil || h <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültige Hop-Anzahl %q (erwartet >= 1).\n", args[i])
				return 2
			}
			maxHops = h
		case strings.HasPrefix(arg, "--hops="):
			raw := strings.TrimPrefix(arg, "--hops=")
			h, err := strconv.Atoi(raw)
			if err != nil || h <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültige Hop-Anzahl %q (erwartet >= 1).\n", raw)
				return 2
			}
			maxHops = h
		case strings.HasPrefix(arg, "--max-hops="):
			raw := strings.TrimPrefix(arg, "--max-hops=")
			h, err := strconv.Atoi(raw)
			if err != nil || h <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültige Hop-Anzahl %q (erwartet >= 1).\n", raw)
				return 2
			}
			maxHops = h
		case arg == "--max-nodes":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --max-nodes benötigt eine positive Ganzzahl.")
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültige Knotenzahl %q (erwartet >= 1).\n", args[i])
				return 2
			}
			maxNodes = n
		case strings.HasPrefix(arg, "--max-nodes="):
			raw := strings.TrimPrefix(arg, "--max-nodes=")
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültige Knotenzahl %q (erwartet >= 1).\n", raw)
				return 2
			}
			maxNodes = n
		case arg == "--cluster" || arg == "--cluster-by":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "Fehler: %s benötigt einen Wert (subsystem, community oder none).\n", arg)
				return 2
			}
			i++
			c, ok := parseCluster(args[i])
			if !ok {
				fmt.Fprintf(stderr, "Fehler: ungültiger Cluster-Modus %q (erlaubt: subsystem, community, none).\n", args[i])
				return 2
			}
			clusterBy = c
		case strings.HasPrefix(arg, "--cluster="):
			raw := strings.TrimPrefix(arg, "--cluster=")
			c, ok := parseCluster(raw)
			if !ok {
				fmt.Fprintf(stderr, "Fehler: ungültiger Cluster-Modus %q (erlaubt: subsystem, community, none).\n", raw)
				return 2
			}
			clusterBy = c
		case strings.HasPrefix(arg, "--cluster-by="):
			raw := strings.TrimPrefix(arg, "--cluster-by=")
			c, ok := parseCluster(raw)
			if !ok {
				fmt.Fprintf(stderr, "Fehler: ungültiger Cluster-Modus %q (erlaubt: subsystem, community, none).\n", raw)
				return 2
			}
			clusterBy = c
		case arg == "--relations":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --relations benötigt eine kommaseparierte Liste von Relationen.")
				return 2
			}
			i++
			relations = append(relations, splitCSVItems(args[i])...)
		case strings.HasPrefix(arg, "--relations="):
			relations = append(relations, splitCSVItems(strings.TrimPrefix(arg, "--relations="))...)
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-export [pfad] [--format mermaid|dot|markdown] [--focus <node>] [--subsystem <name>] [--hops 2] [--max-nodes 50] [--cluster subsystem|community|none]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph-export: %s\n", arg)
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

	g, err := loadGraphV2ForCLI(absPath, false)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Laden des Code Knowledge Graph: %v\n", err)
		return 1
	}

	res := codegraph.ExportGraph(g, codegraph.ExportOptions{
		Format:    format,
		Focus:     focus,
		Subsystem: subsystem,
		MaxHops:   maxHops,
		MaxNodes:  maxNodes,
		Relations: relations,
		ClusterBy: clusterBy,
	})

	// Pipe-friendly output directly to stdout (e.g. `zenit-ops graph-export > arch.mmd`).
	if strings.HasSuffix(res.Content, "\n") {
		fmt.Fprint(stdout, res.Content)
	} else {
		fmt.Fprintln(stdout, res.Content)
	}
	return 0
}

func runGraphHistory(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	limit := cliGraphV3DefaultHistoryLimit

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--limit" || arg == "-n":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "Fehler: %s benötigt eine positive Ganzzahl.\n", arg)
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiges Limit %q (erwartet >= 1).\n", args[i])
				return 2
			}
			limit = n
		case strings.HasPrefix(arg, "--limit="):
			raw := strings.TrimPrefix(arg, "--limit=")
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiges Limit %q (erwartet >= 1).\n", raw)
				return 2
			}
			limit = n
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-history [pfad] [--limit 20]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph-history: %s\n", arg)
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

	g, err := loadGraphV2ForCLI(absPath, false)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Laden des Code Knowledge Graph: %v\n", err)
		return 1
	}

	// Record current checkpoint best-effort before printing history.
	_, _ = codegraph.RecordHistoryPoint(absPath, g)
	report := codegraph.LoadHistory(absPath, limit)
	printGraphHistoryReport(stdout, absPath, report)
	return 0
}

func printGraphHistoryReport(stdout io.Writer, absPath string, report codegraph.GraphHistoryReport) {
	fmt.Fprintf(stdout, "Zenit Ops Architektur-Historie (Graph v3): %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Checkpoints:  %d\n", len(report.Points))

	trendLabel := "STABIL"
	switch report.Delta.Trend {
	case "improving":
		trendLabel = "VERBESSERND"
	case "degrading":
		trendLabel = "VERSCHLECHTERND"
	}
	fmt.Fprintf(stdout, "  Trend:        %s — %s\n", trendLabel, report.Delta.Summary)

	if report.Delta.HasBaseline {
		fmt.Fprintf(stdout, "  Delta:        Health %+d | Zyklen %+d | Dateien %+d | Knoten %+d | Kanten %+d\n",
			report.Delta.HealthDelta,
			report.Delta.CyclesDelta,
			report.Delta.FilesDelta,
			report.Delta.NodesDelta,
			report.Delta.EdgesDelta,
		)
		if len(report.Delta.NewHubs) > 0 {
			fmt.Fprintf(stdout, "  Neue Hubs:    %s\n", strings.Join(report.Delta.NewHubs, ", "))
		}
	}

	fmt.Fprintln(stdout)
	if len(report.Points) == 0 {
		fmt.Fprintln(stdout, "Keine Architektur-Checkpoints vorhanden.")
		return
	}

	fmt.Fprintf(stdout, "  %-19s  %-8s  %-12s  %6s  %-13s  %9s\n",
		"Zeitpunkt", "SHA", "Health", "Zyklen", "Knoten/Kanten", "Cache-Hit")
	fmt.Fprintf(stdout, "  %-19s  %-8s  %-12s  %6s  %-13s  %9s\n",
		"-------------------", "--------", "------------", "------", "-------------", "---------")

	for _, pt := range report.Points {
		ts := "-"
		if !pt.Timestamp.IsZero() {
			ts = pt.Timestamp.UTC().Format("2006-01-02 15:04:05")
		}
		sha := strings.TrimSpace(pt.HeadSHA)
		if sha == "" {
			sha = "-"
		} else if len(sha) > 8 {
			sha = sha[:8]
		}
		grade := strings.TrimSpace(pt.HealthGrade)
		if grade == "" {
			grade = "-"
		}
		healthStr := fmt.Sprintf("%3d/100 (%s)", pt.HealthScore, grade)
		nodesEdges := fmt.Sprintf("%d/%d", pt.NodeCount, pt.EdgeCount)
		cacheStr := fmt.Sprintf("%d%%", pt.CacheHitRate)
		fmt.Fprintf(stdout, "  %-19s  %-8s  %-12s  %6d  %-13s  %9s\n",
			ts, sha, healthStr, pt.CycleCount, nodesEdges, cacheStr)
	}
}
