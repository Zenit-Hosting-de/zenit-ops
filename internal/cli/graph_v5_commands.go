package cli

import (
	"encoding/json"
	"errors"
	"flag"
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
	targetFile := ""
	duplicates := false
	minSim := cliGraphV5DefaultMinSimilarity
	limit := cliGraphV5DefaultSimilarLimit
	asJSON := false
	refresh := false

	fs := newFlagSet("graph-similar", stderr)
	fs.StringVar(&targetFile, "file", "", "")
	fs.StringVar(&targetFile, "f", "", "")
	fs.BoolVar(&duplicates, "duplicates", false, "")
	fs.BoolVar(&duplicates, "d", false, "")
	fs.Float64Var(&minSim, "min", minSim, "")
	fs.Float64Var(&minSim, "min-similarity", minSim, "")
	fs.Var((*decimalInt)(&limit), "limit", "")
	fs.Var((*decimalInt)(&limit), "l", "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.BoolVar(&refresh, "refresh", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-similar [pfad] [--file <datei>] [--duplicates] [--min 0.5] [--limit 15] [--json]")
	}
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	targetFile = strings.TrimSpace(targetFile)
	if math.IsNaN(minSim) || math.IsInf(minSim, 0) || minSim <= 0 || minSim > 1 {
		fmt.Fprintf(stderr, "Fehler: ungültiger Schwellenwert %q für --min (erwartet > 0 und <= 1).\n", strconv.FormatFloat(minSim, 'g', -1, 64))
		return 2
	}
	if limit <= 0 {
		fmt.Fprintf(stderr, "Fehler: ungültiges Limit %q (erwartet >= 1).\n", strconv.Itoa(limit))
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
	baseRef := cliGraphV5DefaultBaseRef
	asJSON := false
	refresh := false

	fs := newFlagSet("graph-diff", stderr)
	fs.StringVar(&baseRef, "base", baseRef, "")
	fs.StringVar(&baseRef, "b", baseRef, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.BoolVar(&refresh, "refresh", false, "")
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-diff [pfad] [--base HEAD~1] [--json]") }
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	baseRef = strings.TrimSpace(baseRef)
	if baseRef == "" {
		fmt.Fprintln(stderr, "Fehler: --base darf nicht leer sein.")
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
	asJSON := false

	fs := newFlagSet("graph-bench", stderr)
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-bench [pfad] [--json]") }
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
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
	maxTokens := cliGraphV5DefaultBriefTokens
	writeFile := false
	asJSON := false

	fs := newFlagSet("graph-brief", stderr)
	fs.Var((*decimalInt)(&maxTokens), "tokens", "")
	fs.Var((*decimalInt)(&maxTokens), "max-tokens", "")
	fs.Var((*decimalInt)(&maxTokens), "t", "")
	fs.BoolVar(&writeFile, "write", false, "")
	fs.BoolVar(&writeFile, "w", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-brief [pfad] [--tokens 800] [--write] [--json]")
	}
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	if maxTokens <= 0 {
		fmt.Fprintf(stderr, "Fehler: ungültiges Token-Budget %q (erwartet >= 1).\n", strconv.Itoa(maxTokens))
		return 2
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
