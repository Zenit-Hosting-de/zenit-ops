package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

const (
	cliGitLocalTimeout   = 20 * time.Second
	cliGitNetworkTimeout = 180 * time.Second
	cliGitDefaultLogLim  = 20
)

type gitLogOutput struct {
	RepoPath string                  `json:"repoPath"`
	Count    int                     `json:"count"`
	Commits  []gitops.CommitLogEntry `json:"commits"`
}

type gitBranchesOutput struct {
	RepoPath string                   `json:"repoPath"`
	Count    int                      `json:"count"`
	Branches []gitops.LocalBranchInfo `json:"branches"`
}

type gitStashListOutput struct {
	RepoPath string              `json:"repoPath"`
	Count    int                 `json:"count"`
	Stashes  []gitops.StashEntry `json:"stashes"`
}

type gitRemotesOutput struct {
	RepoPath string               `json:"repoPath"`
	Count    int                  `json:"count"`
	Remotes  []gitops.RemoteEntry `json:"remotes"`
}

func runGitCommand(args []string, stdout, stderr io.Writer, dataDir string) int {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if len(args) == 0 {
		printGitClientUsage(stdout)
		return 0
	}

	first := strings.TrimSpace(args[0])
	switch first {
	case "", "help", "--help", "-h":
		printGitClientUsage(stdout)
		return 0
	case "clone":
		return runGitClone(args[1:], stdout, stderr, dataDir)
	case "init":
		return runGitInit(args[1:], stdout, stderr)
	case "status", "st":
		return runGitStatus(args[1:], stdout, stderr)
	case "stage", "add":
		return runGitStage(args[1:], stdout, stderr)
	case "unstage":
		return runGitUnstage(args[1:], stdout, stderr)
	case "commit":
		return runGitCommit(args[1:], stdout, stderr)
	case "log":
		return runGitLog(args[1:], stdout, stderr)
	case "show":
		return runGitShow(args[1:], stdout, stderr)
	case "branches", "branch":
		return runGitBranches(args[1:], stdout, stderr)
	case "merge":
		return runGitMerge(args[1:], stdout, stderr)
	case "rebase":
		return runGitRebase(args[1:], stdout, stderr)
	case "cherry-pick":
		return runGitCherryPick(args[1:], stdout, stderr)
	case "revert":
		return runGitRevert(args[1:], stdout, stderr)
	case "stash":
		return runGitStash(args[1:], stdout, stderr)
	case "remotes", "remote":
		return runGitRemotes(args[1:], stdout, stderr)
	default:
		if strings.HasPrefix(first, "-") {
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git: %s\n", first)
			return 2
		}
		fmt.Fprintf(stderr, "Fehler: unbekannter git-Unterbefehl %q (verfügbar: clone, init, status, stage, unstage, commit, log, show, branches, merge, rebase, cherry-pick, revert, stash, remotes, help).\n", first)
		return 2
	}
}

func printGitClientUsage(w io.Writer) {
	fmt.Fprintln(w, "Zenit Ops Git-Client CLI (Lokaler Git-Workflow, History, Branches, Stash & Clone)")
	fmt.Fprintln(w, "==================================================================================")
	fmt.Fprintln(w, "Verwendung:")
	fmt.Fprintln(w, "  zenit-ops git clone <url> [zielordner] [--folder <name>] [--branch <name>] [--depth <n>] [--recursive] [--instance <id>] [--https-token] [--json]")
	fmt.Fprintln(w, "      Repository klonen (optional mit Branch, Shallow-Depth, Submodulen und Forge-Auth)")
	fmt.Fprintln(w, "  zenit-ops git init <elternordner> <ordnername> [--branch main] [--readme] [--gitignore node|go|python|generic] [--commit] [--remote <url>] [--json]")
	fmt.Fprintln(w, "      Neues lokales Git-Repository mit optionalem README, .gitignore, Initial-Commit & Remote anlegen")
	fmt.Fprintln(w, "  zenit-ops git status [pfad] [--json]")
	fmt.Fprintln(w, "      Arbeitsbaum-Status (Staged, Unstaged, Untracked, Konflikte, Branch & Ahead/Behind) anzeigen")
	fmt.Fprintln(w, "  zenit-ops git stage [pfad] [--all | <datei>...] [--json]")
	fmt.Fprintln(w, "      Einzelne Dateien oder alle Änderungen (--all) für den nächsten Commit vormerken")
	fmt.Fprintln(w, "  zenit-ops git unstage [pfad] [--all | <datei>...] [--json]")
	fmt.Fprintln(w, "      Vorgemerkte Dateien (oder alle mit --all) wieder aus dem Index entfernen")
	fmt.Fprintln(w, "  zenit-ops git commit [pfad] -m <nachricht> [--body <text>] [--amend] [--all] [--json]")
	fmt.Fprintln(w, "      Commit erstellen oder letzten Commit mit --amend anpassen (optional mit --all)")
	fmt.Fprintln(w, "  zenit-ops git log [pfad] [--limit 20] [--query <text>] [--branch <name>] [--author <name>] [--json]")
	fmt.Fprintln(w, "      Commit-Historie durchsuchen und kompakt anzeigen")
	fmt.Fprintln(w, "  zenit-ops git show <sha> [pfad] [--json]")
	fmt.Fprintln(w, "      Commit-Metadaten, geänderte Dateien und Unified-Diff für einen Commit anzeigen")
	fmt.Fprintln(w, "  zenit-ops git branches [pfad] [--json]")
	fmt.Fprintln(w, "      Alle lokalen und Remote-Tracking-Branches inkl. Upstream-Status auflisten")
	fmt.Fprintln(w, "  zenit-ops git merge <branch> [pfad] [--no-ff] [--squash] [--json]")
	fmt.Fprintln(w, "      Einen Branch in den aktuellen Branch zusammenführen")
	fmt.Fprintln(w, "  zenit-ops git rebase <branch> [pfad] [--json]")
	fmt.Fprintln(w, "      Aktuellen Branch auf einen Ziel-Branch rebasen")
	fmt.Fprintln(w, "  zenit-ops git cherry-pick <sha> [pfad] [--json]")
	fmt.Fprintln(w, "      Einzelnen Commit gezielt auf den aktuellen Branch übernehmen")
	fmt.Fprintln(w, "  zenit-ops git revert <sha> [pfad] [--json]")
	fmt.Fprintln(w, "      Einen bestehenden Commit sauber per Revert-Commit rückgängig machen")
	fmt.Fprintln(w, "  zenit-ops git stash [list|save [nachricht]|apply [ref]|pop [ref]|drop [ref]] [pfad] [--untracked] [--json]")
	fmt.Fprintln(w, "      Arbeitsbaum-Änderungen zwischenspeichern, auflisten, anwenden oder entfernen")
	fmt.Fprintln(w, "  zenit-ops git remotes [pfad] [--json]")
	fmt.Fprintln(w, "      Konfigurierte Git-Remotes (Fetch-/Push-URLs) anzeigen")
	fmt.Fprintln(w, "  zenit-ops git help")
	fmt.Fprintln(w, "      Diese Hilfe anzeigen")
}

func runGitClone(args []string, stdout, stderr io.Writer, dataDir string) int {
	var req gitops.AdvancedCloneRequest
	targetDirArg := "."
	asJSON := false

	fs := newFlagSet("git clone", stderr)
	fs.StringVar(&req.FolderName, "folder", "", "")
	fs.StringVar(&req.Branch, "branch", "", "")
	fs.StringVar(&req.Branch, "b", "", "")
	fs.Func("depth", "", func(v string) error {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return fmt.Errorf("ungültiger Wert für --depth %q (erwartet >= 1)", v)
		}
		req.Depth = n
		return nil
	})
	fs.BoolVar(&req.Recursive, "recursive", false, "")
	fs.StringVar(&req.InstanceID, "instance", "", "")
	fs.StringVar(&req.InstanceID, "i", "", "")
	fs.BoolVar(&req.UseTokenHTTPS, "https-token", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops git clone <url> [zielordner] [--folder <name>] [--branch <name>] [--depth <n>] [--recursive] [--instance <id>] [--https-token] [--json]")
	}
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 2 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git clone: %s\n", pos[2])
		return 2
	}
	if len(pos) > 0 {
		req.CloneURL = strings.TrimSpace(pos[0])
	}
	if len(pos) > 1 {
		targetDirArg = pos[1]
	}
	req.FolderName = strings.TrimSpace(req.FolderName)
	req.Branch = strings.TrimSpace(req.Branch)
	req.InstanceID = strings.TrimSpace(req.InstanceID)

	if req.CloneURL == "" {
		fmt.Fprintln(stderr, "Fehler: <url> ist erforderlich (Verwendung: zenit-ops git clone <url> [zielordner]).")
		return 2
	}

	absTarget, err := resolveGitTargetDir(targetDirArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}
	req.TargetDir = absTarget

	svc, err := gitforge.NewService(resolveDataDir(dataDir))
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: Git-Forge-Service konnte nicht initialisiert werden: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliGitNetworkTimeout)
	defer cancel()

	res, err := svc.CloneAdvanced(ctx, req)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Klonen: %s\n", sanitizeGitClientText(err.Error()))
		return 1
	}

	res.CloneURL = sanitizeGitClientURL(res.CloneURL)
	res.Message = sanitizeGitClientText(res.Message)

	if asJSON {
		return writeCLIJSON(stdout, res)
	}

	printGitCloneResult(stdout, res)
	return 0
}

func runGitInit(args []string, stdout, stderr io.Writer) int {
	req := gitops.InitRepoRequest{
		DefaultBranch: "main",
	}
	parentArg := ""
	asJSON := false

	fs := newFlagSet("git init", stderr)
	fs.StringVar(&req.DefaultBranch, "branch", req.DefaultBranch, "")
	fs.StringVar(&req.DefaultBranch, "b", req.DefaultBranch, "")
	fs.BoolVar(&req.CreateReadme, "readme", false, "")
	fs.StringVar(&req.GitignoreKind, "gitignore", "", "")
	fs.BoolVar(&req.InitialCommit, "commit", false, "")
	fs.StringVar(&req.RemoteURL, "remote", "", "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops git init <elternordner> <ordnername> [--branch main] [--readme] [--gitignore node|go|python|generic] [--commit] [--remote <url>] [--json]")
	}
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 2 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git init: %s\n", pos[2])
		return 2
	}
	if len(pos) > 0 {
		parentArg = strings.TrimSpace(pos[0])
	}
	if len(pos) > 1 {
		req.FolderName = strings.TrimSpace(pos[1])
	}
	req.DefaultBranch = strings.TrimSpace(req.DefaultBranch)
	req.GitignoreKind = strings.ToLower(strings.TrimSpace(req.GitignoreKind))
	req.RemoteURL = strings.TrimSpace(req.RemoteURL)

	if parentArg == "" || req.FolderName == "" {
		fmt.Fprintln(stderr, "Fehler: <elternordner> und <ordnername> sind erforderlich (Verwendung: zenit-ops git init <elternordner> <ordnername>).")
		return 2
	}

	switch req.GitignoreKind {
	case "", "node", "go", "python", "generic":
	default:
		fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --gitignore %q (erlaubt: node, go, python, generic).\n", req.GitignoreKind)
		return 2
	}

	if req.DefaultBranch == "" {
		req.DefaultBranch = "main"
	}

	absParent, err := resolveGitTargetDir(parentArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}
	req.ParentDir = absParent

	ctx, cancel := context.WithTimeout(context.Background(), cliGitLocalTimeout)
	defer cancel()

	res, err := gitops.InitRepository(ctx, req)
	if err != nil {
		if asJSON && (res.RepoPath != "" || res.Error != "" || res.Message != "") {
			res.OK = false
			if strings.TrimSpace(res.Error) == "" {
				res.Error = sanitizeGitClientText(err.Error())
			}
			_ = writeCLIJSON(stdout, res)
			return 1
		}
		fmt.Fprintf(stderr, "Fehler bei git init: %s\n", sanitizeGitClientText(err.Error()))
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

	printGitInitResult(stdout, res)
	if !res.OK {
		return 1
	}
	return 0
}

func runGitStatus(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	asJSON := false

	fs := newFlagSet("git status", stderr)
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops git status [pfad] [--json]") }
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git status: %s\n", pos[1])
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
	fs := newFlagSet("git "+cmdName, stderr)
	fs.BoolVar(&all, "all", false, "")
	fs.BoolVar(&all, "A", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintf(stdout, "Verwendung: zenit-ops git %s [pfad] [--all | <datei>...] [--json]\n", cmdName)
	}
	// Paths after "--" are files; positionals before it may name the repository.
	var postDashFiles []string
	if i := slices.Index(args, "--"); i >= 0 {
		args, postDashFiles = args[:i], args[i+1:]
	}
	preDashPositionals, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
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
	var req gitops.CommitRequest
	asJSON := false

	fs := newFlagSet("git commit", stderr)
	fs.StringVar(&req.Message, "message", "", "")
	fs.StringVar(&req.Message, "m", "", "")
	fs.StringVar(&req.Body, "body", "", "")
	fs.BoolVar(&req.Amend, "amend", false, "")
	fs.BoolVar(&req.StageAll, "all", false, "")
	fs.BoolVar(&req.StageAll, "a", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops git commit [pfad] -m <nachricht> [--body <text>] [--amend] [--all] [--json]")
	}
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git commit: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	req.Message = strings.TrimSpace(req.Message)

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

func runGitLog(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	limit := cliGitDefaultLogLim
	skip := 0
	query := ""
	branch := ""
	author := ""
	filePath := ""
	asJSON := false

	fs := newFlagSet("git log", stderr)
	fs.Var((*decimalInt)(&limit), "limit", "")
	fs.Var((*decimalInt)(&limit), "n", "")
	fs.Var((*decimalInt)(&skip), "skip", "")
	fs.StringVar(&query, "query", "", "")
	fs.StringVar(&query, "q", "", "")
	fs.StringVar(&branch, "branch", "", "")
	fs.StringVar(&branch, "b", "", "")
	fs.StringVar(&author, "author", "", "")
	fs.StringVar(&filePath, "file", "", "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops git log [pfad] [--limit 20] [--query <text>] [--branch <name>] [--author <name>] [--json]")
	}
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git log: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	if limit <= 0 {
		fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --limit %q (erwartet >= 1).\n", strconv.Itoa(limit))
		return 2
	}
	if skip < 0 {
		fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --skip %q (erwartet >= 0).\n", strconv.Itoa(skip))
		return 2
	}
	query = strings.TrimSpace(query)
	branch = strings.TrimSpace(branch)
	author = strings.TrimSpace(author)
	filePath = strings.TrimSpace(filePath)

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
	asJSON := false

	fs := newFlagSet("git show", stderr)
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops git show <sha> [pfad] [--json]") }
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 2 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git show: %s\n", pos[2])
		return 2
	}
	if len(pos) > 0 {
		sha = strings.TrimSpace(pos[0])
	}
	if len(pos) > 1 {
		repoArg = pos[1]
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

func runGitBranches(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	asJSON := false

	fs := newFlagSet("git branches", stderr)
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops git branches [pfad] [--json]") }
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git branches: %s\n", pos[1])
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
	noFF := false
	squash := false
	asJSON := false

	fs := newFlagSet("git merge", stderr)
	fs.BoolVar(&noFF, "no-ff", false, "")
	fs.BoolVar(&squash, "squash", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops git merge <branch> [pfad] [--no-ff] [--squash] [--json]")
	}
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 2 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git merge: %s\n", pos[2])
		return 2
	}
	if len(pos) > 0 {
		branch = strings.TrimSpace(pos[0])
	}
	if len(pos) > 1 {
		repoArg = pos[1]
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
	asJSON := false

	fs := newFlagSet("git rebase", stderr)
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops git rebase <branch> [pfad] [--json]") }
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 2 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git rebase: %s\n", pos[2])
		return 2
	}
	if len(pos) > 0 {
		branch = strings.TrimSpace(pos[0])
	}
	if len(pos) > 1 {
		repoArg = pos[1]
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
	asJSON := false

	fs := newFlagSet("git cherry-pick", stderr)
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops git cherry-pick <sha> [pfad] [--json]") }
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 2 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git cherry-pick: %s\n", pos[2])
		return 2
	}
	if len(pos) > 0 {
		sha = strings.TrimSpace(pos[0])
	}
	if len(pos) > 1 {
		repoArg = pos[1]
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
	asJSON := false

	fs := newFlagSet("git revert", stderr)
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops git revert <sha> [pfad] [--json]") }
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 2 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git revert: %s\n", pos[2])
		return 2
	}
	if len(pos) > 0 {
		sha = strings.TrimSpace(pos[0])
	}
	if len(pos) > 1 {
		repoArg = pos[1]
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

	fs := newFlagSet("git stash "+action, stderr)
	fs.BoolVar(&includeUntracked, "untracked", false, "")
	fs.BoolVar(&includeUntracked, "u", false, "")
	fs.BoolVar(&keepIndex, "keep-index", false, "")
	setMsg := func(v string) error { msgFlag, msgFlagSet = strings.TrimSpace(v), true; return nil }
	fs.Func("message", "", setMsg)
	fs.Func("m", "", setMsg)
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops git stash [list|save [nachricht]|apply [ref]|pop [ref]|drop [ref]] [pfad] [--untracked] [--json]")
	}
	positionals, err := parseInterspersed(fs, actionArgs)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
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

func runGitRemotes(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	asJSON := false

	fs := newFlagSet("git remotes", stderr)
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops git remotes [pfad] [--json]") }
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git remotes: %s\n", pos[1])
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

	ctx, cancel := context.WithTimeout(context.Background(), cliGitLocalTimeout)
	defer cancel()

	remotes, err := gitops.ListRemotes(ctx, absPath)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Auflisten der Remotes: %s\n", sanitizeGitClientText(err.Error()))
		return 1
	}
	sanitized := make([]gitops.RemoteEntry, 0, len(remotes))
	for _, r := range remotes {
		r.FetchURL = sanitizeGitClientURL(r.FetchURL)
		r.PushURL = sanitizeGitClientURL(r.PushURL)
		sanitized = append(sanitized, r)
	}

	if asJSON {
		return writeCLIJSON(stdout, gitRemotesOutput{
			RepoPath: absPath,
			Count:    len(sanitized),
			Remotes:  sanitized,
		})
	}

	printGitRemotes(stdout, absPath, sanitized)
	return 0
}

func handleGitActionResult(operation, absPath string, res gitops.ActionResult, err error, asJSON bool, stdout, stderr io.Writer) int {
	res.Output = sanitizeGitClientText(res.Output)
	if err != nil {
		cleanErr := sanitizeGitClientText(err.Error())
		if asJSON && (res.Action != "" || res.Output != "") {
			res.Success = false
			if strings.TrimSpace(res.Action) == "" {
				res.Action = operation
			}
			if strings.TrimSpace(res.Output) == "" {
				res.Output = cleanErr
			}
			_ = writeCLIJSON(stdout, res)
			return 1
		}
		fmt.Fprintf(stderr, "Fehler bei git %s: %s\n", operation, cleanErr)
		return 1
	}

	if asJSON {
		if code := writeCLIJSON(stdout, res); code != 0 {
			return code
		}
		if !res.Success {
			return 1
		}
		return 0
	}

	printGitActionResult(stdout, operation, absPath, res)
	if !res.Success {
		return 1
	}
	return 0
}

func printGitCloneResult(stdout io.Writer, res gitforge.CloneResult) {
	fmt.Fprintf(stdout, "Zenit Ops Git Clone: %s\n", fallbackDash(res.RepoPath))
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Zielpfad:     %s\n", fallbackDash(res.RepoPath))
	if strings.TrimSpace(res.FullPath) != "" {
		fmt.Fprintf(stdout, "  Repository:   %s\n", res.FullPath)
	}
	fmt.Fprintf(stdout, "  Clone-URL:    %s\n", fallbackDash(sanitizeGitClientURL(res.CloneURL)))
	if strings.TrimSpace(res.Branch) != "" {
		fmt.Fprintf(stdout, "  Branch:       %s\n", res.Branch)
	}
	if strings.TrimSpace(res.Message) != "" {
		fmt.Fprintf(stdout, "  Status:       %s\n", res.Message)
	}
}

func printGitInitResult(stdout io.Writer, res gitops.InitRepoResult) {
	statusLabel := "OK"
	if !res.OK {
		statusLabel = "FEHLGESCHLAGEN"
	}
	fmt.Fprintf(stdout, "Zenit Ops Git Init: %s\n", fallbackDash(res.RepoPath))
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Status:       %s\n", statusLabel)
	fmt.Fprintf(stdout, "  Pfad:         %s\n", fallbackDash(res.RepoPath))
	fmt.Fprintf(stdout, "  Branch:       %s\n", fallbackDash(res.Branch))
	if strings.TrimSpace(res.Message) != "" {
		fmt.Fprintf(stdout, "  Hinweis:      %s\n", res.Message)
	}
	if strings.TrimSpace(res.Error) != "" {
		fmt.Fprintf(stdout, "  Fehler:       %s\n", sanitizeGitClientText(res.Error))
	}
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

func printGitRemotes(stdout io.Writer, absPath string, remotes []gitops.RemoteEntry) {
	fmt.Fprintf(stdout, "Zenit Ops Git-Remotes: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Gesamt:       %d Remote(s)\n", len(remotes))
	if len(remotes) == 0 {
		fmt.Fprintln(stdout, "\n  Keine Remotes konfiguriert.")
		return
	}
	fmt.Fprintln(stdout)
	for _, r := range remotes {
		fmt.Fprintf(stdout, "  %-14s %s\n", r.Name, fallbackDash(r.FetchURL))
		if strings.TrimSpace(r.PushURL) != "" && r.PushURL != r.FetchURL {
			fmt.Fprintf(stdout, "  %-14s %s (push)\n", "", r.PushURL)
		}
	}
}

func printGitActionResult(stdout io.Writer, operation, absPath string, res gitops.ActionResult) {
	op := strings.TrimSpace(res.Action)
	if op == "" {
		op = operation
	}
	statusLabel := "OK"
	if !res.Success {
		statusLabel = "FEHLGESCHLAGEN"
	}
	fmt.Fprintf(stdout, "Zenit Ops Git %s: %s\n", strings.ToUpper(op), absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Status:       %s\n", statusLabel)
	writeGitClientIndentedOutput(stdout, res.Output)
}

func gitClientShortSHA(sha string) string {
	s := strings.TrimSpace(sha)
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

func formatGitChangePath(oldPath, newPath string) string {
	if strings.TrimSpace(oldPath) != "" && oldPath != newPath {
		return oldPath + " -> " + newPath
	}
	return newPath
}

func writeGitClientIndentedOutput(stdout io.Writer, output string) {
	trimmed := strings.TrimSpace(sanitizeGitClientText(output))
	if trimmed == "" {
		return
	}
	fmt.Fprintln(stdout, "  Ausgabe:")
	for _, line := range strings.Split(trimmed, "\n") {
		fmt.Fprintf(stdout, "    %s\n", line)
	}
}

func resolveGitTargetDir(raw string) (string, error) {
	p := strings.TrimSpace(raw)
	if p == "" {
		p = "."
	}
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if p == "~" {
				p = home
			} else {
				p = filepath.Join(home, p[2:])
			}
		}
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("ungültiger Pfad %q: %w", raw, err)
	}
	clean := filepath.Clean(abs)
	if config.IsProtectedPath(clean) {
		return "", config.ErrProtectedPath
	}
	if info, statErr := os.Stat(clean); statErr == nil && !info.IsDir() {
		return "", fmt.Errorf("Pfad ist kein Verzeichnis: %s", clean)
	}
	return clean, nil
}

func isExistingDirectory(raw string) bool {
	p := strings.TrimSpace(raw)
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func isGitClientRepoRoot(raw string) bool {
	p := strings.TrimSpace(raw)
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	if err != nil || !info.IsDir() {
		return false
	}
	_, err = os.Stat(filepath.Join(p, ".git"))
	return err == nil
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

// sanitizeGitClientURL removes any embedded HTTP/HTTPS/SSH userinfo credentials
// from a Git URL so tokens or passwords are never echoed to stdout/stderr.
func sanitizeGitClientURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") && !strings.HasPrefix(lower, "ssh://") {
		return trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.User == nil {
		return trimmed
	}
	if _, hasPass := u.User.Password(); hasPass || strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		u.User = url.User("***")
		return u.String()
	}
	return trimmed
}

// sanitizeGitClientText redacts embedded credentials inside http:// or https:// URLs
// within arbitrary command output or error strings.
func sanitizeGitClientText(text string) string {
	if text == "" {
		return ""
	}
	if !strings.Contains(text, "://") || !strings.Contains(text, "@") {
		return text
	}
	var out strings.Builder
	i := 0
	for i < len(text) {
		idx := -1
		for _, scheme := range []string{"https://", "http://"} {
			if pos := strings.Index(strings.ToLower(text[i:]), scheme); pos >= 0 {
				if idx == -1 || pos < idx {
					idx = pos
				}
			}
		}
		if idx == -1 {
			out.WriteString(text[i:])
			break
		}
		out.WriteString(text[i : i+idx])
		start := i + idx
		end := start
		for end < len(text) && !strings.ContainsRune(" \t\r\n'\"<>)", rune(text[end])) {
			end++
		}
		out.WriteString(sanitizeGitClientURL(text[start:end]))
		i = end
	}
	return out.String()
}
