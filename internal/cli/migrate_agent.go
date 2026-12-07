package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func runMigrateAgent(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	opts := config.DefaultAgentMigrationOptions()
	var asJSON, noClaude, keepLegacy bool

	fs := newFlagSet("migrate-agent", stderr)
	fs.Usage = func() { printMigrateAgentUsage(stdout) }
	fs.BoolVar(&opts.DryRun, "dry-run", opts.DryRun, "")
	fs.BoolVar(&noClaude, "no-claude", false, "")
	fs.BoolVar(&keepLegacy, "keep-legacy", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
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
	if noClaude {
		opts.IncludeClaude = false
	}
	if keepLegacy {
		opts.RemoveEmptyLegacy = false
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	res, err := config.MigrateAgentDir(absPath, opts)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler bei der Agent-Migration: %v\n", err)
		return 1
	}

	if asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(res); err != nil {
			fmt.Fprintf(stderr, "Fehler beim Kodieren der JSON-Ausgabe: %v\n", err)
			return 1
		}
		return 0
	}

	if res.DryRun {
		fmt.Fprintf(stdout, "Zenit Ops Agent-Migration (Dry-Run Vorschau): %s\n", res.WorkspacePath)
	} else {
		fmt.Fprintf(stdout, "Zenit Ops Agent-Migration (.agent/): %s\n", res.WorkspacePath)
	}
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Zielverzeichnis: %s/\n", res.TargetDir)
	fmt.Fprintf(stdout, "  Status:          %s\n", res.Summary)

	if len(res.Migrated) > 0 {
		fmt.Fprintf(stdout, "\n  Migriert (%d):\n", len(res.Migrated))
		for _, p := range res.Migrated {
			fmt.Fprintf(stdout, "    + %s\n", p)
		}
	}
	if len(res.Merged) > 0 {
		fmt.Fprintf(stdout, "\n  Zusammengeführt (%d):\n", len(res.Merged))
		for _, p := range res.Merged {
			fmt.Fprintf(stdout, "    ~ %s\n", p)
		}
	}
	if len(res.ClaudeImported) > 0 {
		fmt.Fprintf(stdout, "\n  Aus .claude/ / CLAUDE.md importiert (lesend, %d):\n", len(res.ClaudeImported))
		for _, p := range res.ClaudeImported {
			fmt.Fprintf(stdout, "    + %s\n", p)
		}
	}
	if len(res.Skipped) > 0 {
		fmt.Fprintf(stdout, "\n  Übersprungen (%d):\n", len(res.Skipped))
		for _, p := range res.Skipped {
			fmt.Fprintf(stdout, "    = %s\n", p)
		}
	}
	if len(res.RemovedLegacy) > 0 {
		fmt.Fprintf(stdout, "\n  Legacy-Pfade bereinigt (%d):\n", len(res.RemovedLegacy))
		for _, p := range res.RemovedLegacy {
			fmt.Fprintf(stdout, "    - %s\n", p)
		}
	}
	return 0
}

func printMigrateAgentUsage(w io.Writer) {
	fmt.Fprintln(w, `Verwendung: zenit-ops migrate-agent [pfad] [optionen]

Migriert Legacy-Agent-Ordner (.agents/, .agentsignore sowie optional lesend
.claude/ & CLAUDE.md) nicht-destruktiv in das kanonische .agent/-Layout.

Optionen:
  --dry-run       Nur Vorschau aller geplanten Schritte ohne Dateisystem-Änderungen
  --no-claude     Überspringt den nicht-destruktiven Import aus .claude/ & CLAUDE.md
  --keep-legacy   Behält Legacy-.agents/-Dateien & .agentsignore nach dem Kopieren
  --json          Gibt das Migrationsergebnis als strukturiertes JSON aus
  --help, -h      Diese Hilfe anzeigen`)
}
