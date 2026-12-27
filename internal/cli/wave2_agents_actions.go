package cli

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// ---------------------------------------------------------------------------
// zenit-ops agents install & delete
// ---------------------------------------------------------------------------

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
