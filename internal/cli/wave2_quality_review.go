package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/quality"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
)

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
