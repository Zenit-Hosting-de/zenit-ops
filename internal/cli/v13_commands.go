package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/apistudio"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/browser"
)

func runAPIRoutes(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."
	methodFilter := ""
	pathFilter := ""

	fs := newFlagSet("api-routes", stderr)
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops api-routes [pfad] [--method GET|POST|...] [--filter <text>]")
	}
	fs.StringVar(&methodFilter, "method", "", "")
	fs.StringVar(&methodFilter, "m", "", "")
	fs.StringVar(&pathFilter, "filter", "", "")
	fs.StringVar(&pathFilter, "f", "", "")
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
	methodFilter = strings.ToUpper(strings.TrimSpace(methodFilter))
	pathFilter = strings.TrimSpace(pathFilter)

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	resolvedDataDir := resolveDataDir(dataDir)
	ws := resolveWorkspaceConfigForCLI(resolvedDataDir, absPath)

	allRoutes := apistudio.DiscoverRoutes(ws)
	baseURLHint := apistudio.InferBaseURL(ws)

	pathFilterLower := strings.ToLower(pathFilter)
	filtered := make([]apistudio.DiscoveredRoute, 0, len(allRoutes))
	for _, rt := range allRoutes {
		if methodFilter != "" && !strings.EqualFold(rt.Method, methodFilter) {
			continue
		}
		if pathFilterLower != "" && !strings.Contains(strings.ToLower(rt.Path), pathFilterLower) {
			continue
		}
		filtered = append(filtered, rt)
	}

	fmt.Fprintf(stdout, "Zenit Ops API-Routen: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Basis-URL (Hinweis): %s\n", baseURLHint)
	if methodFilter != "" || pathFilter != "" {
		var activeFilters []string
		if methodFilter != "" {
			activeFilters = append(activeFilters, "Methode="+methodFilter)
		}
		if pathFilter != "" {
			activeFilters = append(activeFilters, fmt.Sprintf("Filter=%q", pathFilter))
		}
		fmt.Fprintf(stdout, "  Aktive Filter:       %s\n", strings.Join(activeFilters, ", "))
		fmt.Fprintf(stdout, "  Gefundene Routen:    %d (gesamt im Workspace: %d)\n", len(filtered), len(allRoutes))
	} else {
		fmt.Fprintf(stdout, "  Gefundene Routen:    %d\n", len(filtered))
	}

	if len(filtered) == 0 {
		if len(allRoutes) == 0 {
			fmt.Fprintln(stdout, "\n  Keine HTTP-Routen im Workspace erkannt.")
		} else {
			fmt.Fprintln(stdout, "\n  Keine HTTP-Routen für die gewählten Filter gefunden.")
		}
		return 0
	}

	methodW := len("METHOD")
	pathW := len("PATH")
	fwW := len("FRAMEWORK")
	for _, rt := range filtered {
		if len(rt.Method) > methodW {
			methodW = len(rt.Method)
		}
		if len(rt.Path) > pathW {
			pathW = len(rt.Path)
		}
		if len(rt.Framework) > fwW {
			fwW = len(rt.Framework)
		}
	}
	if methodW < 6 {
		methodW = 6
	}
	if pathW < 20 {
		pathW = 20
	}
	if fwW < 12 {
		fwW = 12
	}

	fmt.Fprintln(stdout)
	rowFmt := fmt.Sprintf("  %%-%ds  %%-%ds  %%-%ds  %%s\n", methodW, pathW, fwW)
	fmt.Fprintf(stdout, rowFmt, "METHOD", "PATH", "FRAMEWORK", "FILE:LINE")
	fmt.Fprintf(stdout, rowFmt,
		strings.Repeat("-", methodW),
		strings.Repeat("-", pathW),
		strings.Repeat("-", fwW),
		strings.Repeat("-", 24),
	)

	for _, rt := range filtered {
		loc := rt.File
		if rt.Line > 0 {
			loc = fmt.Sprintf("%s:%d", rt.File, rt.Line)
		}
		fw := rt.Framework
		if fw == "" {
			fw = "-"
		}
		fmt.Fprintf(stdout, rowFmt, rt.Method, rt.Path, fw, loc)
	}
	return 0
}

func runAudit(args []string, stdout, stderr io.Writer, dataDir string) int {
	return runAuditWithRunner(args, stdout, stderr, dataDir, nil)
}

func evaluateAuditGate(report browser.PageAuditReport, minScore int, minScoreSet, strict bool) (failed bool, reasons []string) {
	if minScoreSet && report.OverallScore < minScore {
		reasons = append(reasons, fmt.Sprintf("Gesamt-Score %d liegt unter --min-score %d", report.OverallScore, minScore))
	}
	if strict && report.Metrics.ConsoleErrors > 0 {
		reasons = append(reasons, fmt.Sprintf("%d Konsolenfehler erkannt (--strict)", report.Metrics.ConsoleErrors))
	}
	return len(reasons) > 0, reasons
}

func runAuditWithRunner(
	args []string,
	stdout, stderr io.Writer,
	dataDir string,
	auditFn func(ctx context.Context, targetURL string) (browser.PageAuditReport, error),
) int {
	targetURL := ""
	minScore := 0
	minScoreSet := false
	minScoreRaw := ""
	strict := false
	asJSON := false

	fs := newFlagSet("audit", stderr)
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops audit <url> [--min-score <0-100>] [--strict] [--json]")
	}
	fs.Func("min-score", "", func(v string) error { minScoreRaw, minScoreSet = v, true; return nil })
	fs.BoolVar(&strict, "strict", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für audit: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		targetURL = strings.TrimSpace(pos[0])
	}
	if minScoreSet {
		n, err := strconv.Atoi(strings.TrimSpace(minScoreRaw))
		if err != nil || n < 0 || n > 100 {
			fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --min-score %q (erwartet 0–100).\n", minScoreRaw)
			return 2
		}
		minScore = n
	}

	if targetURL == "" {
		fmt.Fprintln(stderr, "Fehler: Ziel-URL ist erforderlich. Verwendung: zenit-ops audit <url> [--min-score <0-100>] [--strict] [--json]")
		return 2
	}

	parsed, err := url.Parse(targetURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || strings.TrimSpace(parsed.Host) == "" {
		fmt.Fprintf(stderr, "Fehler: ungültige URL %q (erwartet http:// oder https://).\n", targetURL)
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	var report browser.PageAuditReport
	if auditFn != nil {
		report, err = auditFn(ctx, targetURL)
	} else {
		resolvedDataDir := resolveDataDir(dataDir)
		mgr := browser.NewManager(resolvedDataDir)
		defer func() {
			_ = mgr.Close()
		}()
		report, err = mgr.AuditPage(ctx, targetURL)
	}
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Browser-Audit: %v\n", err)
		return 1
	}

	if asJSON {
		if code := writeCLIJSON(stdout, report); code != 0 {
			return code
		}
	} else {
		printAuditReport(stdout, report)
	}

	if failed, reasons := evaluateAuditGate(report, minScore, minScoreSet, strict); failed {
		fmt.Fprintf(stderr, "CI-Gate fehlgeschlagen: %s\n", strings.Join(reasons, "; "))
		return 1
	}
	return 0
}

func printAuditReport(stdout io.Writer, report browser.PageAuditReport) {
	title := strings.TrimSpace(report.Title)
	if title == "" {
		title = "(ohne Titel)"
	}
	lang := strings.TrimSpace(report.Lang)
	if lang == "" {
		lang = "(nicht gesetzt)"
	}
	viewportLabel := "Nein"
	if report.HasViewport {
		viewportLabel = "Ja"
	}

	fmt.Fprintf(stdout, "Zenit Ops Live Browser-Audit: %s\n", report.URL)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Titel:           %s\n", title)
	fmt.Fprintf(stdout, "  Sprache (lang):  %s\n", lang)
	fmt.Fprintf(stdout, "  Viewport-Meta:   %s\n", viewportLabel)
	fmt.Fprintf(stdout, "  Audit-Dauer:     %d ms\n", report.DurationMs)

	fmt.Fprintln(stdout, "\nBewertung & Scores:")
	fmt.Fprintf(stdout, "  Gesamt-Score:            %3d/100 (Note %s)\n", report.OverallScore, report.Grade)
	fmt.Fprintf(stdout, "  Barrierefreiheit (A11y): %3d/100\n", report.A11yScore)
	fmt.Fprintf(stdout, "  Performance:             %3d/100\n", report.PerfScore)
	fmt.Fprintf(stdout, "  DOM-Hygiene:             %3d/100\n", report.HygieneScore)

	m := report.Metrics
	fmt.Fprintln(stdout, "\nKennzahlen (Metriken):")
	fmt.Fprintf(stdout, "  TTFB:                    %d ms\n", m.TTFBMs)
	fmt.Fprintf(stdout, "  DOMContentLoaded:        %d ms\n", m.DOMContentLoadedMs)
	fmt.Fprintf(stdout, "  Ladezeit (Load):         %d ms\n", m.LoadTimeMs)
	fmt.Fprintf(stdout, "  DOM-Knoten:              %d\n", m.DOMNodeCount)
	fmt.Fprintf(stdout, "  Ressourcen:              %d\n", m.ResourceCount)
	fmt.Fprintf(stdout, "  Bilder:                  %d (ohne alt: %d)\n", m.ImageCount, m.MissingAltImages)
	fmt.Fprintf(stdout, "  Unbeschriftete Controls: %d\n", m.UnlabeledControls)
	fmt.Fprintf(stdout, "  Doppelte IDs:            %d\n", m.DuplicateIDCount)
	fmt.Fprintf(stdout, "  Überschriften:           %d (<h1>: %d)\n", m.HeadingCount, m.H1Count)
	fmt.Fprintf(stdout, "  Konsolen-Fehler:         %d\n", m.ConsoleErrors)
	fmt.Fprintf(stdout, "  Netzwerk-Fehler:         %d\n", m.NetworkErrors)

	if len(report.Findings) == 0 {
		fmt.Fprintln(stdout, "\nFindings (0): Keine Probleme gefunden.")
	} else {
		fmt.Fprintf(stdout, "\nFindings (%d):\n", len(report.Findings))
		for _, f := range report.Findings {
			sev := strings.ToUpper(strings.TrimSpace(f.Severity))
			if sev == "" {
				sev = "INFO"
			}
			cat := strings.TrimSpace(f.Category)
			if cat == "" {
				cat = "general"
			}
			countSuffix := ""
			if f.Count > 0 {
				countSuffix = fmt.Sprintf(" [%dx]", f.Count)
			}
			fmt.Fprintf(stdout, "  [%-8s] (%s) %s%s\n", sev, cat, f.Title, countSuffix)
			if strings.TrimSpace(f.Detail) != "" {
				fmt.Fprintf(stdout, "             Detail:   %s\n", f.Detail)
			}
			if strings.TrimSpace(f.Selector) != "" {
				fmt.Fprintf(stdout, "             Selektor: %s\n", f.Selector)
			}
		}
	}

	if strings.TrimSpace(report.Summary) != "" {
		fmt.Fprintf(stdout, "\nZusammenfassung: %s\n", report.Summary)
	}
}
