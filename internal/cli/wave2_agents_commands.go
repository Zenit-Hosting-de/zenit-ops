package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// ---------------------------------------------------------------------------
// 3. zenit-ops agents <list|catalog|install|delete> [args] [--path ...] [--overwrite] [--json]
// ---------------------------------------------------------------------------

type agentsListOutput struct {
	Path   string             `json:"path"`
	Count  int                `json:"count"`
	Agents []config.AgentFile `json:"agents"`
}

type agentsCatalogOutput struct {
	Count      int                       `json:"count"`
	Categories []string                  `json:"categories"`
	Templates  []config.SubagentTemplate `json:"templates"`
}

type agentsInstallOutput struct {
	Path           string                `json:"path"`
	Overwrite      bool                  `json:"overwrite"`
	InstalledCount int                   `json:"installedCount"`
	Installed      []config.SubagentSpec `json:"installed"`
}

type agentsDeleteOutput struct {
	Path    string   `json:"path"`
	Deleted []string `json:"deleted"`
}

func runAgentsCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printAgentsUsage(stdout)
		return 0
	}

	sub := strings.ToLower(strings.TrimSpace(args[0]))
	switch sub {
	case "", "help", "--help", "-h":
		printAgentsUsage(stdout)
		return 0
	case "list", "ls":
		return runAgentsList(args[1:], stdout, stderr)
	case "catalog":
		return runAgentsCatalog(args[1:], stdout, stderr)
	case "install", "add":
		return runAgentsInstall(args[1:], stdout, stderr)
	case "delete", "rm", "remove":
		return runAgentsDelete(args[1:], stdout, stderr)
	default:
		if strings.HasPrefix(sub, "-") {
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für agents: %s\n", sub)
			return 2
		}
		fmt.Fprintf(stderr, "Fehler: unbekannter agents-Unterbefehl %q (verfügbar: list, catalog, install, delete).\n", sub)
		return 2
	}
}

func printAgentsUsage(w io.Writer) {
	fmt.Fprintln(w, "Zenit Ops Subagents CLI (.agent/agents/*.md & 12 Built-in-Spezialisten)")
	fmt.Fprintln(w, "=======================================================================")
	fmt.Fprintln(w, "Verwendung:")
	fmt.Fprintln(w, "  zenit-ops agents list [pfad] [--path <pfad>] [--json]")
	fmt.Fprintln(w, "      Installierte Subagents im Workspace auflisten")
	fmt.Fprintln(w, "  zenit-ops agents catalog [--category <kat>] [--recommended] [--path <pfad>] [--json]")
	fmt.Fprintln(w, "      Alle 12 kuratierten Spezialisten-Vorlagen anzeigen")
	fmt.Fprintln(w, "  zenit-ops agents install <id|all|recommended> [id2...] [--path <pfad>] [--overwrite] [--json]")
	fmt.Fprintln(w, "      Einzelne oder mehrere Spezialisten-Vorlagen installieren")
	fmt.Fprintln(w, "  zenit-ops agents delete <id> [id2...] [--path <pfad>] [--json]")
	fmt.Fprintln(w, "      Installierten Subagent aus .agent/agents/ entfernen")
}

func runAgentsList(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	asJSON := false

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
			pathSet = true
		case strings.HasPrefix(arg, "--path="):
			repoArg = strings.TrimPrefix(arg, "--path=")
			pathSet = true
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
			fmt.Fprintln(stdout, "Verwendung: zenit-ops agents list [pfad] [--path <pfad>] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für agents list: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für agents list: %s\n", arg)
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

	agents, err := config.ListSubagents(absPath)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Auflisten der Subagents: %v\n", err)
		return 1
	}

	if asJSON {
		return writeCLIJSON(stdout, agentsListOutput{
			Path:   absPath,
			Count:  len(agents),
			Agents: agents,
		})
	}

	fmt.Fprintf(stdout, "Zenit Ops Subagents: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Installiert: %d Subagent(s)\n", len(agents))

	if len(agents) == 0 {
		fmt.Fprintln(stdout, "\n  Keine Subagents in .agent/agents/ gefunden.")
		fmt.Fprintln(stdout, "  Tipp: zenit-ops agents catalog  |  zenit-ops agents install recommended")
		return 0
	}

	fmt.Fprintln(stdout)
	for _, a := range agents {
		if a.Spec != nil {
			s := a.Spec
			builtinTag := ""
			if s.Builtin {
				builtinTag = " [BUILTIN]"
			}
			wtTag := ""
			if s.Worktree {
				wtTag = " [WORKTREE]"
			}
			fmt.Fprintf(stdout, "  %-24s %-12s %-15s %s%s%s\n",
				s.ID, fallbackDash(s.Category), fallbackDash(s.Access), fallbackDash(s.Title), builtinTag, wtTag)
			fmt.Fprintf(stdout, "    Datei: %s  |  Tier: %s  |  Modell: %s\n",
				a.Path, fallbackDash(s.Tier), fallbackDash(s.Model))
			if strings.TrimSpace(s.Description) != "" {
				fmt.Fprintf(stdout, "    %s\n", s.Description)
			}
		} else {
			fmt.Fprintf(stdout, "  %-24s %s\n", a.Name, a.Path)
		}
	}
	return 0
}

func runAgentsCatalog(args []string, stdout, stderr io.Writer) int {
	categoryFilter := ""
	onlyRecommended := false
	repoArg := ""
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--category" || arg == "-c":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --category benötigt eine Kategorie (z. B. security, quality, performance, ui, api).")
				return 2
			}
			i++
			categoryFilter = strings.ToLower(strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "--category="):
			categoryFilter = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(arg, "--category=")))
		case arg == "--recommended" || arg == "-r":
			onlyRecommended = true
		case strings.HasPrefix(arg, "--recommended="):
			v, err := parseCLIBoolArg(arg, "--recommended=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --recommended: %s\n", arg)
				return 2
			}
			onlyRecommended = v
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
			fmt.Fprintln(stdout, "Verwendung: zenit-ops agents catalog [--category <kat>] [--recommended] [--path <pfad>] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für agents catalog: %s\n", arg)
			return 2
		default:
			if repoArg != "" {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für agents catalog: %s\n", arg)
				return 2
			}
			repoArg = arg
		}
	}

	installedSet := make(map[string]bool)
	if strings.TrimSpace(repoArg) != "" {
		absPath, err := resolveExistingDir(repoArg)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 1
		}
		if existing, err := config.ListSubagents(absPath); err == nil {
			for _, a := range existing {
				if a.Spec != nil && a.Spec.ID != "" {
					installedSet[a.Spec.ID] = true
				}
			}
		}
	}

	all := config.BuiltinSubagentCatalog()
	filtered := make([]config.SubagentTemplate, 0, len(all))
	for _, tpl := range all {
		if categoryFilter != "" && !strings.EqualFold(tpl.Category, categoryFilter) {
			continue
		}
		if onlyRecommended && !tpl.Recommended {
			continue
		}
		filtered = append(filtered, tpl)
	}

	if asJSON {
		return writeCLIJSON(stdout, agentsCatalogOutput{
			Count:      len(filtered),
			Categories: config.SubagentCategories(),
			Templates:  filtered,
		})
	}

	fmt.Fprintf(stdout, "Zenit Ops Subagent-Katalog (%d/%d Vorlagen)\n", len(filtered), len(all))
	fmt.Fprintln(stdout, "================================================================")
	if len(filtered) == 0 {
		fmt.Fprintln(stdout, "  Keine passenden Vorlagen für die gewählten Filter gefunden.")
		return 0
	}

	for _, tpl := range filtered {
		recTag := ""
		if tpl.Recommended {
			recTag = " [EMPFOHLEN]"
		}
		instTag := ""
		if installedSet[tpl.ID] {
			instTag = " [INSTALLIERT]"
		}
		fmt.Fprintf(stdout, "  %-24s [%-12s] %-15s %s%s%s\n",
			tpl.ID, tpl.Category, tpl.Spec.Access, tpl.Title, recTag, instTag)
		fmt.Fprintf(stdout, "    %s\n", tpl.Description)
	}
	fmt.Fprintln(stdout, "\n  Installieren: zenit-ops agents install <id|recommended|all> [--path <pfad>] [--overwrite]")
	return 0
}
