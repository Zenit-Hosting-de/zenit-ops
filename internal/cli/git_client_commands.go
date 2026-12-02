package cli

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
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
	targetDirSet := false
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--folder":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --folder benötigt einen Ordnernamen.")
				return 2
			}
			i++
			req.FolderName = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--folder="):
			req.FolderName = strings.TrimSpace(strings.TrimPrefix(arg, "--folder="))
		case arg == "--branch" || arg == "-b":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --branch benötigt einen Branch-Namen.")
				return 2
			}
			i++
			req.Branch = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--branch="):
			req.Branch = strings.TrimSpace(strings.TrimPrefix(arg, "--branch="))
		case arg == "--depth":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --depth benötigt eine positive Ganzzahl.")
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --depth %q (erwartet >= 1).\n", args[i])
				return 2
			}
			req.Depth = n
		case strings.HasPrefix(arg, "--depth="):
			raw := strings.TrimPrefix(arg, "--depth=")
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --depth %q (erwartet >= 1).\n", raw)
				return 2
			}
			req.Depth = n
		case arg == "--recursive":
			req.Recursive = true
		case strings.HasPrefix(arg, "--recursive="):
			v, ok := parseGitClientBoolFlag(arg, "--recursive=", stderr)
			if !ok {
				return 2
			}
			req.Recursive = v
		case arg == "--instance" || arg == "-i":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --instance benötigt eine Instanz-ID.")
				return 2
			}
			i++
			req.InstanceID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--instance="):
			req.InstanceID = strings.TrimSpace(strings.TrimPrefix(arg, "--instance="))
		case arg == "--https-token":
			req.UseTokenHTTPS = true
		case strings.HasPrefix(arg, "--https-token="):
			v, ok := parseGitClientBoolFlag(arg, "--https-token=", stderr)
			if !ok {
				return 2
			}
			req.UseTokenHTTPS = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseGitClientBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git clone <url> [zielordner] [--folder <name>] [--branch <name>] [--depth <n>] [--recursive] [--instance <id>] [--https-token] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git clone: %s\n", arg)
			return 2
		default:
			if req.CloneURL == "" {
				req.CloneURL = strings.TrimSpace(arg)
				continue
			}
			if targetDirSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git clone: %s\n", arg)
				return 2
			}
			targetDirArg = arg
			targetDirSet = true
		}
	}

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

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--branch" || arg == "-b":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --branch benötigt einen Branch-Namen.")
				return 2
			}
			i++
			req.DefaultBranch = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--branch="):
			req.DefaultBranch = strings.TrimSpace(strings.TrimPrefix(arg, "--branch="))
		case arg == "--readme":
			req.CreateReadme = true
		case strings.HasPrefix(arg, "--readme="):
			v, ok := parseGitClientBoolFlag(arg, "--readme=", stderr)
			if !ok {
				return 2
			}
			req.CreateReadme = v
		case arg == "--gitignore":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --gitignore benötigt einen Typ (node, go, python, generic).")
				return 2
			}
			i++
			req.GitignoreKind = strings.ToLower(strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "--gitignore="):
			req.GitignoreKind = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(arg, "--gitignore=")))
		case arg == "--commit":
			req.InitialCommit = true
		case strings.HasPrefix(arg, "--commit="):
			v, ok := parseGitClientBoolFlag(arg, "--commit=", stderr)
			if !ok {
				return 2
			}
			req.InitialCommit = v
		case arg == "--remote":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --remote benötigt eine Remote-URL.")
				return 2
			}
			i++
			req.RemoteURL = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--remote="):
			req.RemoteURL = strings.TrimSpace(strings.TrimPrefix(arg, "--remote="))
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseGitClientBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git init <elternordner> <ordnername> [--branch main] [--readme] [--gitignore node|go|python|generic] [--commit] [--remote <url>] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git init: %s\n", arg)
			return 2
		default:
			if parentArg == "" {
				parentArg = strings.TrimSpace(arg)
				continue
			}
			if req.FolderName == "" {
				req.FolderName = strings.TrimSpace(arg)
				continue
			}
			fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git init: %s\n", arg)
			return 2
		}
	}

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

func runGitRemotes(args []string, stdout, stderr io.Writer) int {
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
			fmt.Fprintln(stdout, "Verwendung: zenit-ops git remotes [pfad] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für git remotes: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für git remotes: %s\n", arg)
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

func parseGitClientBoolFlag(arg, prefix string, stderr io.Writer) (bool, bool) {
	v, err := strconv.ParseBool(strings.TrimPrefix(arg, prefix))
	if err != nil {
		flagName := strings.TrimSuffix(prefix, "=")
		fmt.Fprintf(stderr, "Fehler: ungültiger Wert für %s: %s\n", flagName, arg)
		return false, false
	}
	return v, true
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
