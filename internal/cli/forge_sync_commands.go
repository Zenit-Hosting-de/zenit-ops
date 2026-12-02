package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
)

const (
	cliForgeSyncStatusTimeout = 15 * time.Second
	cliForgeSyncOpTimeout     = 120 * time.Second
)

// forgeSyncHelpText returns the CLI help lines for the 7 git-sync and release
// subcommands so printForgeUsage in forge_commands.go can include them verbatim.
func forgeSyncHelpText() string {
	var b strings.Builder
	b.WriteString("  zenit-ops forge status [pfad] [--instance <id>] [--json]\n")
	b.WriteString("      Lokalen Git-Sync-Status, Ahead/Behind, Remote, erkannte Forge-Instanz, Auth-Modus & letzten Tag anzeigen\n")
	b.WriteString("  zenit-ops forge fetch [pfad] [--instance <id>] [--remote <name>] [--prune] [--no-tags] [--https-token] [--json]\n")
	b.WriteString("      Änderungen & Tags (Standard: mit Tags, abschaltbar über --no-tags) vom Remote abrufen\n")
	b.WriteString("  zenit-ops forge pull [pfad] [--rebase] [--autostash] [--branch <name>] [--remote <name>] [--instance <id>] [--https-token] [--json]\n")
	b.WriteString("      Remote-Commits in den lokalen Branch integrieren (optional mit --rebase / --autostash)\n")
	b.WriteString("  zenit-ops forge push [pfad] [--branch <name>] [--remote <name>] [--commit <msg>] [--tags] [--upstream] [--force-with-lease] [--instance <id>] [--https-token] [--json]\n")
	b.WriteString("      Lokale Commits (optional inkl. Auto-Commit via --commit und --tags) zum Remote pushen\n")
	b.WriteString("  zenit-ops forge tag <tagName> [pfad] [--target <ref>] [--message <msg>] [--lightweight] [--push] [--instance <id>] [--https-token] [--json]\n")
	b.WriteString("      Git-Tag (Standard: annotiert, oder --lightweight) anlegen und optional via --push veröffentlichen\n")
	b.WriteString("  zenit-ops forge changelog [pfad] [--from <tag>] [--next <tag>] [--bump patch|minor|major|prerelease] [--fetch] [--instance <id>] [--https-token] [--json]\n")
	b.WriteString("      Conventional-Commits-Changelog & SemVer-Empfehlungen aus der Git-Historie erzeugen\n")
	b.WriteString("  zenit-ops forge release [pfad] --tag <vX.Y.Z> [--name <title>] [--body <md>] [--target <ref>] [--repo <owner/repo>]\n")
	b.WriteString("                          [--write-changelog] [--commit-changelog] [--push-branch] [--no-tag] [--push-tag|--no-push-tag]\n")
	b.WriteString("                          [--no-forge-release] [--draft] [--prerelease] [--instance <id>] [--https-token] [--json]\n")
	b.WriteString("      End-to-End-Release ausführen (Standard: Tag erstellen, Forge-Release veröffentlichen, Tag pushen wenn --push-tag/--push-branch oder Forge-Release aktiv ist, sofern nicht --no-push-tag)\n")
	return b.String()
}

// runForgeSyncSubcommand dispatches the 7 git-sync and release subcommands of `zenit-ops forge`.
// For unknown subcommands it returns (false, 0).
func runForgeSyncSubcommand(subcmd string, args []string, stdout, stderr io.Writer, svc *gitforge.Service) (handled bool, exitCode int) {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}

	switch strings.TrimSpace(subcmd) {
	case "status":
		return true, runForgeStatus(args, stdout, stderr, svc)
	case "fetch":
		return true, runForgeFetch(args, stdout, stderr, svc)
	case "pull":
		return true, runForgePull(args, stdout, stderr, svc)
	case "push":
		return true, runForgePush(args, stdout, stderr, svc)
	case "tag":
		return true, runForgeTag(args, stdout, stderr, svc)
	case "changelog":
		return true, runForgeChangelog(args, stdout, stderr, svc)
	case "release":
		return true, runForgeRelease(args, stdout, stderr, svc)
	default:
		return false, 0
	}
}

func runForgeStatus(args []string, stdout, stderr io.Writer, svc *gitforge.Service) int {
	repoArg := "."
	pathSet := false
	instanceID := ""
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--instance" || arg == "-i":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --instance benötigt eine Instanz-ID.")
				return 2
			}
			i++
			instanceID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--instance="):
			instanceID = strings.TrimSpace(strings.TrimPrefix(arg, "--instance="))
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseForgeSyncBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge status [pfad] [--instance <id>] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge status: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge status: %s\n", arg)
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
	if svc == nil {
		fmt.Fprintln(stderr, "Fehler: Git-Forge-Service ist nicht initialisiert.")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliForgeSyncStatusTimeout)
	defer cancel()

	status, err := svc.SyncStatus(ctx, absPath, instanceID)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Ermitteln des Git-Sync-Status: %v\n", err)
		return 1
	}

	if asJSON {
		if code := writeCLIJSON(stdout, status); code != 0 {
			return code
		}
		if !status.IsGitRepo {
			return 1
		}
		return 0
	}

	printForgeStatus(stdout, status)
	if !status.IsGitRepo {
		return 1
	}
	return 0
}

func runForgeFetch(args []string, stdout, stderr io.Writer, svc *gitforge.Service) int {
	repoArg := "."
	pathSet := false
	req := gitforge.GitFetchRequest{
		Tags: true,
	}
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--instance" || arg == "-i":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --instance benötigt eine Instanz-ID.")
				return 2
			}
			i++
			req.InstanceID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--instance="):
			req.InstanceID = strings.TrimSpace(strings.TrimPrefix(arg, "--instance="))
		case arg == "--remote" || arg == "-r":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --remote benötigt einen Remote-Namen.")
				return 2
			}
			i++
			req.Remote = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--remote="):
			req.Remote = strings.TrimSpace(strings.TrimPrefix(arg, "--remote="))
		case arg == "--prune":
			req.Prune = true
		case strings.HasPrefix(arg, "--prune="):
			v, ok := parseForgeSyncBoolFlag(arg, "--prune=", stderr)
			if !ok {
				return 2
			}
			req.Prune = v
		case arg == "--no-tags":
			req.Tags = false
		case arg == "--tags":
			req.Tags = true
		case strings.HasPrefix(arg, "--tags="):
			v, ok := parseForgeSyncBoolFlag(arg, "--tags=", stderr)
			if !ok {
				return 2
			}
			req.Tags = v
		case arg == "--https-token":
			req.UseTokenHTTPS = true
		case strings.HasPrefix(arg, "--https-token="):
			v, ok := parseForgeSyncBoolFlag(arg, "--https-token=", stderr)
			if !ok {
				return 2
			}
			req.UseTokenHTTPS = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseForgeSyncBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge fetch [pfad] [--instance <id>] [--remote <name>] [--prune] [--no-tags] [--https-token] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge fetch: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge fetch: %s\n", arg)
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
	if svc == nil {
		fmt.Fprintln(stderr, "Fehler: Git-Forge-Service ist nicht initialisiert.")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliForgeSyncOpTimeout)
	defer cancel()

	res, err := svc.Fetch(ctx, absPath, req)
	return handleForgeSyncResult("fetch", absPath, res, err, asJSON, stdout, stderr)
}

func runForgePull(args []string, stdout, stderr io.Writer, svc *gitforge.Service) int {
	repoArg := "."
	pathSet := false
	var req gitforge.GitPullRequest
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--rebase":
			req.Rebase = true
		case strings.HasPrefix(arg, "--rebase="):
			v, ok := parseForgeSyncBoolFlag(arg, "--rebase=", stderr)
			if !ok {
				return 2
			}
			req.Rebase = v
		case arg == "--autostash":
			req.Autostash = true
		case strings.HasPrefix(arg, "--autostash="):
			v, ok := parseForgeSyncBoolFlag(arg, "--autostash=", stderr)
			if !ok {
				return 2
			}
			req.Autostash = v
		case arg == "--branch" || arg == "-b":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --branch benötigt einen Branch-Namen.")
				return 2
			}
			i++
			req.Branch = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--branch="):
			req.Branch = strings.TrimSpace(strings.TrimPrefix(arg, "--branch="))
		case arg == "--remote" || arg == "-r":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --remote benötigt einen Remote-Namen.")
				return 2
			}
			i++
			req.Remote = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--remote="):
			req.Remote = strings.TrimSpace(strings.TrimPrefix(arg, "--remote="))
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
			v, ok := parseForgeSyncBoolFlag(arg, "--https-token=", stderr)
			if !ok {
				return 2
			}
			req.UseTokenHTTPS = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseForgeSyncBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge pull [pfad] [--rebase] [--autostash] [--branch <name>] [--remote <name>] [--instance <id>] [--https-token] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge pull: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge pull: %s\n", arg)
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
	if svc == nil {
		fmt.Fprintln(stderr, "Fehler: Git-Forge-Service ist nicht initialisiert.")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliForgeSyncOpTimeout)
	defer cancel()

	res, err := svc.Pull(ctx, absPath, req)
	return handleForgeSyncResult("pull", absPath, res, err, asJSON, stdout, stderr)
}

func runForgePush(args []string, stdout, stderr io.Writer, svc *gitforge.Service) int {
	repoArg := "."
	pathSet := false
	var req gitforge.GitPushRequest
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
			req.Branch = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--branch="):
			req.Branch = strings.TrimSpace(strings.TrimPrefix(arg, "--branch="))
		case arg == "--remote" || arg == "-r":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --remote benötigt einen Remote-Namen.")
				return 2
			}
			i++
			req.Remote = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--remote="):
			req.Remote = strings.TrimSpace(strings.TrimPrefix(arg, "--remote="))
		case arg == "--commit" || arg == "-m":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --commit benötigt eine Commit-Nachricht.")
				return 2
			}
			i++
			req.CommitMessage = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--commit="):
			req.CommitMessage = strings.TrimSpace(strings.TrimPrefix(arg, "--commit="))
		case arg == "--tags":
			req.PushTags = true
		case strings.HasPrefix(arg, "--tags="):
			v, ok := parseForgeSyncBoolFlag(arg, "--tags=", stderr)
			if !ok {
				return 2
			}
			req.PushTags = v
		case arg == "--upstream" || arg == "-u":
			req.SetUpstream = true
		case strings.HasPrefix(arg, "--upstream="):
			v, ok := parseForgeSyncBoolFlag(arg, "--upstream=", stderr)
			if !ok {
				return 2
			}
			req.SetUpstream = v
		case arg == "--force-with-lease":
			req.ForceWithLease = true
		case strings.HasPrefix(arg, "--force-with-lease="):
			v, ok := parseForgeSyncBoolFlag(arg, "--force-with-lease=", stderr)
			if !ok {
				return 2
			}
			req.ForceWithLease = v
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
			v, ok := parseForgeSyncBoolFlag(arg, "--https-token=", stderr)
			if !ok {
				return 2
			}
			req.UseTokenHTTPS = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseForgeSyncBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge push [pfad] [--branch <name>] [--remote <name>] [--commit <msg>] [--tags] [--upstream] [--force-with-lease] [--instance <id>] [--https-token] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge push: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge push: %s\n", arg)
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
	if svc == nil {
		fmt.Fprintln(stderr, "Fehler: Git-Forge-Service ist nicht initialisiert.")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliForgeSyncOpTimeout)
	defer cancel()

	res, err := svc.Push(ctx, absPath, req)
	return handleForgeSyncResult("push", absPath, res, err, asJSON, stdout, stderr)
}

func runForgeTag(args []string, stdout, stderr io.Writer, svc *gitforge.Service) int {
	repoArg := "."
	pathSet := false
	req := gitforge.CreateTagRequest{
		Annotated: true,
	}
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--target":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --target benötigt eine Git-Referenz (z. B. HEAD oder Commit-SHA).")
				return 2
			}
			i++
			req.TargetRef = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--target="):
			req.TargetRef = strings.TrimSpace(strings.TrimPrefix(arg, "--target="))
		case arg == "--message" || arg == "-m":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --message benötigt eine Tag-Nachricht.")
				return 2
			}
			i++
			req.Message = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--message="):
			req.Message = strings.TrimSpace(strings.TrimPrefix(arg, "--message="))
		case arg == "--lightweight":
			req.Annotated = false
		case strings.HasPrefix(arg, "--lightweight="):
			v, ok := parseForgeSyncBoolFlag(arg, "--lightweight=", stderr)
			if !ok {
				return 2
			}
			req.Annotated = !v
		case arg == "--push":
			req.Push = true
		case strings.HasPrefix(arg, "--push="):
			v, ok := parseForgeSyncBoolFlag(arg, "--push=", stderr)
			if !ok {
				return 2
			}
			req.Push = v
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
			v, ok := parseForgeSyncBoolFlag(arg, "--https-token=", stderr)
			if !ok {
				return 2
			}
			req.UseTokenHTTPS = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseForgeSyncBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge tag <tagName> [pfad] [--target <ref>] [--message <msg>] [--lightweight] [--push] [--instance <id>] [--https-token] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge tag: %s\n", arg)
			return 2
		default:
			if req.TagName == "" {
				req.TagName = strings.TrimSpace(arg)
				continue
			}
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge tag: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	if req.TagName == "" {
		fmt.Fprintln(stderr, "Fehler: <tagName> ist erforderlich (Verwendung: zenit-ops forge tag <tagName> [pfad] [--push]).")
		return 2
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}
	if svc == nil {
		fmt.Fprintln(stderr, "Fehler: Git-Forge-Service ist nicht initialisiert.")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliForgeSyncOpTimeout)
	defer cancel()

	res, err := svc.CreateAndPushTag(ctx, absPath, req)
	if err != nil {
		if asJSON && (res.TagName != "" || res.Error != "" || res.Output != "") {
			res.OK = false
			if strings.TrimSpace(res.Error) == "" {
				res.Error = err.Error()
			}
			_ = writeCLIJSON(stdout, res)
			return 1
		}
		fmt.Fprintf(stderr, "Fehler bei forge tag: %v\n", err)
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

	printForgeTagResult(stdout, res)
	if !res.OK {
		return 1
	}
	return 0
}

func runForgeChangelog(args []string, stdout, stderr io.Writer, svc *gitforge.Service) int {
	repoArg := "."
	pathSet := false
	var req gitforge.ChangelogRequest
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--from":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --from benötigt einen Start-Tag.")
				return 2
			}
			i++
			req.FromTag = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--from="):
			req.FromTag = strings.TrimSpace(strings.TrimPrefix(arg, "--from="))
		case arg == "--next":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --next benötigt den Ziel-Tag (z. B. v1.2.0).")
				return 2
			}
			i++
			req.NextTag = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--next="):
			req.NextTag = strings.TrimSpace(strings.TrimPrefix(arg, "--next="))
		case arg == "--bump":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --bump benötigt patch, minor, major oder prerelease.")
				return 2
			}
			i++
			req.Bump = strings.ToLower(strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "--bump="):
			req.Bump = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(arg, "--bump=")))
		case arg == "--fetch":
			req.FetchTags = true
		case strings.HasPrefix(arg, "--fetch="):
			v, ok := parseForgeSyncBoolFlag(arg, "--fetch=", stderr)
			if !ok {
				return 2
			}
			req.FetchTags = v
		case arg == "--max-commits":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --max-commits benötigt eine positive Ganzzahl.")
				return 2
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --max-commits %q (erwartet >= 1).\n", args[i])
				return 2
			}
			req.MaxCommits = n
		case strings.HasPrefix(arg, "--max-commits="):
			raw := strings.TrimPrefix(arg, "--max-commits=")
			n, err := strconv.Atoi(raw)
			if err != nil || n <= 0 {
				fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --max-commits %q (erwartet >= 1).\n", raw)
				return 2
			}
			req.MaxCommits = n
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
			v, ok := parseForgeSyncBoolFlag(arg, "--https-token=", stderr)
			if !ok {
				return 2
			}
			req.UseTokenHTTPS = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseForgeSyncBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge changelog [pfad] [--from <tag>] [--next <tag>] [--bump patch|minor|major|prerelease] [--fetch] [--instance <id>] [--https-token] [--json]")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge changelog: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge changelog: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	switch req.Bump {
	case "", "patch", "minor", "major", "prerelease":
	default:
		fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --bump %q (erlaubt: patch, minor, major, prerelease).\n", req.Bump)
		return 2
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}
	if svc == nil {
		fmt.Fprintln(stderr, "Fehler: Git-Forge-Service ist nicht initialisiert.")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliForgeSyncOpTimeout)
	defer cancel()

	res, err := svc.BuildReleaseChangelog(ctx, absPath, req)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Erzeugen des Changelogs: %v\n", err)
		return 1
	}

	if asJSON {
		return writeCLIJSON(stdout, res)
	}

	printForgeChangelog(stdout, res)
	return 0
}

func runForgeRelease(args []string, stdout, stderr io.Writer, svc *gitforge.Service) int {
	repoArg := "."
	pathSet := false
	req := gitforge.PublishReleaseRequest{
		CreateTag:           true,
		PublishForgeRelease: true,
	}
	pushTagExplicit := false
	asJSON := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--tag" || arg == "-t":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --tag benötigt einen Tag-Namen (z. B. v1.2.0).")
				return 2
			}
			i++
			req.TagName = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--tag="):
			req.TagName = strings.TrimSpace(strings.TrimPrefix(arg, "--tag="))
		case arg == "--name" || arg == "-n":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --name benötigt einen Release-Titel.")
				return 2
			}
			i++
			req.Name = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--name="):
			req.Name = strings.TrimSpace(strings.TrimPrefix(arg, "--name="))
		case arg == "--body":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --body benötigt Markdown-Text.")
				return 2
			}
			i++
			req.Body = args[i]
		case strings.HasPrefix(arg, "--body="):
			req.Body = strings.TrimPrefix(arg, "--body=")
		case arg == "--target":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --target benötigt eine Ziel-Referenz.")
				return 2
			}
			i++
			req.TargetRef = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--target="):
			req.TargetRef = strings.TrimSpace(strings.TrimPrefix(arg, "--target="))
		case arg == "--repo":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --repo benötigt einen Repository-Pfad (z. B. owner/repo).")
				return 2
			}
			i++
			req.Repo = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--repo="):
			req.Repo = strings.TrimSpace(strings.TrimPrefix(arg, "--repo="))
		case arg == "--commit-message":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --commit-message benötigt eine Commit-Nachricht.")
				return 2
			}
			i++
			req.CommitMessage = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--commit-message="):
			req.CommitMessage = strings.TrimSpace(strings.TrimPrefix(arg, "--commit-message="))
		case arg == "--tag-message":
			if i+1 >= len(args) {
				fmt.Fprintln(stderr, "Fehler: --tag-message benötigt eine Tag-Nachricht.")
				return 2
			}
			i++
			req.TagMessage = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--tag-message="):
			req.TagMessage = strings.TrimSpace(strings.TrimPrefix(arg, "--tag-message="))
		case arg == "--write-changelog":
			req.WriteChangelogFile = true
		case strings.HasPrefix(arg, "--write-changelog="):
			v, ok := parseForgeSyncBoolFlag(arg, "--write-changelog=", stderr)
			if !ok {
				return 2
			}
			req.WriteChangelogFile = v
		case arg == "--commit-changelog":
			req.CommitChangelog = true
		case strings.HasPrefix(arg, "--commit-changelog="):
			v, ok := parseForgeSyncBoolFlag(arg, "--commit-changelog=", stderr)
			if !ok {
				return 2
			}
			req.CommitChangelog = v
		case arg == "--push-branch":
			req.PushBranch = true
		case strings.HasPrefix(arg, "--push-branch="):
			v, ok := parseForgeSyncBoolFlag(arg, "--push-branch=", stderr)
			if !ok {
				return 2
			}
			req.PushBranch = v
		case arg == "--no-tag":
			req.CreateTag = false
		case arg == "--push-tag":
			req.PushTag = true
			pushTagExplicit = true
		case strings.HasPrefix(arg, "--push-tag="):
			v, ok := parseForgeSyncBoolFlag(arg, "--push-tag=", stderr)
			if !ok {
				return 2
			}
			req.PushTag = v
			pushTagExplicit = true
		case arg == "--no-push-tag":
			req.PushTag = false
			pushTagExplicit = true
		case arg == "--no-forge-release":
			req.PublishForgeRelease = false
		case arg == "--draft":
			req.Draft = true
		case strings.HasPrefix(arg, "--draft="):
			v, ok := parseForgeSyncBoolFlag(arg, "--draft=", stderr)
			if !ok {
				return 2
			}
			req.Draft = v
		case arg == "--prerelease":
			req.Prerelease = true
		case strings.HasPrefix(arg, "--prerelease="):
			v, ok := parseForgeSyncBoolFlag(arg, "--prerelease=", stderr)
			if !ok {
				return 2
			}
			req.Prerelease = v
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
			v, ok := parseForgeSyncBoolFlag(arg, "--https-token=", stderr)
			if !ok {
				return 2
			}
			req.UseTokenHTTPS = v
		case arg == "--json":
			asJSON = true
		case strings.HasPrefix(arg, "--json="):
			v, ok := parseForgeSyncBoolFlag(arg, "--json=", stderr)
			if !ok {
				return 2
			}
			asJSON = v
		case arg == "--help" || arg == "-h":
			fmt.Fprintln(stdout, "Verwendung: zenit-ops forge release [pfad] --tag <vX.Y.Z> [--name <title>] [--body <md>] [--target <ref>] [--repo <owner/repo>] [--write-changelog] [--commit-changelog] [--push-branch] [--no-tag] [--push-tag|--no-push-tag] [--no-forge-release] [--draft] [--prerelease] [--instance <id>] [--https-token] [--json]")
			fmt.Fprintln(stdout, "Standardwerte: Tag erstellen aktiv (außer --no-tag), Forge-Release aktiv (außer --no-forge-release), Tag-Push aktiv wenn --push-branch oder Forge-Release aktiv ist (abschaltbar via --no-push-tag).")
			return 0
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für forge release: %s\n", arg)
			return 2
		default:
			if pathSet {
				fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge release: %s\n", arg)
				return 2
			}
			repoArg = arg
			pathSet = true
		}
	}

	if req.TagName == "" {
		fmt.Fprintln(stderr, "Fehler: --tag <vX.Y.Z> ist erforderlich (Verwendung: zenit-ops forge release [pfad] --tag <vX.Y.Z>).")
		return 2
	}

	// Default PushTag: enabled automatically when pushing the branch or publishing
	// a forge release, unless explicitly overridden via --push-tag / --no-push-tag.
	if !pushTagExplicit && (req.PushBranch || req.PublishForgeRelease) {
		req.PushTag = true
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}
	if svc == nil {
		fmt.Fprintln(stderr, "Fehler: Git-Forge-Service ist nicht initialisiert.")
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), cliForgeSyncOpTimeout)
	defer cancel()

	res, err := svc.PublishRelease(ctx, absPath, req)
	if err != nil {
		if asJSON && (res.TagName != "" || len(res.Steps) > 0 || res.Error != "") {
			res.OK = false
			if strings.TrimSpace(res.Error) == "" {
				res.Error = err.Error()
			}
			_ = writeCLIJSON(stdout, res)
			return 1
		}
		fmt.Fprintf(stderr, "Fehler beim Veröffentlichen des Releases: %v\n", err)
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

	printForgeReleaseResult(stdout, res)
	if !res.OK {
		return 1
	}
	return 0
}

func handleForgeSyncResult(operation, absPath string, res gitforge.GitSyncResult, err error, asJSON bool, stdout, stderr io.Writer) int {
	if err != nil {
		if asJSON && (res.Operation != "" || res.Error != "" || res.Output != "") {
			res.OK = false
			if strings.TrimSpace(res.Operation) == "" {
				res.Operation = operation
			}
			if strings.TrimSpace(res.Error) == "" {
				res.Error = err.Error()
			}
			_ = writeCLIJSON(stdout, res)
			return 1
		}
		fmt.Fprintf(stderr, "Fehler bei forge %s: %v\n", operation, err)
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

	printForgeSyncResult(stdout, operation, absPath, res)
	if !res.OK {
		return 1
	}
	return 0
}

func printForgeStatus(stdout io.Writer, status gitforge.GitSyncStatus) {
	fmt.Fprintf(stdout, "Zenit Ops Git-Forge Sync-Status: %s\n", fallbackDash(status.RepoPath))
	fmt.Fprintln(stdout, "================================================================")

	gitRepoText := "nein"
	if status.IsGitRepo {
		gitRepoText = "ja"
	}
	fmt.Fprintf(stdout, "  Git-Repo:     %s\n", gitRepoText)
	fmt.Fprintf(stdout, "  Branch:       %s\n", fallbackDash(status.Branch))
	fmt.Fprintf(stdout, "  Upstream:     %s\n", fallbackDash(status.Upstream))
	fmt.Fprintf(stdout, "  Ahead/Behind: +%d / -%d\n", status.Ahead, status.Behind)

	dirtyText := fmt.Sprintf("sauber (%d Änderungen)", status.DirtyCount)
	if !status.Clean || status.DirtyCount > 0 {
		dirtyText = fmt.Sprintf("unclean (%d Änderungen)", status.DirtyCount)
	}
	fmt.Fprintf(stdout, "  Arbeitsbaum:  %s\n", dirtyText)

	remoteLine := "-"
	if strings.TrimSpace(status.RemoteName) != "" || strings.TrimSpace(status.RemoteURL) != "" {
		if strings.TrimSpace(status.RemoteName) != "" && strings.TrimSpace(status.RemoteURL) != "" {
			remoteLine = fmt.Sprintf("%s (%s)", status.RemoteName, status.RemoteURL)
		} else if strings.TrimSpace(status.RemoteName) != "" {
			remoteLine = status.RemoteName
		} else {
			remoteLine = status.RemoteURL
		}
	}
	fmt.Fprintf(stdout, "  Remote:       %s\n", remoteLine)

	instLine := "nicht erkannt"
	if status.Detected {
		name := fallbackDash(status.InstanceName)
		parts := []string{name}
		if strings.TrimSpace(status.InstanceID) != "" {
			parts = append(parts, "("+status.InstanceID+")")
		}
		if strings.TrimSpace(string(status.Provider)) != "" {
			parts = append(parts, "["+string(status.Provider)+"]")
		}
		instLine = strings.Join(parts, " ")
	}
	fmt.Fprintf(stdout, "  Instanz:      %s\n", instLine)

	if strings.TrimSpace(status.FullPath) != "" {
		fmt.Fprintf(stdout, "  Repository:   %s\n", status.FullPath)
	}

	authLine := fallbackDash(status.AuthMode)
	if status.HasToken {
		authLine += " (PAT konfiguriert)"
	}
	fmt.Fprintf(stdout, "  Auth-Modus:   %s\n", authLine)
	fmt.Fprintf(stdout, "  Letzter Tag:  %s\n", fallbackDash(status.LatestTag))

	if strings.TrimSpace(status.Error) != "" {
		fmt.Fprintf(stdout, "  Hinweis:      %s\n", status.Error)
	}
}

func printForgeSyncResult(stdout io.Writer, operation, absPath string, res gitforge.GitSyncResult) {
	op := strings.TrimSpace(res.Operation)
	if op == "" {
		op = operation
	}
	statusLabel := "OK"
	if !res.OK {
		statusLabel = "FEHLGESCHLAGEN"
	}

	fmt.Fprintf(stdout, "Zenit Ops Git-Forge %s: %s\n", strings.ToUpper(op), absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Status:       %s\n", statusLabel)
	fmt.Fprintf(stdout, "  Remote:       %s\n", fallbackDash(res.Remote))
	if strings.TrimSpace(res.Branch) != "" {
		fmt.Fprintf(stdout, "  Branch:       %s\n", res.Branch)
	}
	if strings.TrimSpace(res.CommitSHA) != "" {
		fmt.Fprintf(stdout, "  Commit:       %s\n", forgeSyncShortSHA(res.CommitSHA))
	}
	fmt.Fprintf(stdout, "  Auth:         %s\n", fallbackDash(res.AuthUsed))
	if strings.TrimSpace(res.InstanceID) != "" {
		fmt.Fprintf(stdout, "  Instanz:      %s\n", res.InstanceID)
	}
	writeForgeSyncIndentedOutput(stdout, res.Output)
	if strings.TrimSpace(res.Error) != "" {
		fmt.Fprintf(stdout, "  Fehler:       %s\n", res.Error)
	}
}

func printForgeTagResult(stdout io.Writer, res gitforge.TagResult) {
	statusLabel := "OK"
	if !res.OK {
		statusLabel = "FEHLGESCHLAGEN"
	}
	tagType := "lightweight"
	if res.Annotated {
		tagType = "annotiert"
	}
	pushedText := "nein"
	if res.Pushed {
		pushedText = "ja"
	}

	fmt.Fprintf(stdout, "Zenit Ops Git-Forge Tag: %s\n", fallbackDash(res.TagName))
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Status:       %s\n", statusLabel)
	fmt.Fprintf(stdout, "  Typ:          %s\n", tagType)
	fmt.Fprintf(stdout, "  Ziel-Ref:     %s\n", fallbackDash(res.TargetRef))
	if strings.TrimSpace(res.CommitSHA) != "" {
		fmt.Fprintf(stdout, "  Commit:       %s\n", forgeSyncShortSHA(res.CommitSHA))
	}
	fmt.Fprintf(stdout, "  Gepusht:      %s\n", pushedText)
	if strings.TrimSpace(res.AuthUsed) != "" {
		fmt.Fprintf(stdout, "  Auth:         %s\n", res.AuthUsed)
	}
	writeForgeSyncIndentedOutput(stdout, res.Output)
	if strings.TrimSpace(res.Error) != "" {
		fmt.Fprintf(stdout, "  Fehler:       %s\n", res.Error)
	}
}

func printForgeChangelog(stdout io.Writer, res gitforge.ChangelogResult) {
	title := strings.TrimSpace(res.RepoName)
	if title == "" {
		title = fallbackDash(res.RepoPath)
	}

	fmt.Fprintf(stdout, "Zenit Ops Git-Forge Changelog: %s\n", title)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Letzter Tag:  %s  |  Nächster Tag: %s\n", fallbackDash(res.LatestTag), fallbackDash(res.NextTag))
	fmt.Fprintf(stdout, "  Commits:      %d  (Breaking: %d, Features: %d, Fixes: %d)\n",
		len(res.Commits), res.BreakingCount, res.FeatureCount, res.FixCount)
	if strings.TrimSpace(res.BumpOptions.Recommended) != "" {
		fmt.Fprintf(stdout, "  SemVer-Tipp:  %s (Patch: %s, Minor: %s, Major: %s, Pre: %s)\n",
			res.BumpOptions.Recommended,
			fallbackDash(res.BumpOptions.Patch),
			fallbackDash(res.BumpOptions.Minor),
			fallbackDash(res.BumpOptions.Major),
			fallbackDash(res.BumpOptions.Prerelease))
	}
	if strings.TrimSpace(res.BumpOptions.Reason) != "" {
		fmt.Fprintf(stdout, "  Begründung:   %s\n", res.BumpOptions.Reason)
	}
	if strings.TrimSpace(res.CompareURL) != "" {
		fmt.Fprintf(stdout, "  Compare-URL:  %s\n", res.CompareURL)
	}
	if res.HasChangelogFile && strings.TrimSpace(res.ChangelogFilePath) != "" {
		fmt.Fprintf(stdout, "  CHANGELOG:    %s\n", res.ChangelogFilePath)
	}

	if strings.TrimSpace(res.Markdown) != "" {
		fmt.Fprintln(stdout)
		fmt.Fprint(stdout, res.Markdown)
		if !strings.HasSuffix(res.Markdown, "\n") {
			fmt.Fprintln(stdout)
		}
	}
}

func printForgeReleaseResult(stdout io.Writer, res gitforge.PublishReleaseResult) {
	statusLabel := "OK"
	if !res.OK {
		statusLabel = "FEHLGESCHLAGEN"
	}

	fmt.Fprintf(stdout, "Zenit Ops Git-Forge Release: %s\n", fallbackDash(res.TagName))
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Status:       %s\n", statusLabel)
	fmt.Fprintf(stdout, "  Release-Name: %s\n", fallbackDash(res.ReleaseName))
	if strings.TrimSpace(res.Branch) != "" {
		fmt.Fprintf(stdout, "  Branch:       %s\n", res.Branch)
	}
	if strings.TrimSpace(res.CommitSHA) != "" {
		fmt.Fprintf(stdout, "  Commit:       %s\n", forgeSyncShortSHA(res.CommitSHA))
	}
	if strings.TrimSpace(res.AuthUsed) != "" {
		fmt.Fprintf(stdout, "  Auth:         %s\n", res.AuthUsed)
	}
	webURL := strings.TrimSpace(res.WebURL)
	if webURL == "" && res.Release != nil {
		webURL = strings.TrimSpace(res.Release.URL)
	}
	if webURL != "" {
		fmt.Fprintf(stdout, "  Web-URL:      %s\n", webURL)
	}

	if len(res.Steps) > 0 {
		fmt.Fprintln(stdout, "\n  Schritte:")
		for _, step := range res.Steps {
			fmt.Fprintf(stdout, "    [%-7s] %-14s %s\n",
				strings.ToUpper(fallbackDash(step.Status)),
				fallbackDash(step.Step),
				step.Message)
		}
	}

	if strings.TrimSpace(res.Error) != "" {
		fmt.Fprintf(stdout, "\n  Fehler:       %s\n", res.Error)
	}
}

func parseForgeSyncBoolFlag(arg, prefix string, stderr io.Writer) (bool, bool) {
	v, err := strconv.ParseBool(strings.TrimPrefix(arg, prefix))
	if err != nil {
		flagName := strings.TrimSuffix(prefix, "=")
		fmt.Fprintf(stderr, "Fehler: ungültiger Wert für %s: %s\n", flagName, arg)
		return false, false
	}
	return v, true
}

func forgeSyncShortSHA(sha string) string {
	s := strings.TrimSpace(sha)
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

func writeForgeSyncIndentedOutput(stdout io.Writer, output string) {
	trimmed := strings.TrimSpace(output)
	if trimmed == "" {
		return
	}
	fmt.Fprintln(stdout, "  Ausgabe:")
	for _, line := range strings.Split(trimmed, "\n") {
		fmt.Fprintf(stdout, "    %s\n", line)
	}
}
