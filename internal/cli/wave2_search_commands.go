package cli

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codeindex"
)

// ---------------------------------------------------------------------------
// 6. zenit-ops search <query> [path] [--regex] [--case] [--glob <pattern>] [--todos] [--json]
// ---------------------------------------------------------------------------

type searchCLIOutput struct {
	Mode          string                  `json:"mode"`
	Query         string                  `json:"query,omitempty"`
	Path          string                  `json:"path"`
	Regex         bool                    `json:"regex,omitempty"`
	CaseSensitive bool                    `json:"caseSensitive,omitempty"`
	Glob          string                  `json:"glob,omitempty"`
	Count         int                     `json:"count"`
	Matches       []codeindex.SearchMatch `json:"matches,omitempty"`
	Todos         []codeindex.TodoItem    `json:"todos,omitempty"`
}

func runSearchCommand(args []string, stdout, stderr io.Writer, dataDir string) int {
	var (
		useRegex      bool
		caseSensitive bool
		pathGlob      string
		todosMode     bool
		asJSON        bool
		limit         int
		contextLines  int
		repoArg       string
		pathExplicit  bool
		positional    []string
	)

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--regex" || arg == "-E":
			useRegex = true
		case strings.HasPrefix(arg, "--regex="):
			v, err := parseCLIBoolArg(arg, "--regex=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --regex: %s\n", arg)
				return 2
			}
			useRegex = v
		case arg == "--case" || arg == "-c" || arg == "--case-sensitive":
			caseSensitive = true
		case strings.HasPrefix(arg, "--case="):
			v, err := parseCLIBoolArg(arg, "--case=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --case: %s\n", arg)
				return 2
			}
			caseSensitive = v
		case strings.HasPrefix(arg, "--case-sensitive="):
			v, err := parseCLIBoolArg(arg, "--case-sensitive=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --case-sensitive: %s\n", arg)
				return 2
			}
			caseSensitive = v
		case arg == "--glob" || arg == "-g":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --glob benötigt ein Dateimuster (z. B. *.go oder src/**/*.ts).")
				return 2
			}
			i++
			pathGlob = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--glob="):
			pathGlob = strings.TrimSpace(strings.TrimPrefix(arg, "--glob="))
		case arg == "--todos" || arg == "-t":
			todosMode = true
		case strings.HasPrefix(arg, "--todos="):
			v, err := parseCLIBoolArg(arg, "--todos=")
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --todos: %s\n", arg)
				return 2
			}
			todosMode = v
		case arg == "--limit" || arg == "-l":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --limit benötigt eine positive Ganzzahl.")
				return 2
			}
			i++
			n, err := parsePositiveIntArg(args[i])
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiges Limit %q (erwartet >= 1).\n", args[i])
				return 2
			}
			limit = n
		case strings.HasPrefix(arg, "--limit="):
			raw := strings.TrimPrefix(arg, "--limit=")
			n, err := parsePositiveIntArg(raw)
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiges Limit %q (erwartet >= 1).\n", raw)
				return 2
			}
			limit = n
		case arg == "--context" || arg == "-C":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --context benötigt eine Ganzzahl >= 0.")
				return 2
			}
			i++
			n, err := parseNonNegIntArg(args[i])
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --context %q (erwartet >= 0).\n", args[i])
				return 2
			}
			contextLines = n
		case strings.HasPrefix(arg, "--context="):
			raw := strings.TrimPrefix(arg, "--context=")
			n, err := parseNonNegIntArg(raw)
			if err != nil {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --context %q (erwartet >= 0).\n", raw)
				return 2
			}
			contextLines = n
		case arg == "--path" || arg == "-p":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --path benötigt ein Verzeichnis.")
				return 2
			}
			i++
			repoArg = args[i]
			pathExplicit = true
		case strings.HasPrefix(arg, "--path="):
			repoArg = strings.TrimPrefix(arg, "--path=")
			pathExplicit = true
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
			fmt.Fprintln(stdout, "Verwendung: zenit-ops search <query> [pfad] [--regex] [--case] [--glob <muster>] [--todos] [--limit N] [--context N] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für search: %s\n", arg)
			return 2
		default:
			positional = append(positional, arg)
		}
	}

	query := ""
	if !pathExplicit {
		repoArg = "."
	}

	if todosMode {
		switch len(positional) {
		case 0:
		case 1:
			if !pathExplicit && isExistingDirPath(positional[0]) {
				repoArg = positional[0]
			} else {
				query = strings.TrimSpace(positional[0])
			}
		case 2:
			if pathExplicit {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für search --todos: %s\n", positional[1])
				return 2
			}
			if isExistingDirPath(positional[0]) && !isExistingDirPath(positional[1]) {
				repoArg = positional[0]
				query = strings.TrimSpace(positional[1])
			} else {
				query = strings.TrimSpace(positional[0])
				repoArg = positional[1]
			}
		default:
			fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für search --todos: %s\n", positional[2])
			return 2
		}
	} else {
		switch len(positional) {
		case 0:
			fmt.Fprintln(stderr, "Fehler: Suchbegriff oder --todos erforderlich. Verwendung: zenit-ops search <query> [pfad] [--regex] [--case] [--glob <muster>] [--todos] [--json]")
			return 2
		case 1:
			query = strings.TrimSpace(positional[0])
		case 2:
			if pathExplicit {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für search: %s\n", positional[1])
				return 2
			}
			query = strings.TrimSpace(positional[0])
			repoArg = positional[1]
		default:
			fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für search: %s\n", positional[2])
			return 2
		}
		if query == "" {
			fmt.Fprintln(stderr, "Fehler: Suchbegriff darf nicht leer sein.")
			return 2
		}
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	resolvedDataDir := resolveDataDir(dataDir)
	ws := resolveWorkspaceConfigForCLI(resolvedDataDir, absPath)
	targets := resolveSearchTargetsForCLI(ws)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if todosMode {
		todoLimit := limit
		if todoLimit <= 0 {
			todoLimit = cliWave2DefaultTodoLimit
		}
		todos, err := codeindex.ScanTodos(ctx, targets, todoLimit)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler beim TODO-Scan: %v\n", err)
			return 1
		}
		filtered, err := filterCLITodos(todos, query, pathGlob, useRegex, caseSensitive)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler in Suchmuster: %v\n", err)
			return 2
		}
		if asJSON {
			return writeCLIJSON(stdout, searchCLIOutput{
				Mode:          "todos",
				Query:         query,
				Path:          absPath,
				Regex:         useRegex,
				CaseSensitive: caseSensitive,
				Glob:          pathGlob,
				Count:         len(filtered),
				Todos:         filtered,
			})
		}
		printSearchTodosReport(stdout, absPath, len(targets) > 1, query, pathGlob, filtered)
		return 0
	}

	searchLimit := limit
	if searchLimit <= 0 {
		searchLimit = cliWave2DefaultSearchLimit
	}
	matches, err := codeindex.SearchReposWithOptions(ctx, targets, codeindex.SearchOptions{
		Query:         query,
		Limit:         searchLimit,
		Regex:         useRegex,
		CaseSensitive: caseSensitive,
		PathGlob:      pathGlob,
		ContextLines:  contextLines,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Fehler bei der Code-Suche: %v\n", err)
		if strings.Contains(strings.ToLower(err.Error()), "regex") {
			return 2
		}
		return 1
	}

	if asJSON {
		return writeCLIJSON(stdout, searchCLIOutput{
			Mode:          "search",
			Query:         query,
			Path:          absPath,
			Regex:         useRegex,
			CaseSensitive: caseSensitive,
			Glob:          pathGlob,
			Count:         len(matches),
			Matches:       matches,
		})
	}

	printSearchMatchesReport(stdout, absPath, len(targets) > 1, query, pathGlob, useRegex, caseSensitive, matches)
	return 0
}
