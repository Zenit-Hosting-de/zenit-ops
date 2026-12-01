package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
)

const (
	cliGraphV5DefaultMinSimilarity = 0.50
	cliGraphV5DefaultSimilarLimit  = 15
	cliGraphV5DefaultBaseRef       = "HEAD~1"
	cliGraphV5DefaultBriefTokens   = 800
)

func writeCLIJSON(stdout io.Writer, v any) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return 1
	}
	return 0
}

func runGraphSimilar(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	targetFile := ""
	duplicates := false
	minSim := cliGraphV5DefaultMinSimilarity
	limit := cliGraphV5DefaultSimilarLimit
	asJSON := false
	refresh := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--file" || arg == "-f":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "Fehler: %s benötigt einen Dateipfad.\n", arg)
				return 2
			}
			i++
			targetFile = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--file="):
			targetFile = strings.TrimSpace(strings.TrimPrefix(arg, "--file="))
		case arg == "--duplicates" || arg == "-d":
			duplicates = true
		case strings.HasPrefix(arg, "--duplicates="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--duplicates="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --duplicates: %s\n", arg)
				return 2
			}
			duplicates = v
		case arg == "--min" || arg == "--min-similarity":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "Fehler: %s benötigt eine Zahl zwischen 0 und 1 (z. B. 0.5).\n", arg)
				return 2
			}
			i++
			v, err := strconv.ParseFloat(args[i], 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > 1 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Schwellenwert %q für %s (erwartet > 0 und <= 1).\n", args[i], arg)
				return 2
			}
			minSim = v
		case strings.HasPrefix(arg, "--min="):
			raw := strings.TrimPrefix(arg, "--min=")
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > 1 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Schwellenwert %q für --min (erwartet > 0 und <= 1).\n", raw)
				return 2
			}
			minSim = v
		case strings.HasPrefix(arg, "--min-similarity="):
			raw := strings.TrimPrefix(arg, "--min-similarity=")
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 || v > 1 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Schwellenwert %q für --min-similarity (erwartet > 0 und <= 1).\n", raw)
				return 2
			}
			minSim = v
		case arg == "--limit" || arg == "-l":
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
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--json="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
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
			fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-similar [pfad] [--file <datei>] [--duplicates] [--min 0.5] [--limit 15] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph-similar: %s\n", arg)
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

	if targetFile != "" && !duplicates {
		report := codegraph.FindSimilarFiles(g, absPath, targetFile, limit)
		if report.Matches == nil {
			report.Matches = []codegraph.SimilarFileMatch{}
		}
		for i := range report.Matches {
			if report.Matches[i].SharedTokens == nil {
				report.Matches[i].SharedTokens = []string{}
			}
		}
		if asJSON {
			return writeCLIJSON(stdout, report)
		}
		printGraphSimilarReport(stdout, absPath, report)
		return 0
	}

	report := codegraph.DetectDuplicates(g, absPath, minSim, limit)
	if report.Pairs == nil {
		report.Pairs = []codegraph.DuplicatePair{}
	}
	for i := range report.Pairs {
		if report.Pairs[i].SharedTokens == nil {
			report.Pairs[i].SharedTokens = []string{}
		}
	}
	if asJSON {
		return writeCLIJSON(stdout, report)
	}
	printGraphDuplicatesReport(stdout, absPath, report)
	return 0
}

func printGraphSimilarReport(stdout io.Writer, absPath string, report codegraph.SimilarityReport) {
	fmt.Fprintf(stdout, "Zenit Ops Code-Ähnlichkeit (Graph v5): %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Zieldatei:        %s\n", report.TargetFile)
	fmt.Fprintf(stdout, "  Analysiert:       %d Dateien (%d ms)\n", report.AnalyzedFiles, report.DurationMs)
	fmt.Fprintf(stdout, "  Treffer:          %d\n", len(report.Matches))
	if strings.TrimSpace(report.Summary) != "" {
		fmt.Fprintf(stdout, "  Zusammenfassung:  %s\n", report.Summary)
	}

	fmt.Fprintln(stdout)
	if len(report.Matches) == 0 {
		fmt.Fprintln(stdout, "Keine hinreichend ähnlichen Dateien gefunden.")
		return
	}

	fmt.Fprintf(stdout, "Ähnlichste Dateien (%d):\n", len(report.Matches))
	for i, m := range report.Matches {
		sub := strings.TrimSpace(m.Subsystem)
		if sub == "" {
			sub = "-"
		}
		lang := strings.TrimSpace(m.Language)
		if lang == "" {
			lang = "-"
		}
		fmt.Fprintf(stdout, "  %2d. [%3d%%] %s (%s · %s · %d Zeilen · %d Shingles)\n",
			i+1, m.SimilarityPct, m.File, sub, lang, m.LineCount, m.SharedShingles)
		if strings.TrimSpace(m.Reason) != "" {
			fmt.Fprintf(stdout, "      Grund:   %s\n", m.Reason)
		}
		if len(m.SharedTokens) > 0 {
			fmt.Fprintf(stdout, "      Tokens:  %s\n", strings.Join(m.SharedTokens, ", "))
		}
	}
}

func printGraphDuplicatesReport(stdout io.Writer, absPath string, report codegraph.DuplicateReport) {
	fmt.Fprintf(stdout, "Zenit Ops Duplikat-Scanner (Graph v5): %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Schwellenwert:    >= %.0f%%\n", report.MinSimilarity*100)
	fmt.Fprintf(stdout, "  Analysiert:       %d Dateien (%d ms)\n", report.AnalyzedFiles, report.DurationMs)
	fmt.Fprintf(stdout, "  Duplikat-Paare:   %d\n", report.DuplicateCount)
	if strings.TrimSpace(report.Summary) != "" {
		fmt.Fprintf(stdout, "  Zusammenfassung:  %s\n", report.Summary)
	}

	fmt.Fprintln(stdout)
	if len(report.Pairs) == 0 {
		fmt.Fprintln(stdout, "Keine Near-Duplicate-Paare oberhalb des Schwellenwerts gefunden.")
		return
	}

	fmt.Fprintf(stdout, "Erkannte Near-Duplicate-Paare (%d):\n", len(report.Pairs))
	for i, p := range report.Pairs {
		sev := strings.ToUpper(strings.TrimSpace(p.Severity))
		if sev == "" {
			sev = "LOW"
		}
		fmt.Fprintf(stdout, "  %2d. [%-6s %3d%%] %s  <->  %s\n",
			i+1, sev, p.SimilarityPct, p.FileA, p.FileB)
		fmt.Fprintf(stdout, "      Subsysteme: %s / %s | Geteilte Shingles: %d\n",
			fallbackDash(p.SubsystemA), fallbackDash(p.SubsystemB), p.SharedShingles)
		if len(p.SharedTokens) > 0 {
			fmt.Fprintf(stdout, "      Tokens:     %s\n", strings.Join(p.SharedTokens, ", "))
		}
		if strings.TrimSpace(p.Suggestion) != "" {
			fmt.Fprintf(stdout, "      Empfehlung: %s\n", p.Suggestion)
		}
	}
}

func runGraphDiff(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	baseRef := cliGraphV5DefaultBaseRef
	asJSON := false
	refresh := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--base" || arg == "-b":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "Fehler: %s benötigt eine Git-Referenz (z. B. HEAD~1 oder main).\n", arg)
				return 2
			}
			i++
			baseRef = strings.TrimSpace(args[i])
			if baseRef == "" {
				fmt.Fprintf(stderr, "Fehler: %s darf nicht leer sein.\n", arg)
				return 2
			}
		case strings.HasPrefix(arg, "--base="):
			baseRef = strings.TrimSpace(strings.TrimPrefix(arg, "--base="))
			if baseRef == "" {
				fmt.Fprintln(stderr, "Fehler: --base darf nicht leer sein.")
				return 2
			}
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--json="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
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
			fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-diff [pfad] [--base HEAD~1] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph-diff: %s\n", arg)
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

	report, err := codegraph.ComputeGitArchDiff(g, absPath, baseRef)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Git-Architektur-Diff: %v\n", err)
		return 1
	}
	if report.NewRoutes == nil {
		report.NewRoutes = []string{}
	}
	if report.RemovedRoutes == nil {
		report.RemovedRoutes = []string{}
	}
	if report.FileDeltas == nil {
		report.FileDeltas = []codegraph.ArchDiffFileDelta{}
	}
	for i := range report.FileDeltas {
		if report.FileDeltas[i].AddedSymbols == nil {
			report.FileDeltas[i].AddedSymbols = []string{}
		}
		if report.FileDeltas[i].RemovedSymbols == nil {
			report.FileDeltas[i].RemovedSymbols = []string{}
		}
		if report.FileDeltas[i].AddedImports == nil {
			report.FileDeltas[i].AddedImports = []string{}
		}
		if report.FileDeltas[i].RemovedImports == nil {
			report.FileDeltas[i].RemovedImports = []string{}
		}
	}

	if asJSON {
		return writeCLIJSON(stdout, report)
	}
	printGraphDiffReport(stdout, absPath, report)
	return 0
}

func printGraphDiffReport(stdout io.Writer, absPath string, report codegraph.GitArchDiffReport) {
	baseLabel := report.BaseRef
	if report.BaseCommit != "" {
		baseLabel = fmt.Sprintf("%s (%s)", report.BaseRef, report.BaseCommit)
	}
	headLabel := report.HeadRef
	if report.HeadCommit != "" {
		headLabel = fmt.Sprintf("%s (%s)", report.HeadRef, report.HeadCommit)
	}

	fmt.Fprintf(stdout, "Zenit Ops Git-Architektur-Diff (Graph v5): %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Vergleich:        %s -> %s\n", baseLabel, headLabel)
	fmt.Fprintf(stdout, "  Risiko:           %s (%d/100)\n", strings.ToUpper(fallbackDash(report.RiskLevel)), report.RiskScore)
	fmt.Fprintf(stdout, "  Dateien:          %d geändert (+%d neu, ~%d geändert, -%d gelöscht)\n",
		report.ChangedFiles, report.AddedFiles, report.ModifiedFiles, report.DeletedFiles)
	fmt.Fprintf(stdout, "  Symbole:          +%d / -%d | Kanten: +%d / -%d\n",
		report.AddedSymbols, report.RemovedSymbols, report.AddedEdges, report.RemovedEdges)
	fmt.Fprintf(stdout, "  Komplexität:      %s\n", formatSignedDelta(report.ComplexityDelta))
	fmt.Fprintf(stdout, "  Zyklen-Delta:     +%d neu | -%d gelöst\n", report.NewCycles, report.ResolvedCycles)
	fmt.Fprintf(stdout, "  API-Routen-Delta: +%d neu | -%d entfernt\n", len(report.NewRoutes), len(report.RemovedRoutes))
	if strings.TrimSpace(report.Summary) != "" {
		fmt.Fprintf(stdout, "  Zusammenfassung:  %s\n", report.Summary)
	}

	if len(report.NewRoutes) > 0 || len(report.RemovedRoutes) > 0 {
		fmt.Fprintln(stdout, "\nAPI-Routen-Änderungen:")
		for _, r := range report.NewRoutes {
			fmt.Fprintf(stdout, "  + %s\n", r)
		}
		for _, r := range report.RemovedRoutes {
			fmt.Fprintf(stdout, "  - %s\n", r)
		}
	}

	fmt.Fprintf(stdout, "\nDatei-Deltas (%d):\n", len(report.FileDeltas))
	if len(report.FileDeltas) == 0 {
		fmt.Fprintf(stdout, "  Keine strukturellen Datei-Änderungen gegenüber %s.\n", report.BaseRef)
		return
	}
	for _, fd := range report.FileDeltas {
		status := strings.ToUpper(strings.TrimSpace(fd.Status))
		if status == "" {
			status = "MODIFIED"
		}
		fmt.Fprintf(stdout, "  [%-8s] %s (%s) | Komplexität: %d -> %d (%s) | PR: %.4f\n",
			status, fd.File, fallbackDash(fd.Subsystem), fd.ComplexityBefore, fd.ComplexityAfter, formatSignedDelta(fd.ComplexityDelta), fd.PageRank)
		if len(fd.AddedSymbols) > 0 {
			fmt.Fprintf(stdout, "             + Symbole: %s\n", strings.Join(fd.AddedSymbols, ", "))
		}
		if len(fd.RemovedSymbols) > 0 {
			fmt.Fprintf(stdout, "             - Symbole: %s\n", strings.Join(fd.RemovedSymbols, ", "))
		}
		if len(fd.AddedImports) > 0 {
			fmt.Fprintf(stdout, "             + Imports: %s\n", strings.Join(fd.AddedImports, ", "))
		}
		if len(fd.RemovedImports) > 0 {
			fmt.Fprintf(stdout, "             - Imports: %s\n", strings.Join(fd.RemovedImports, ", "))
		}
	}
}

func runGraphBench(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--json="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-bench [pfad] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph-bench: %s\n", arg)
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

	report, err := codegraph.BenchmarkEngine(absPath)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Graph-Engine-Benchmark: %v\n", err)
		return 1
	}

	if asJSON {
		return writeCLIJSON(stdout, report)
	}
	printGraphBenchScorecard(stdout, absPath, report)
	return 0
}

func printGraphBenchScorecard(stdout io.Writer, absPath string, report codegraph.GraphBenchmarkReport) {
	fmt.Fprintf(stdout, "Zenit Ops Graph-Engine-Benchmark (Graph v5): %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Performance-Note:  %s\n", report.Grade)
	fmt.Fprintf(stdout, "  Repository:        %d Dateien | %d Knoten | %d Kanten\n",
		report.TotalFiles, report.TotalNodes, report.TotalEdges)
	fmt.Fprintf(stdout, "  Cold Build:        %d ms\n", report.ColdBuildMs)
	fmt.Fprintf(stdout, "  Warm Cache Build:  %d ms (Speedup: %.2fx | Cache-Hit: %.1f%%)\n",
		report.WarmBuildMs, report.SpeedupFactor, report.CacheHitRate)
	fmt.Fprintf(stdout, "  Speicherverbrauch: %d KB\n", report.MemoryAllocKB)
	fmt.Fprintln(stdout, "\nQuery- & Analyse-Latenzen:")
	fmt.Fprintf(stdout, "  Index-Aufbau:      %d µs\n", report.IndexBuildUs)
	fmt.Fprintf(stdout, "  BM25-Suche:        %d µs\n", report.BM25SearchUs)
	fmt.Fprintf(stdout, "  GQL-Abfrage:       %d µs\n", report.GQLQueryUs)
	fmt.Fprintf(stdout, "  Impact-BFS:        %d µs\n", report.ImpactBFSUs)
	fmt.Fprintf(stdout, "  Context-Pack:      %d µs\n", report.ContextPackUs)
	fmt.Fprintf(stdout, "  Ähnlichkeit:       %d ms\n", report.SimilarityMs)
	if strings.TrimSpace(report.Summary) != "" {
		fmt.Fprintf(stdout, "\nZusammenfassung:     %s\n", report.Summary)
	}
}

func runGraphBrief(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	maxTokens := cliGraphV5DefaultBriefTokens
	writeFile := false
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--tokens" || arg == "--max-tokens" || arg == "-t":
			if i+1 >= len(args) {
				fmt.Fprintf(stderr, "Fehler: %s benötigt eine positive Ganzzahl (z. B. 800).\n", arg)
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiges Token-Budget %q (erwartet >= 1).\n", args[i])
				return 2
			}
			maxTokens = n
		case strings.HasPrefix(arg, "--tokens="):
			raw := strings.TrimPrefix(arg, "--tokens=")
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiges Token-Budget %q (erwartet >= 1).\n", raw)
				return 2
			}
			maxTokens = n
		case strings.HasPrefix(arg, "--max-tokens="):
			raw := strings.TrimPrefix(arg, "--max-tokens=")
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiges Token-Budget %q (erwartet >= 1).\n", raw)
				return 2
			}
			maxTokens = n
		case arg == "--write" || arg == "-w":
			writeFile = true
		case strings.HasPrefix(arg, "--write="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--write="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --write: %s\n", arg)
				return 2
			}
			writeFile = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, err := strconv.ParseBool(strings.TrimPrefix(arg, "--json="))
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --json: %s\n", arg)
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-brief [pfad] [--tokens 800] [--write] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für graph-brief: %s\n", arg)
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

	g, err := codegraph.BuildGraph(absPath)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Aufbau des Code Knowledge Graph: %v\n", err)
		return 1
	}

	idx := codegraph.BuildIndex(g)
	rep := codegraph.GenerateAgentBrief(g, idx, absPath, maxTokens)
	if rep.TopGodNodes == nil {
		rep.TopGodNodes = []string{}
	}
	if rep.KeySubsystems == nil {
		rep.KeySubsystems = []string{}
	}
	if rep.ActiveWarnings == nil {
		rep.ActiveWarnings = []string{}
	}

	if writeFile {
		writtenPath, err := codegraph.WriteAgentBriefFile(absPath, rep)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler beim Schreiben des Agent-Briefs: %v\n", err)
			return 1
		}
		rep.WrittenPath = writtenPath
	}

	if asJSON {
		return writeCLIJSON(stdout, rep)
	}
	if strings.HasSuffix(rep.BriefMarkdown, "\n") {
		fmt.Fprint(stdout, rep.BriefMarkdown)
	} else {
		fmt.Fprintln(stdout, rep.BriefMarkdown)
	}
	return 0
}

func formatSignedDelta(delta int) string {
	if delta > 0 {
		return fmt.Sprintf("+%d", delta)
	}
	return strconv.Itoa(delta)
}

func fallbackDash(s string) string {
	if trimmed := strings.TrimSpace(s); trimmed != "" {
		return trimmed
	}
	return "-"
}
