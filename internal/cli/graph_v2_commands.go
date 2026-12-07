package cli

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
)

const (
	cliGraphV2DefaultHops   = 3
	cliGraphV2DefaultTokens = 4000
	cliGraphV2GitCommits    = 200
)

func loadGraphV2ForCLI(absPath string, refresh bool) (*codegraph.CodeGraphSummary, error) {
	var (
		g   *codegraph.CodeGraphSummary
		err error
	)
	if refresh {
		g, err = codegraph.BuildGraph(absPath)
		if err == nil {
			_, _, err = codegraph.WriteArtifacts(absPath, g)
		}
	} else {
		g, err = codegraph.LoadOrBuild(absPath)
	}
	if err != nil {
		return nil, err
	}

	hasPageRank := false
	for _, n := range g.Nodes {
		if n.PageRank > 0 {
			hasPageRank = true
			break
		}
	}
	if !hasPageRank {
		codegraph.ComputePageRank(g, 0, 0)
	}

	if g.Analytics == nil {
		intel := codegraph.CollectGitIntel(absPath, cliGraphV2GitCommits)
		hotspots, coChanges := codegraph.ApplyGitIntel(g, intel)
		g.Analytics = codegraph.AnalyzeArchitecture(g, hotspots, coChanges)
	}

	return g, nil
}

func splitCSVItems(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func runGraphImpact(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	var targets []string
	useDiff := false
	maxHops := cliGraphV2DefaultHops

	fs := newFlagSet("graph-impact", stderr)
	addTarget := func(v string) error { targets = append(targets, splitCSVItems(v)...); return nil }
	fs.Func("target", "", addTarget)
	fs.Func("t", "", addTarget)
	fs.BoolVar(&useDiff, "diff", false, "")
	fs.BoolVar(&useDiff, "d", false, "")
	fs.Var((*decimalInt)(&maxHops), "hops", "")
	fs.Var((*decimalInt)(&maxHops), "max-hops", "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-impact [pfad] [--target <csv> | --diff] [--hops 3]")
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
	if maxHops <= 0 {
		fmt.Fprintf(stderr, "Fehler: ungültige Hop-Anzahl %q (erwartet >= 1).\n", strconv.Itoa(maxHops))
		return 2
	}

	if useDiff && len(targets) > 0 {
		fmt.Fprintln(stderr, "Fehler: Bitte entweder --target oder --diff angeben, nicht beides.")
		return 2
	}
	if !useDiff && len(targets) == 0 {
		fmt.Fprintln(stderr, "Fehler: Bitte --target <csv> oder --diff angeben. Verwendung: zenit-ops graph-impact [pfad] [--target <csv> | --diff] [--hops 3]")
		return 2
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

	var report codegraph.ImpactReport
	if useDiff {
		report, err = codegraph.AnalyzeGitDiffImpact(g, absPath, maxHops)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler bei der Git-Diff-Impact-Analyse: %v\n", err)
			return 1
		}
	} else {
		report = codegraph.AnalyzeImpact(g, targets, maxHops)
	}

	printGraphImpactReport(stdout, absPath, useDiff, report)
	return 0
}

func printGraphImpactReport(stdout io.Writer, absPath string, useDiff bool, report codegraph.ImpactReport) {
	fmt.Fprintf(stdout, "Zenit Ops Graph Impact-Analyse: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	if useDiff {
		fmt.Fprintln(stdout, "  Modus:              Git-Diff (uncommittete Änderungen)")
	} else {
		fmt.Fprintf(stdout, "  Ziele:              %s\n", strings.Join(report.Targets, ", "))
	}
	fmt.Fprintf(stdout, "  Aufgelöste Seeds:   %d\n", len(report.ResolvedSeeds))
	fmt.Fprintf(stdout, "  Max. Hops:          %d\n", report.MaxHops)
	fmt.Fprintf(stdout, "  Risiko:             %s (Score %d/100)\n", strings.ToUpper(report.RiskLevel), report.RiskScore)
	fmt.Fprintf(stdout, "  Betroffen:          %d direkt | %d transitiv\n", report.DirectCount, report.TransitiveCount)
	if len(report.AffectedSubsys) > 0 {
		fmt.Fprintf(stdout, "  Subsysteme (%d):     %s\n", len(report.AffectedSubsys), strings.Join(report.AffectedSubsys, ", "))
	}
	if strings.TrimSpace(report.Summary) != "" {
		fmt.Fprintf(stdout, "  Zusammenfassung:    %s\n", report.Summary)
	}

	if len(report.AffectedNodes) > 0 {
		limit := min(15, len(report.AffectedNodes))
		fmt.Fprintf(stdout, "\nBetroffene Knoten (%d, Top %d):\n", len(report.AffectedNodes), limit)
		for i := 0; i < limit; i++ {
			item := report.AffectedNodes[i]
			loc := item.Node.File
			if loc == "" {
				loc = item.Node.ID
			}
			fmt.Fprintf(stdout, "  [Hop %d | %-10s] %s (via %s)\n", item.Distance, item.ImpactKind, loc, item.Via)
		}
	}

	fmt.Fprintf(stdout, "\nBetroffene Routen (%d):\n", len(report.AffectedRoutes))
	if len(report.AffectedRoutes) == 0 {
		fmt.Fprintln(stdout, "  Keine betroffenen API-Routen erkannt.")
	} else {
		for _, rt := range report.AffectedRoutes {
			label := rt.Label
			if label == "" {
				label = rt.ID
			}
			fmt.Fprintf(stdout, "  - %s\n", label)
		}
	}

	fmt.Fprintf(stdout, "\nBetroffene Tests (%d):\n", len(report.AffectedTests))
	if len(report.AffectedTests) == 0 {
		fmt.Fprintln(stdout, "  Keine direkt verknüpften Test-Dateien erkannt.")
	} else {
		for _, tf := range report.AffectedTests {
			loc := tf.File
			if loc == "" {
				loc = tf.ID
			}
			fmt.Fprintf(stdout, "  - %s\n", loc)
		}
	}

	fmt.Fprintf(stdout, "\nCo-Change Dateien (%d):\n", len(report.CoChangeFiles))
	if len(report.CoChangeFiles) == 0 {
		fmt.Fprintln(stdout, "  Keine temporalen Co-Change-Warnungen.")
	} else {
		for _, cf := range report.CoChangeFiles {
			fmt.Fprintf(stdout, "  - %s\n", cf)
		}
	}

	fmt.Fprintf(stdout, "\nEmpfohlene Test-Befehle (%d):\n", len(report.RecommendedCmds))
	if len(report.RecommendedCmds) == 0 {
		fmt.Fprintln(stdout, "  Keine spezifischen Befehle abgeleitet.")
	} else {
		for _, cmd := range report.RecommendedCmds {
			fmt.Fprintf(stdout, "  $ %s\n", cmd)
		}
	}
}

func runGraphHealth(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	refresh := false

	fs := newFlagSet("graph-health", stderr)
	fs.BoolVar(&refresh, "refresh", false, "")
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops graph-health [pfad] [--refresh]") }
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

	g, err := loadGraphV2ForCLI(absPath, refresh)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Laden der Graph-Analytik: %v\n", err)
		return 1
	}

	analytics := g.Analytics
	if analytics == nil {
		analytics = codegraph.AnalyzeArchitecture(g, nil, nil)
	}

	printGraphHealthReport(stdout, absPath, g, analytics)
	return 0
}

func printGraphHealthReport(stdout io.Writer, absPath string, g *codegraph.CodeGraphSummary, a *codegraph.GraphAnalytics) {
	fmt.Fprintf(stdout, "Zenit Ops Architektur-Gesundheit (Graph v2): %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Architektur-Score:     %d/100 (Note %s)\n", a.HealthScore, a.HealthGrade)
	fmt.Fprintf(stdout, "  Graph-Umfang:          %d Dateien | %d Knoten | %d Kanten | %d Subsysteme\n",
		g.FileCount, g.NodeCount, g.EdgeCount, g.SubsystemCount)
	fmt.Fprintf(stdout, "  Test-Abdeckung (Hint): %.1f%%\n", a.TestCoverageHint)

	fmt.Fprintf(stdout, "\nZirkuläre Abhängigkeiten (Tarjan SCC: %d):\n", a.CycleCount)
	if len(a.Cycles) == 0 {
		fmt.Fprintln(stdout, "  Keine zirkulären Abhängigkeiten erkannt.")
	} else {
		limit := min(10, len(a.Cycles))
		for i := 0; i < limit; i++ {
			c := a.Cycles[i]
			fmt.Fprintf(stdout, "  [%-6s] %s\n", strings.ToUpper(c.Severity), c.Summary)
		}
	}

	fmt.Fprintf(stdout, "\nTop PageRank Hubs (%d):\n", len(a.TopPageRank))
	if len(a.TopPageRank) == 0 {
		fmt.Fprintln(stdout, "  Keine Knoten vorhanden.")
	} else {
		limit := min(10, len(a.TopPageRank))
		for i := 0; i < limit; i++ {
			n := a.TopPageRank[i]
			fmt.Fprintf(stdout, "  %2d. %-38s PR=%.4f | Grad=%d | Subsystem=%s\n",
				i+1, n.ID, n.PageRank, n.Degree, n.Subsystem)
		}
	}

	fmt.Fprintf(stdout, "\nGit-Churn Danger Hotspots (%d):\n", len(a.Hotspots))
	if len(a.Hotspots) == 0 {
		fmt.Fprintln(stdout, "  Keine Git-Churn-Hotspots erkannt.")
	} else {
		limit := min(10, len(a.Hotspots))
		for i := 0; i < limit; i++ {
			h := a.Hotspots[i]
			fmt.Fprintf(stdout, "  [%-8s] %-34s Score=%.1f | %d Commits | %d Autoren | Grad=%d\n",
				strings.ToUpper(h.RiskLevel), h.File, h.HotspotScore, h.CommitCount, h.AuthorCount, h.Degree)
		}
	}

	fmt.Fprintf(stdout, "\nTemporale Co-Change-Paare (%d):\n", len(a.CoChanges))
	if len(a.CoChanges) == 0 {
		fmt.Fprintln(stdout, "  Keine Co-Change-Paare erkannt.")
	} else {
		limit := min(10, len(a.CoChanges))
		for i := 0; i < limit; i++ {
			cc := a.CoChanges[i]
			edgeHint := "Versteckte Kopplung"
			if cc.HasCodeEdge {
				edgeHint = "Code-Kante"
			}
			fmt.Fprintf(stdout, "  - %s <-> %s (%dx, %.0f%%, %s)\n",
				cc.FileA, cc.FileB, cc.CoCommits, cc.Confidence*100, edgeHint)
		}
	}

	fmt.Fprintf(stdout, "\nSubsystem-Kopplung & Instabilität (%d):\n", len(a.Subsystems))
	if len(a.Subsystems) == 0 {
		fmt.Fprintln(stdout, "  Keine Subsystem-Metriken vorhanden.")
	} else {
		limit := min(12, len(a.Subsystems))
		for i := 0; i < limit; i++ {
			s := a.Subsystems[i]
			topHub := s.TopHub
			if topHub == "" {
				topHub = "-"
			}
			fmt.Fprintf(stdout, "  - %-22s Knoten=%2d | Ca=%2d Ce=%2d | Instabilität=%.2f | Kohäsion=%.2f | Hub=%s\n",
				s.Name, s.NodeCount, s.AfferentCoupling, s.EfferentCoupling, s.Instability, s.Cohesion, topHub)
		}
	}

	fmt.Fprintf(stdout, "\nPotenzielle Orphans (%d):\n", len(a.Orphans))
	if len(a.Orphans) == 0 {
		fmt.Fprintln(stdout, "  Keine potenziellen Orphans gefunden.")
	} else {
		limit := min(10, len(a.Orphans))
		for i := 0; i < limit; i++ {
			o := a.Orphans[i]
			fmt.Fprintf(stdout, "  - %s (%s) — %s\n", o.File, o.Subsystem, o.Reason)
		}
	}

	if len(a.Findings) > 0 {
		fmt.Fprintf(stdout, "\nArchitektur-Findings (%d):\n", len(a.Findings))
		limit := min(10, len(a.Findings))
		for i := 0; i < limit; i++ {
			f := a.Findings[i]
			fmt.Fprintf(stdout, "  [%-8s] (%s) %s\n", strings.ToUpper(f.Severity), f.Category, f.Title)
			if strings.TrimSpace(f.Detail) != "" {
				fmt.Fprintf(stdout, "             %s\n", f.Detail)
			}
		}
	}
}

func runGraphPack(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	task := ""
	var focusFiles []string
	maxTokens := cliGraphV2DefaultTokens
	maxFiles := 0
	includeSnippets := false
	includeTests := false

	fs := newFlagSet("graph-pack", stderr)
	fs.StringVar(&task, "task", "", "")
	fs.Func("focus", "", func(v string) error { focusFiles = append(focusFiles, splitCSVItems(v)...); return nil })
	fs.Var((*decimalInt)(&maxTokens), "tokens", "")
	fs.Var((*decimalInt)(&maxTokens), "max-tokens", "")
	fs.Func("max-files", "", func(v string) error {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return fmt.Errorf("ungültige Dateianzahl %q (erwartet > 0)", v)
		}
		maxFiles = n
		return nil
	})
	fs.BoolVar(&includeSnippets, "snippets", false, "")
	fs.BoolVar(&includeTests, "tests", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, `Verwendung: zenit-ops graph-pack [pfad] --task "<aufgabe>" [--tokens 4000] [--snippets] [--tests]`)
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
	task = strings.TrimSpace(task)
	if maxTokens <= 0 {
		fmt.Fprintf(stderr, "Fehler: ungültiges Token-Budget %q (erwartet > 0).\n", strconv.Itoa(maxTokens))
		return 2
	}

	if task == "" {
		fmt.Fprintln(stderr, `Fehler: --task "<aufgabe>" ist erforderlich. Verwendung: zenit-ops graph-pack [pfad] --task "<aufgabe>" [--tokens 4000] [--snippets] [--tests]`)
		return 2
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

	res := codegraph.PackContext(g, absPath, codegraph.ContextPackRequest{
		Task:            task,
		FocusFiles:      focusFiles,
		MaxTokens:       maxTokens,
		MaxFiles:        maxFiles,
		IncludeSnippets: includeSnippets,
		IncludeTests:    includeTests,
	})

	fmt.Fprintf(stdout, "Zenit Ops Graph Context-Pack: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Aufgabe:             %s\n", res.Task)
	fmt.Fprintf(stdout, "  Token-Budget:        %d Tokens\n", res.TokenBudget)
	fmt.Fprintf(stdout, "  Gepackte Tokens:     ~%d Tokens (Gesamt-Repo: ~%d Tokens)\n", res.EstimatedTokens, res.FullRepoTokens)
	fmt.Fprintf(stdout, "  Token-Ersparnis:     %d%%\n", res.SavingsPercent)
	fmt.Fprintf(stdout, "  Ausgewählte Dateien: %d\n", len(res.Files))
	if len(res.RelatedRoutes) > 0 {
		fmt.Fprintf(stdout, "  Verknüpfte Routen:   %d\n", len(res.RelatedRoutes))
	}
	if len(res.RelatedTests) > 0 {
		fmt.Fprintf(stdout, "  Verknüpfte Tests:    %d\n", len(res.RelatedTests))
	}
	if len(res.CoChangeWarnings) > 0 {
		fmt.Fprintf(stdout, "  Co-Change-Warnungen: %d\n", len(res.CoChangeWarnings))
	}

	if strings.TrimSpace(res.PromptMarkdown) != "" {
		fmt.Fprintln(stdout)
		fmt.Fprintln(stdout, res.PromptMarkdown)
	}
	return 0
}
