package cli

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

type gitBranchesOutput struct {
	RepoPath string                   `json:"repoPath"`
	Count    int                      `json:"count"`
	Branches []gitops.LocalBranchInfo `json:"branches"`
}

func runGitBranches(args []string, stdout, stderr io.Writer) int {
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
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git branches [pfad] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git branches: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git branches: %s\n", arg)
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

	branches, err := gitops.ListAllBranches(ctx, absPath)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Auflisten der Branches: %s\n", sanitizeGitClientText(err.Error()))
		return 1
	}
	if branches == nil {
		branches = []gitops.LocalBranchInfo{}
	}

	if asJSON {
		return writeCLIJSON(stdout, gitBranchesOutput{
			RepoPath: absPath,
			Count:    len(branches),
			Branches: branches,
		})
	}

	printGitBranches(stdout, absPath, branches)
	return 0
}

func runGitMerge(args []string, stdout, stderr io.Writer) int {
	branch := ""
	repoArg := "."
	pathSet := false
	noFF := false
	squash := false
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--no-ff":
			noFF = true
		case strings.HasPrefix(arg, "--no-ff="):
			v, ok := parseGitClientBoolFlag(arg, "--no-ff=", stderr)
			if !ok {
				return 2
			}
			noFF = v
		case arg == "--squash":
			squash = true
		case strings.HasPrefix(arg, "--squash="):
			v, ok := parseGitClientBoolFlag(arg, "--squash=", stderr)
			if !ok {
				return 2
			}
			squash = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseGitClientBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git merge <branch> [pfad] [--no-ff] [--squash] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git merge: %s\n", arg)
			return 2
		default:
			if branch == "" {
				branch = strings.TrimSpace(arg)
				continue
			}
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git merge: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	if branch == "" {
		fmt.Fprintln(stderr, "Fehler: <branch> ist erforderlich (Verwendung: zenit-ops git merge <branch> [pfad]).")
		return 2
	}
	if noFF && squash {
		fmt.Fprintln(stderr, "Fehler: --no-ff und --squash können nicht gleichzeitig verwendet werden.")
		return 2
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliGitLocalTimeout)
	defer cancel()

	res, err := gitops.MergeBranch(ctx, absPath, branch, noFF, squash)
	return handleGitActionResult("merge", absPath, res, err, asJSON, stdout, stderr)
}

func runGitRebase(args []string, stdout, stderr io.Writer) int {
	branch := ""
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
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git rebase <branch> [pfad] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git rebase: %s\n", arg)
			return 2
		default:
			if branch == "" {
				branch = strings.TrimSpace(arg)
				continue
			}
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git rebase: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	if branch == "" {
		fmt.Fprintln(stderr, "Fehler: <branch> ist erforderlich (Verwendung: zenit-ops git rebase <branch> [pfad]).")
		return 2
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliGitLocalTimeout)
	defer cancel()

	res, err := gitops.RebaseBranch(ctx, absPath, branch)
	return handleGitActionResult("rebase", absPath, res, err, asJSON, stdout, stderr)
}

func runGitCherryPick(args []string, stdout, stderr io.Writer) int {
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
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git cherry-pick <sha> [pfad] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git cherry-pick: %s\n", arg)
			return 2
		default:
			if sha == "" {
				sha = strings.TrimSpace(arg)
				continue
			}
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git cherry-pick: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	if sha == "" {
		fmt.Fprintln(stderr, "Fehler: <sha> ist erforderlich (Verwendung: zenit-ops git cherry-pick <sha> [pfad]).")
		return 2
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliGitLocalTimeout)
	defer cancel()

	res, err := gitops.CherryPick(ctx, absPath, sha)
	return handleGitActionResult("cherry-pick", absPath, res, err, asJSON, stdout, stderr)
}

func runGitRevert(args []string, stdout, stderr io.Writer) int {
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
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git revert <sha> [pfad] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git revert: %s\n", arg)
			return 2
		default:
			if sha == "" {
				sha = strings.TrimSpace(arg)
				continue
			}
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git revert: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	if sha == "" {
		fmt.Fprintln(stderr, "Fehler: <sha> ist erforderlich (Verwendung: zenit-ops git revert <sha> [pfad]).")
		return 2
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliGitLocalTimeout)
	defer cancel()

	res, err := gitops.RevertCommit(ctx, absPath, sha)
	return handleGitActionResult("revert", absPath, res, err, asJSON, stdout, stderr)
}

func printGitBranches(stdout io.Writer, absPath string, branches []gitops.LocalBranchInfo) {
	fmt.Fprintf(stdout, "Zenit Ops Git-Branches: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Gesamt:       %d Branch(es)\n", len(branches))
	if len(branches) == 0 {
		fmt.Fprintln(stdout, "\n  Keine Branches gefunden.")
		return
	}

	var localBranches []gitops.LocalBranchInfo
	var remoteBranches []gitops.LocalBranchInfo
	for _, b := range branches {
		if b.Remote {
			remoteBranches = append(remoteBranches, b)
		} else {
			localBranches = append(localBranches, b)
		}
	}

	if len(localBranches) > 0 {
		fmt.Fprintf(stdout, "\n  Lokale Branches (%d):\n", len(localBranches))
		for _, b := range localBranches {
			marker := " "
			if b.Current {
				marker = "*"
			}
			extra := ""
			if strings.TrimSpace(b.Upstream) != "" {
				extra = " -> " + b.Upstream
				if strings.TrimSpace(b.TrackStatus) != "" {
					extra += " [" + b.TrackStatus + "]"
				}
			}
			fmt.Fprintf(stdout, "  %s %-24s %s %s%s\n",
				marker, b.Name, fallbackDash(gitClientShortSHA(b.CommitSHA)), b.CommitSubj, extra)
		}
	}

	if len(remoteBranches) > 0 {
		fmt.Fprintf(stdout, "\n  Remote-Branches (%d):\n", len(remoteBranches))
		for _, b := range remoteBranches {
			fmt.Fprintf(stdout, "    %-24s %s %s\n",
				b.Name, fallbackDash(gitClientShortSHA(b.CommitSHA)), b.CommitSubj)
		}
	}
}
