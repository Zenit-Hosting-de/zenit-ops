package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

type gitRemotesOutput struct {
	RepoPath string               `json:"repoPath"`
	Count    int                  `json:"count"`
	Remotes  []gitops.RemoteEntry `json:"remotes"`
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
