package cli

import (
	"context"
	"errors"
	"flag"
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
	instanceID := ""
	asJSON := false

	fs := newFlagSet("forge status", stderr)
	fs.StringVar(&instanceID, "instance", "", "")
	fs.StringVar(&instanceID, "i", "", "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops forge status [pfad] [--instance <id>] [--json]") }
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge status: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	instanceID = strings.TrimSpace(instanceID)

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
	req := gitforge.GitFetchRequest{
		Tags: true,
	}
	asJSON := false

	fs := newFlagSet("forge fetch", stderr)
	fs.StringVar(&req.InstanceID, "instance", "", "")
	fs.StringVar(&req.InstanceID, "i", "", "")
	fs.StringVar(&req.Remote, "remote", "", "")
	fs.StringVar(&req.Remote, "r", "", "")
	fs.BoolVar(&req.Prune, "prune", false, "")
	fs.BoolVar(&req.Tags, "tags", true, "")
	fs.BoolFunc("no-tags", "", func(s string) error {
		v, err := strconv.ParseBool(s)
		req.Tags = !v
		return err
	})
	fs.BoolVar(&req.UseTokenHTTPS, "https-token", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops forge fetch [pfad] [--instance <id>] [--remote <name>] [--prune] [--no-tags] [--https-token] [--json]")
	}
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge fetch: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	req.InstanceID = strings.TrimSpace(req.InstanceID)
	req.Remote = strings.TrimSpace(req.Remote)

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
	var req gitforge.GitPullRequest
	asJSON := false

	fs := newFlagSet("forge pull", stderr)
	fs.BoolVar(&req.Rebase, "rebase", false, "")
	fs.BoolVar(&req.Autostash, "autostash", false, "")
	fs.StringVar(&req.Branch, "branch", "", "")
	fs.StringVar(&req.Branch, "b", "", "")
	fs.StringVar(&req.Remote, "remote", "", "")
	fs.StringVar(&req.Remote, "r", "", "")
	fs.StringVar(&req.InstanceID, "instance", "", "")
	fs.StringVar(&req.InstanceID, "i", "", "")
	fs.BoolVar(&req.UseTokenHTTPS, "https-token", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops forge pull [pfad] [--rebase] [--autostash] [--branch <name>] [--remote <name>] [--instance <id>] [--https-token] [--json]")
	}
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge pull: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	req.Branch = strings.TrimSpace(req.Branch)
	req.Remote = strings.TrimSpace(req.Remote)
	req.InstanceID = strings.TrimSpace(req.InstanceID)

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
	var req gitforge.GitPushRequest
	asJSON := false

	fs := newFlagSet("forge push", stderr)
	fs.StringVar(&req.Branch, "branch", "", "")
	fs.StringVar(&req.Branch, "b", "", "")
	fs.StringVar(&req.Remote, "remote", "", "")
	fs.StringVar(&req.Remote, "r", "", "")
	fs.StringVar(&req.CommitMessage, "commit", "", "")
	fs.StringVar(&req.CommitMessage, "m", "", "")
	fs.BoolVar(&req.PushTags, "tags", false, "")
	fs.BoolVar(&req.SetUpstream, "upstream", false, "")
	fs.BoolVar(&req.SetUpstream, "u", false, "")
	fs.BoolVar(&req.ForceWithLease, "force-with-lease", false, "")
	fs.StringVar(&req.InstanceID, "instance", "", "")
	fs.StringVar(&req.InstanceID, "i", "", "")
	fs.BoolVar(&req.UseTokenHTTPS, "https-token", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops forge push [pfad] [--branch <name>] [--remote <name>] [--commit <msg>] [--tags] [--upstream] [--force-with-lease] [--instance <id>] [--https-token] [--json]")
	}
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge push: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	req.Branch = strings.TrimSpace(req.Branch)
	req.Remote = strings.TrimSpace(req.Remote)
	req.CommitMessage = strings.TrimSpace(req.CommitMessage)
	req.InstanceID = strings.TrimSpace(req.InstanceID)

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
	req := gitforge.CreateTagRequest{
		Annotated: true,
	}
	asJSON := false

	fs := newFlagSet("forge tag", stderr)
	fs.StringVar(&req.TargetRef, "target", "", "")
	fs.StringVar(&req.Message, "message", "", "")
	fs.StringVar(&req.Message, "m", "", "")
	fs.BoolFunc("lightweight", "", func(s string) error {
		v, err := strconv.ParseBool(s)
		req.Annotated = !v
		return err
	})
	fs.BoolVar(&req.Push, "push", false, "")
	fs.StringVar(&req.InstanceID, "instance", "", "")
	fs.StringVar(&req.InstanceID, "i", "", "")
	fs.BoolVar(&req.UseTokenHTTPS, "https-token", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops forge tag <tagName> [pfad] [--target <ref>] [--message <msg>] [--lightweight] [--push] [--instance <id>] [--https-token] [--json]")
	}
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 2 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge tag: %s\n", pos[2])
		return 2
	}
	if len(pos) > 0 {
		req.TagName = strings.TrimSpace(pos[0])
	}
	if len(pos) > 1 {
		repoArg = pos[1]
	}
	req.TargetRef = strings.TrimSpace(req.TargetRef)
	req.Message = strings.TrimSpace(req.Message)
	req.InstanceID = strings.TrimSpace(req.InstanceID)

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
	var req gitforge.ChangelogRequest
	asJSON := false

	fs := newFlagSet("forge changelog", stderr)
	fs.StringVar(&req.FromTag, "from", "", "")
	fs.StringVar(&req.NextTag, "next", "", "")
	fs.StringVar(&req.Bump, "bump", "", "")
	fs.BoolVar(&req.FetchTags, "fetch", false, "")
	fs.Func("max-commits", "", func(v string) error {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return fmt.Errorf("ungültiger Wert für --max-commits %q (erwartet >= 1)", v)
		}
		req.MaxCommits = n
		return nil
	})
	fs.StringVar(&req.InstanceID, "instance", "", "")
	fs.StringVar(&req.InstanceID, "i", "", "")
	fs.BoolVar(&req.UseTokenHTTPS, "https-token", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops forge changelog [pfad] [--from <tag>] [--next <tag>] [--bump patch|minor|major|prerelease] [--fetch] [--instance <id>] [--https-token] [--json]")
	}
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge changelog: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	req.FromTag = strings.TrimSpace(req.FromTag)
	req.NextTag = strings.TrimSpace(req.NextTag)
	req.Bump = strings.ToLower(strings.TrimSpace(req.Bump))
	req.InstanceID = strings.TrimSpace(req.InstanceID)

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
	req := gitforge.PublishReleaseRequest{
		CreateTag:           true,
		PublishForgeRelease: true,
	}
	pushTagExplicit := false
	asJSON := false

	fs := newFlagSet("forge release", stderr)
	fs.StringVar(&req.TagName, "tag", "", "")
	fs.StringVar(&req.TagName, "t", "", "")
	fs.StringVar(&req.Name, "name", "", "")
	fs.StringVar(&req.Name, "n", "", "")
	fs.StringVar(&req.Body, "body", "", "")
	fs.StringVar(&req.TargetRef, "target", "", "")
	fs.StringVar(&req.Repo, "repo", "", "")
	fs.StringVar(&req.CommitMessage, "commit-message", "", "")
	fs.StringVar(&req.TagMessage, "tag-message", "", "")
	fs.BoolVar(&req.WriteChangelogFile, "write-changelog", false, "")
	fs.BoolVar(&req.CommitChangelog, "commit-changelog", false, "")
	fs.BoolVar(&req.PushBranch, "push-branch", false, "")
	fs.BoolFunc("no-tag", "", func(s string) error {
		v, err := strconv.ParseBool(s)
		req.CreateTag = !v
		return err
	})
	fs.BoolFunc("push-tag", "", func(s string) error {
		v, err := strconv.ParseBool(s)
		req.PushTag, pushTagExplicit = v, true
		return err
	})
	fs.BoolFunc("no-push-tag", "", func(s string) error {
		v, err := strconv.ParseBool(s)
		req.PushTag, pushTagExplicit = !v, true
		return err
	})
	fs.BoolFunc("no-forge-release", "", func(s string) error {
		v, err := strconv.ParseBool(s)
		req.PublishForgeRelease = !v
		return err
	})
	fs.BoolVar(&req.Draft, "draft", false, "")
	fs.BoolVar(&req.Prerelease, "prerelease", false, "")
	fs.StringVar(&req.InstanceID, "instance", "", "")
	fs.StringVar(&req.InstanceID, "i", "", "")
	fs.BoolVar(&req.UseTokenHTTPS, "https-token", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops forge release [pfad] --tag <vX.Y.Z> [--name <title>] [--body <md>] [--target <ref>] [--repo <owner/repo>] [--write-changelog] [--commit-changelog] [--push-branch] [--no-tag] [--push-tag|--no-push-tag] [--no-forge-release] [--draft] [--prerelease] [--instance <id>] [--https-token] [--json]")
		fmt.Fprintln(stdout, "Standardwerte: Tag erstellen aktiv (außer --no-tag), Forge-Release aktiv (außer --no-forge-release), Tag-Push aktiv wenn --push-branch oder Forge-Release aktiv ist (abschaltbar via --no-push-tag).")
	}
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente für forge release: %s\n", pos[1])
		return 2
	}
	if len(pos) == 1 {
		repoArg = pos[0]
	}
	req.TagName = strings.TrimSpace(req.TagName)
	req.Name = strings.TrimSpace(req.Name)
	req.TargetRef = strings.TrimSpace(req.TargetRef)
	req.Repo = strings.TrimSpace(req.Repo)
	req.CommitMessage = strings.TrimSpace(req.CommitMessage)
	req.TagMessage = strings.TrimSpace(req.TagMessage)
	req.InstanceID = strings.TrimSpace(req.InstanceID)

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
