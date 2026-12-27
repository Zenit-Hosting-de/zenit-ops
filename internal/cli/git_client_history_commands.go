package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

type gitLogOutput struct {
	RepoPath string                  `json:"repoPath"`
	Count    int                     `json:"count"`
	Commits  []gitops.CommitLogEntry `json:"commits"`
}

func runGitLog(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	limit := cliGitDefaultLogLim
	skip := 0
	query := ""
	branch := ""
	author := ""
	filePath := ""
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--limit" || arg == "-n":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --limit benötigt eine positive Ganzzahl.")
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --limit %q (erwartet >= 1).\n", args[i])
				return 2
			}
			limit = n
		case strings.HasPrefix(arg, "--limit="):
			raw := strings.TrimPrefix(arg, "--limit=")
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --limit %q (erwartet >= 1).\n", raw)
				return 2
			}
			limit = n
		case arg == "--skip":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --skip benötigt eine Ganzzahl >= 0.")
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --skip %q (erwartet >= 0).\n", args[i])
				return 2
			}
			skip = n
		case strings.HasPrefix(arg, "--skip="):
			raw := strings.TrimPrefix(arg, "--skip=")
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --skip %q (erwartet >= 0).\n", raw)
				return 2
			}
			skip = n
		case arg == "--query" || arg == "-q":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --query benötigt einen Suchbegriff.")
				return 2
			}
			i++
			query = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--query="):
			query = strings.TrimSpace(strings.TrimPrefix(arg, "--query="))
		case arg == "--branch" || arg == "-b":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --branch benötigt einen Branch-Namen.")
				return 2
			}
			i++
			branch = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--branch="):
			branch = strings.TrimSpace(strings.TrimPrefix(arg, "--branch="))
		case arg == "--author":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --author benötigt einen Autorennamen.")
				return 2
			}
			i++
			author = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--author="):
			author = strings.TrimSpace(strings.TrimPrefix(arg, "--author="))
		case arg == "--file":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --file benötigt einen Dateipfad.")
				return 2
			}
			i++
			filePath = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--file="):
			filePath = strings.TrimSpace(strings.TrimPrefix(arg, "--file="))
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseGitClientBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git log [pfad] [--limit 20] [--query <text>] [--branch <name>] [--author <name>] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git log: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git log: %s\n", arg)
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

	ctx, cancel := context.WithTimeout(context.Background(), cliGitLocalTimeout)
	defer cancel()

	commits, err := gitops.CommitLog(ctx, absPath, query, branch, author, filePath, limit, skip)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Laden der Commit-Historie: %s\n", sanitizeGitClientText(err.Error()))
		return 1
	}
	if commits == nil {
		commits = []gitops.CommitLogEntry{}
	}

	if asJSON {
		return writeCLIJSON(stdout, gitLogOutput{
			RepoPath: absPath,
			Count:    len(commits),
			Commits:  commits,
		})
	}

	printGitCommitLog(stdout, absPath, commits)
	return 0
}

func runGitShow(args []string, stdout, stderr io.Writer) int {
	sha := ""
	repoArg := "."
	pathSet := false
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseGitClientBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git show <sha> [pfad] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git show: %s\n", arg)
			return 2
		default:
			if sha == "" {
				sha = strings.TrimSpace(arg)
				continue
			}
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git show: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	if sha == "" {
		fmt.Fprintln(stderr, "Fehler: <sha> ist erforderlich (Verwendung: zenit-ops git show <sha> [pfad]).")
		return 2
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliGitLocalTimeout)
	defer cancel()

	detail, err := gitops.CommitDetails(ctx, absPath, sha)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Laden der Commit-Details: %s\n", sanitizeGitClientText(err.Error()))
		return 1
	}
	if detail.Files == nil {
		detail.Files = []gitops.CommitFileStat{}
	}
	if detail.Commit.Parents == nil {
		detail.Commit.Parents = []string{}
	}
	if detail.Commit.Refs == nil {
		detail.Commit.Refs = []string{}
	}

	if asJSON {
		return writeCLIJSON(stdout, detail)
	}

	printGitCommitDetail(stdout, detail)
	return 0
}

func printGitCommitLog(stdout io.Writer, absPath string, commits []gitops.CommitLogEntry) {
	fmt.Fprintf(stdout, "Zenit Ops Git-Log: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Commits:      %d\n", len(commits))
	if len(commits) == 0 {
		fmt.Fprintln(stdout, "\n  Keine Commits gefunden.")
		return
	}
	fmt.Fprintln(stdout)
	for _, c := range commits {
		short := strings.TrimSpace(c.Short)
		if short == "" {
			short = gitClientShortSHA(c.Hash)
		}
		refTag := ""
		if len(c.Refs) > 0 {
			refTag = " (" + strings.Join(c.Refs, ", ") + ")"
		}
		datePart := strings.TrimSpace(c.RelativeDate)
		if datePart == "" {
			datePart = strings.TrimSpace(c.Date)
		}
		fmt.Fprintf(stdout, "  %s  %s%s\n", fallbackDash(short), c.Subject, refTag)
		fmt.Fprintf(stdout, "           %s  |  %s\n", fallbackDash(c.Author), fallbackDash(datePart))
	}
}

func printGitCommitDetail(stdout io.Writer, detail gitops.CommitDetail) {
	c := detail.Commit
	short := strings.TrimSpace(c.Short)
	if short == "" {
		short = gitClientShortSHA(c.Hash)
	}
	fmt.Fprintf(stdout, "Zenit Ops Git Commit-Details: %s\n", fallbackDash(short))
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Hash:         %s\n", fallbackDash(c.Hash))
	authorLine := fallbackDash(c.Author)
	if strings.TrimSpace(c.Email) != "" {
		authorLine = fmt.Sprintf("%s <%s>", authorLine, c.Email)
	}
	fmt.Fprintf(stdout, "  Autor:        %s\n", authorLine)
	dateLine := fallbackDash(c.Date)
	if strings.TrimSpace(c.RelativeDate) != "" {
		dateLine = fmt.Sprintf("%s (%s)", dateLine, c.RelativeDate)
	}
	fmt.Fprintf(stdout, "  Datum:        %s\n", dateLine)
	if len(c.Refs) > 0 {
		fmt.Fprintf(stdout, "  Referenzen:   %s\n", strings.Join(c.Refs, ", "))
	}
	fmt.Fprintf(stdout, "  Betreff:      %s\n", fallbackDash(c.Subject))
	if strings.TrimSpace(c.Body) != "" {
		fmt.Fprintln(stdout, "\n  Beschreibung:")
		for _, line := range strings.Split(strings.TrimSpace(c.Body), "\n") {
			fmt.Fprintf(stdout, "    %s\n", line)
		}
	}

	fmt.Fprintf(stdout, "\n  Geänderte Dateien (%d):\n", len(detail.Files))
	if len(detail.Files) == 0 {
		fmt.Fprintln(stdout, "    (keine)")
	} else {
		for _, f := range detail.Files {
			fmt.Fprintf(stdout, "    [%-2s] +%d / -%d  %s\n",
				fallbackDash(f.Status), f.Additions, f.Deletions, formatGitChangePath(f.OldPath, f.Path))
		}
	}

	if strings.TrimSpace(detail.Diff) != "" {
		fmt.Fprintln(stdout, "\nDiff:")
		fmt.Fprint(stdout, detail.Diff)
		if !strings.HasSuffix(detail.Diff, "\n") {
			fmt.Fprintln(stdout)
		}
	}
}
