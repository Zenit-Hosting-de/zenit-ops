package cli

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

type gitStashListOutput struct {
	RepoPath string              `json:"repoPath"`
	Count    int                 `json:"count"`
	Stashes  []gitops.StashEntry `json:"stashes"`
}

func runGitStatus(args []string, stdout, stderr io.Writer) int {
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
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git status [pfad] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git status: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git status: %s\n", arg)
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

	status := gitops.WorkingStatus(ctx, absPath)
	if asJSON {
		if code := writeCLIJSON(stdout, status); code != 0 {
			return code
		}
		if !status.IsGitRepo {
			return 1
		}
		return 0
	}

	printGitWorkingStatus(stdout, status)
	if !status.IsGitRepo {
		return 1
	}
	return 0
}

func runGitStage(args []string, stdout, stderr io.Writer) int {
	return runGitStageOrUnstage(true, args, stdout, stderr)
}

func runGitUnstage(args []string, stdout, stderr io.Writer) int {
	return runGitStageOrUnstage(false, args, stdout, stderr)
}

func runGitStageOrUnstage(isStage bool, args []string, stdout, stderr io.Writer) int {
	cmdName := "stage"
	if !isStage {
		cmdName = "unstage"
	}

	all := false
	asJSON := false
	afterDashDash := false
	var preDashPositionals []string
	var postDashFiles []string

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if afterDashDash {
			postDashFiles = append(postDashFiles, arg)
			continue
		}
		switch {
		case arg == "--":
			afterDashDash = true
		case arg == "--all" || arg == "-A":
			all = true
		case strings.HasPrefix(arg, "--all="):
			v, ok := parseGitClientBoolFlag(arg, "--all=", stderr)
			if !ok {
				return 2
			}
			all = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseGitClientBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintf(stdout, "Verwendung: zenit-ops git %s [pfad] [--all | <datei>...] [--json]\n", cmdName)
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git %s: %s\n", cmdName, arg)
			return 2
		default:
			preDashPositionals = append(preDashPositionals, arg)
		}
	}

	repoArg := "."
	var files []string

	if all {
		if len(postDashFiles) > 0 || len(preDashPositionals) > 1 {
			fmt.Fprintf(stderr, "Fehler: --all kann für git %s nicht mit Dateipfaden kombiniert werden.\n", cmdName)
			return 2
		}
		if len(preDashPositionals) == 1 {
			repoArg = preDashPositionals[0]
		}
	} else {
		if len(postDashFiles) > 0 {
			if len(preDashPositionals) > 1 {
				fmt.Fprintf(stderr, "Fehler: zu viele Repository-Pfade vor '--' für git %s.\n", cmdName)
				return 2
			}
			if len(preDashPositionals) == 1 {
				repoArg = preDashPositionals[0]
			}
			files = postDashFiles
		} else {
			switch len(preDashPositionals) {
			case 0:
				fmt.Fprintf(stderr, "Fehler: für git %s ist --all oder mindestens eine Datei erforderlich.\n", cmdName)
				return 2
			case 1:
				if isGitClientRepoRoot(preDashPositionals[0]) {
					fmt.Fprintf(stderr, "Fehler: für git %s bitte --all oder mindestens eine Datei angeben.\n", cmdName)
					return 2
				}
				files = preDashPositionals
			default:
				first := preDashPositionals[0]
				if isGitClientRepoRoot(first) || (filepath.IsAbs(first) && isExistingDirectory(first)) {
					repoArg = first
					files = preDashPositionals[1:]
				} else {
					files = preDashPositionals
				}
			}
		}
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliGitLocalTimeout)
	defer cancel()

	var res gitops.ActionResult
	if isStage {
		res, err = gitops.StageFiles(ctx, absPath, files, all)
	} else {
		res, err = gitops.UnstageFiles(ctx, absPath, files, all)
	}
	return handleGitActionResult(cmdName, absPath, res, err, asJSON, stdout, stderr)
}

func runGitCommit(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	pathSet := false
	var req gitops.CommitRequest
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-m" || arg == "--message":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: -m / --message benötigt eine Commit-Nachricht.")
				return 2
			}
			i++
			req.Message = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--message="):
			req.Message = strings.TrimSpace(strings.TrimPrefix(arg, "--message="))
		case strings.HasPrefix(arg, "-m="):
			req.Message = strings.TrimSpace(strings.TrimPrefix(arg, "-m="))
		case arg == "--body":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --body benötigt einen Beschreibungstext.")
				return 2
			}
			i++
			req.Body = args[i]
		case strings.HasPrefix(arg, "--body="):
			req.Body = strings.TrimPrefix(arg, "--body=")
		case arg == "--amend":
			req.Amend = true
		case strings.HasPrefix(arg, "--amend="):
			v, ok := parseGitClientBoolFlag(arg, "--amend=", stderr)
			if !ok {
				return 2
			}
			req.Amend = v
		case arg == "--all" || arg == "-a":
			req.StageAll = true
		case strings.HasPrefix(arg, "--all="):
			v, ok := parseGitClientBoolFlag(arg, "--all=", stderr)
			if !ok {
				return 2
			}
			req.StageAll = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseGitClientBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git commit [pfad] -m <nachricht> [--body <text>] [--amend] [--all] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git commit: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git commit: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	if !req.Amend && req.Message == "" {
		fmt.Fprintln(stderr, "Fehler: -m <nachricht> ist erforderlich (Verwendung: zenit-ops git commit [pfad] -m <nachricht>).")
		return 2
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliGitLocalTimeout)
	defer cancel()

	res, err := gitops.Commit(ctx, absPath, req)
	if err != nil {
		if asJSON && (res.SHA != "" || res.Error != "" || res.Output != "") {
			res.OK = false
			if strings.TrimSpace(res.Error) == "" {
				res.Error = sanitizeGitClientText(err.Error())
			}
			_ = writeCLIJSON(stdout, res)
			return 1
		}
		fmt.Fprintf(stderr, "Fehler bei git commit: %s\n", sanitizeGitClientText(err.Error()))
		return 1
	}

	if asJSON {
		if code := writeCLIJSON(stdout, res); code != 0 {
			return code
		}
		if !res.OK {
			return 1
		}
		return 0
	}

	printGitCommitResult(stdout, absPath, res)
	if !res.OK {
		return 1
	}
	return 0
}

func runGitStash(args []string, stdout, stderr io.Writer) int {
	action := "list"
	actionArgs := args

	if len(args) > 0 {
		first := strings.TrimSpace(args[0])
		switch first {
		case "--help", "-h", "help":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git stash [list|save [nachricht]|apply [ref]|pop [ref]|drop [ref]] [pfad] [--untracked] [--json]")
			return 0
		case "list", "ls":
			action = "list"
			actionArgs = args[1:]
		case "save", "push":
			action = "save"
			actionArgs = args[1:]
		case "apply":
			action = "apply"
			actionArgs = args[1:]
		case "pop":
			action = "pop"
			actionArgs = args[1:]
		case "drop":
			action = "drop"
			actionArgs = args[1:]
		default:
			if strings.HasPrefix(first, "-") {
				// e.g. `zenit-ops git stash --json` -> default action `list`
				action = "list"
				actionArgs = args
			} else if isExistingDirectory(first) {
				// Convenience: `zenit-ops git stash /path/to/repo` -> list stashes in that repo
				action = "list"
				actionArgs = args
			} else {
				fmt.Fprintf(stderr, "Fehler: unbekannte stash-Aktion %q (erlaubt: list, save, apply, pop, drop).\n", first)
				return 2
			}
		}
	}

	includeUntracked := false
	keepIndex := false
	asJSON := false
	msgFlag := ""
	msgFlagSet := false
	var positionals []string

	for i := 0; i < len(actionArgs); i++ {
		arg := actionArgs[i]
		switch {
		case arg == "--untracked" || arg == "-u":
			includeUntracked = true
		case strings.HasPrefix(arg, "--untracked="):
			v, ok := parseGitClientBoolFlag(arg, "--untracked=", stderr)
			if !ok {
				return 2
			}
			includeUntracked = v
		case arg == "--keep-index":
			keepIndex = true
		case strings.HasPrefix(arg, "--keep-index="):
			v, ok := parseGitClientBoolFlag(arg, "--keep-index=", stderr)
			if !ok {
				return 2
			}
			keepIndex = v
		case arg == "-m" || arg == "--message":
			if i+1 >= len(actionArgs) {
				fmt.Fprintln(stderr, "Fehler: --message benötigt eine Stash-Nachricht.")
				return 2
			}
			i++
			msgFlag = strings.TrimSpace(actionArgs[i])
			msgFlagSet = true
		case strings.HasPrefix(arg, "--message="):
			msgFlag = strings.TrimSpace(strings.TrimPrefix(arg, "--message="))
			msgFlagSet = true
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseGitClientBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git stash [list|save [nachricht]|apply [ref]|pop [ref]|drop [ref]] [pfad] [--untracked] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git stash %s: %s\n", action, arg)
			return 2
		default:
			positionals = append(positionals, arg)
		}
	}

	if action != "save" && (includeUntracked || keepIndex || msgFlagSet) {
		fmt.Fprintf(stderr, "Fehler: --untracked / --keep-index / --message sind nur mit 'git stash save' erlaubt.\n")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliGitLocalTimeout)
	defer cancel()

	switch action {
	case "list":
		if len(positionals) > 1 {
			fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git stash list: %s\n", positionals[1])
			return 2
		}
		repoArg := "."
		if len(positionals) == 1 {
			repoArg = positionals[0]
		}
		absPath, err := resolveExistingDir(repoArg)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 1
		}
		stashes, err := gitops.ListStashes(ctx, absPath)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler beim Auflisten der Stashes: %s\n", sanitizeGitClientText(err.Error()))
			return 1
		}
		if stashes == nil {
			stashes = []gitops.StashEntry{}
		}
		if asJSON {
			return writeCLIJSON(stdout, gitStashListOutput{
				RepoPath: absPath,
				Count:    len(stashes),
				Stashes:  stashes,
			})
		}
		printGitStashes(stdout, absPath, stashes)
		return 0

	case "save":
		repoArg := "."
		msg := msgFlag
		switch len(positionals) {
		case 0:
		case 1:
			if msgFlagSet {
				repoArg = positionals[0]
			} else if isGitClientRepoRoot(positionals[0]) || (filepath.IsAbs(positionals[0]) && isExistingDirectory(positionals[0])) {
				repoArg = positionals[0]
			} else {
				msg = positionals[0]
			}
		case 2:
			if msgFlagSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git stash save: %s\n", positionals[1])
				return 2
			}
			if !isExistingDirectory(positionals[1]) && isGitClientRepoRoot(positionals[0]) && !filepath.IsAbs(positionals[1]) {
				repoArg = positionals[0]
				msg = positionals[1]
			} else {
				msg = positionals[0]
				repoArg = positionals[1]
			}
		default:
			fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git stash save: %s\n", positionals[2])
			return 2
		}

		absPath, err := resolveExistingDir(repoArg)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 1
		}
		res, err := gitops.CreateStash(ctx, absPath, msg, includeUntracked, keepIndex)
		return handleGitActionResult("stash save", absPath, res, err, asJSON, stdout, stderr)

	case "apply", "pop", "drop":
		repoArg := "."
		ref := "stash@{0}"
		switch len(positionals) {
		case 0:
		case 1:
			if isLikelyStashRef(positionals[0]) {
				ref = positionals[0]
			} else if isExistingDirectory(positionals[0]) {
				repoArg = positionals[0]
			} else {
				ref = positionals[0]
			}
		case 2:
			ref = positionals[0]
			repoArg = positionals[1]
		default:
			fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git stash %s: %s\n", action, positionals[2])
			return 2
		}

		absPath, err := resolveExistingDir(repoArg)
		if err != nil {
			fmt.Fprintf(stderr, "Fehler: %v\n", err)
			return 1
		}

		var (
			res gitops.ActionResult
			op  = "stash " + action
		)
		if action == "drop" {
			res, err = gitops.DropStash(ctx, absPath, ref)
		} else {
			res, err = gitops.ApplyStash(ctx, absPath, ref, action == "pop")
		}
		return handleGitActionResult(op, absPath, res, err, asJSON, stdout, stderr)
	}

	return 2
}

func printGitWorkingStatus(stdout io.Writer, st gitops.WorkingTreeStatus) {
	fmt.Fprintf(stdout, "Zenit Ops Git-Status: %s\n", fallbackDash(st.RepoPath))
	fmt.Fprintln(stdout, "================================================================")

	gitRepoText := "nein"
	if st.IsGitRepo {
		gitRepoText = "ja"
	}
	fmt.Fprintf(stdout, "  Git-Repo:     %s\n", gitRepoText)
	branchLine := fallbackDash(st.Branch)
	if sha := gitClientShortSHA(st.HeadSHA); sha != "" {
		branchLine = fmt.Sprintf("%s (%s)", branchLine, sha)
	}
	fmt.Fprintf(stdout, "  Branch:       %s\n", branchLine)
	fmt.Fprintf(stdout, "  Upstream:     %s\n", fallbackDash(st.Upstream))
	fmt.Fprintf(stdout, "  Ahead/Behind: +%d / -%d\n", st.Ahead, st.Behind)

	if strings.TrimSpace(st.InProgressOp) != "" {
		fmt.Fprintf(stdout, "  Laufend:      %s\n", st.InProgressOp)
	}

	if st.Clean && len(st.Staged) == 0 && len(st.Unstaged) == 0 && len(st.Untracked) == 0 && len(st.Conflicted) == 0 {
		fmt.Fprintln(stdout, "  Arbeitsbaum:  sauber (keine Änderungen)")
	} else {
		fmt.Fprintf(stdout, "  Arbeitsbaum:  unclean (Staged: %d, Unstaged: %d, Untracked: %d, Konflikte: %d)\n",
			len(st.Staged), len(st.Unstaged), len(st.Untracked), len(st.Conflicted))
	}

	if strings.TrimSpace(st.LastCommitSubj) != "" {
		fmt.Fprintf(stdout, "  Letzter Commit: %s\n", st.LastCommitSubj)
	}

	if len(st.Conflicted) > 0 {
		fmt.Fprintf(stdout, "\n  Konflikte (%d):\n", len(st.Conflicted))
		for _, f := range st.Conflicted {
			fmt.Fprintf(stdout, "    [UU] %s\n", formatGitChangePath(f.OldPath, f.Path))
		}
	}
	if len(st.Staged) > 0 {
		fmt.Fprintf(stdout, "\n  Staged (%d):\n", len(st.Staged))
		for _, f := range st.Staged {
			code := strings.TrimSpace(f.IndexStatus)
			if code == "" {
				code = "M"
			}
			fmt.Fprintf(stdout, "    [%-2s] %s\n", code, formatGitChangePath(f.OldPath, f.Path))
		}
	}
	if len(st.Unstaged) > 0 {
		fmt.Fprintf(stdout, "\n  Unstaged (%d):\n", len(st.Unstaged))
		for _, f := range st.Unstaged {
			code := strings.TrimSpace(f.WorktreeStatus)
			if code == "" {
				code = "M"
			}
			fmt.Fprintf(stdout, "    [%-2s] %s\n", code, formatGitChangePath(f.OldPath, f.Path))
		}
	}
	if len(st.Untracked) > 0 {
		fmt.Fprintf(stdout, "\n  Untracked (%d):\n", len(st.Untracked))
		for _, f := range st.Untracked {
			fmt.Fprintf(stdout, "    [??] %s\n", f.Path)
		}
	}
}

func printGitCommitResult(stdout io.Writer, absPath string, res gitops.CommitResult) {
	statusLabel := "OK"
	if !res.OK {
		statusLabel = "FEHLGESCHLAGEN"
	}
	fmt.Fprintf(stdout, "Zenit Ops Git Commit: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Status:       %s\n", statusLabel)
	short := strings.TrimSpace(res.Short)
	if short == "" {
		short = gitClientShortSHA(res.SHA)
	}
	if short != "" {
		fmt.Fprintf(stdout, "  Commit:       %s\n", short)
	}
	if strings.TrimSpace(res.Subject) != "" {
		fmt.Fprintf(stdout, "  Betreff:      %s\n", res.Subject)
	}
	writeGitClientIndentedOutput(stdout, res.Output)
	if strings.TrimSpace(res.Error) != "" {
		fmt.Fprintf(stdout, "  Fehler:       %s\n", sanitizeGitClientText(res.Error))
	}
}

func printGitStashes(stdout io.Writer, absPath string, stashes []gitops.StashEntry) {
	fmt.Fprintf(stdout, "Zenit Ops Git-Stash: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Gesamt:       %d Eintrag/Einträge\n", len(stashes))
	if len(stashes) == 0 {
		fmt.Fprintln(stdout, "\n  Keine Stashes vorhanden.")
		return
	}
	fmt.Fprintln(stdout)
	for _, s := range stashes {
		branchPart := ""
		if strings.TrimSpace(s.Branch) != "" {
			branchPart = " [" + s.Branch + "]"
		}
		datePart := ""
		if strings.TrimSpace(s.Date) != "" {
			datePart = " (" + s.Date + ")"
		}
		fmt.Fprintf(stdout, "  %-10s%s %s%s\n", fallbackDash(s.Ref), branchPart, s.Message, datePart)
	}
}

func isLikelyStashRef(raw string) bool {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "stash@{") && strings.HasSuffix(s, "}") {
		return true
	}
	if _, err := strconv.Atoi(s); err == nil {
		return true
	}
	return false
}
