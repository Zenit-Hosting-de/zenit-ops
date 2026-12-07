package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envarch"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/envvault"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/mcp"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/worktree"
)

type envCheckJSONOutput struct {
	Report envvault.VaultReport `json:"report"`
	Sync   *envvault.SyncResult `json:"sync,omitempty"`
}

func runEnvCheck(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."
	syncMissing := false
	strict := false
	asJSON := false

	fs := newFlagSet("env-check", stderr)
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops env-check [pfad] [--sync] [--strict] [--json]") }
	fs.BoolVar(&syncMissing, "sync", false, "")
	fs.BoolVar(&strict, "strict", false, "")
	fs.BoolVar(&asJSON, "json", false, "")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[1])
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

	resolvedDataDir := resolveDataDir(dataDir)
	ws := resolveWorkspaceConfigForCLI(resolvedDataDir, absPath)
	recommendedMCPs := collectRecommendedMCPsForCLI(ws)

	var syncRes *envvault.SyncResult
	if syncMissing {
		res, syncErr := envvault.SyncMissing(absPath, recommendedMCPs, envvault.SyncRequest{
			EnsureGitIgnore: true,
		})
		if syncErr != nil {
			fmt.Fprintf(stderr, "Fehler beim Synchronisieren fehlender .env-Variablen: %v\n", syncErr)
			return 1
		}
		syncRes = &res
	}

	report := envvault.ScanWorkspace(ws, recommendedMCPs)

	hasEnvHygieneIssue := !report.GitIgnoreSafe
	for _, f := range report.Files {
		if !f.IsExample && f.Exists && (f.IsTracked || !f.IsGitIgnored) {
			hasEnvHygieneIssue = true
			break
		}
	}
	strictFailed := strict && (len(report.SecretFindings) > 0 || hasEnvHygieneIssue)

	if asJSON {
		if code := writeCLIJSON(stdout, envCheckJSONOutput{
			Report: report,
			Sync:   syncRes,
		}); code != 0 {
			return code
		}
		if strictFailed {
			return 1
		}
		return 0
	}

	fmt.Fprintf(stdout, "Zenit Ops Env- & Secret-Hygiene: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Hygiene-Score:   %d/100\n", report.HealthScore)
	if report.GitIgnoreSafe {
		fmt.Fprintln(stdout, "  .gitignore:      OK (.env-Dateien geschützt)")
	} else {
		fmt.Fprintln(stdout, "  .gitignore:      WARNUNG (.env nicht geschützt oder in Git getrackt!)")
	}
	fmt.Fprintf(stdout, "  Variablen:       %d vorhanden, %d fehlend, %d leer (gesamt: %d)\n",
		report.PresentCount, report.MissingCount, report.EmptyCount, len(report.Variables))
	fmt.Fprintf(stdout, "  Secret-Findings: %d\n", len(report.SecretFindings))

	if syncRes != nil {
		fmt.Fprintln(stdout, "\nSync-Ergebnis:")
		fmt.Fprintf(stdout, "  Zieldatei:       %s\n", syncRes.TargetFile)
		fmt.Fprintf(stdout, "  Status:          %s\n", syncRes.Message)
		if len(syncRes.AddedKeys) > 0 {
			fmt.Fprintf(stdout, "  Hinzugefügt:     %s\n", strings.Join(syncRes.AddedKeys, ", "))
		}
		if len(syncRes.SkippedKeys) > 0 {
			fmt.Fprintf(stdout, "  Übersprungen:    %d bereits vorhanden\n", len(syncRes.SkippedKeys))
		}
		if syncRes.GitIgnoreUpdated {
			fmt.Fprintln(stdout, "  .gitignore:      aktualisiert (.env & .env.local eingetragen)")
		}
	}

	var missingOrEmpty []envvault.EnvVarEntry
	var presentEntries []envvault.EnvVarEntry
	for _, v := range report.Variables {
		if v.Status == "missing" || v.Status == "empty" {
			missingOrEmpty = append(missingOrEmpty, v)
		} else {
			presentEntries = append(presentEntries, v)
		}
	}

	if len(missingOrEmpty) > 0 {
		fmt.Fprintf(stdout, "\nFehlende / Leere Variablen (%d):\n", len(missingOrEmpty))
		for _, v := range missingOrEmpty {
			badge := "FEHLT"
			if v.Status == "empty" {
				badge = "LEER"
			}
			src := "-"
			if len(v.Sources) > 0 {
				src = strings.Join(v.Sources, ", ")
			}
			secretTag := ""
			if v.IsSecret {
				secretTag = " [SECRET]"
			}
			fmt.Fprintf(stdout, "  [%-5s] %-28s Quelle: %s%s\n", badge, v.Key, src, secretTag)
		}
	}

	if len(presentEntries) > 0 {
		fmt.Fprintf(stdout, "\nKonfigurierte Variablen (100%% maskiert, %d):\n", len(presentEntries))
		for _, v := range presentEntries {
			val := v.MaskedValue
			if val == "" {
				val = "(leer)"
			}
			fmt.Fprintf(stdout, "  [%-12s] %-28s = %s\n", strings.ToUpper(v.Status), v.Key, val)
		}
	}

	if len(report.SecretFindings) > 0 {
		fmt.Fprintf(stdout, "\nSecret-Findings (%d):\n", len(report.SecretFindings))
		for _, f := range report.SecretFindings {
			fmt.Fprintf(stdout, "  [%s] %s:%d (%s) — %s\n",
				strings.ToUpper(f.Severity), f.File, f.Line, f.Rule, f.Snippet)
		}
	} else {
		fmt.Fprintln(stdout, "\nSecret-Findings: keine potenziellen Secret-Leaks gefunden.")
	}

	if len(report.Recommendations) > 0 {
		fmt.Fprintln(stdout, "\nEmpfehlungen:")
		for _, rec := range report.Recommendations {
			fmt.Fprintf(stdout, "  - %s\n", rec)
		}
	}
	fmt.Fprintln(stdout, "\n  Secret-Schutz:   Sensible Dateien (.env, Keys) werden niemals im Klartext ausgegeben.")
	if strictFailed {
		return 1
	}
	return 0
}

func runWorktree(args []string, stdout, stderr io.Writer, dataDir string) int {
	if len(args) == 0 {
		return runWorktreeList(nil, stdout, stderr, dataDir)
	}

	first := strings.TrimSpace(args[0])
	switch first {
	case "--help", "-h", "help":
		printWorktreeUsage(stdout)
		return 0
	case "list":
		return runWorktreeList(args[1:], stdout, stderr, dataDir)
	case "create":
		return runWorktreeCreate(args[1:], stdout, stderr, dataDir)
	case "diff":
		return runWorktreeDiff(args[1:], stdout, stderr, dataDir)
	case "merge":
		return runWorktreeMerge(args[1:], stdout, stderr, dataDir)
	case "remove", "rm":
		return runWorktreeRemove(args[1:], stdout, stderr, dataDir)
	case "prune":
		return runWorktreePrune(args[1:], stdout, stderr)
	default:
		if strings.HasPrefix(first, "-") {
			fmt.Fprintf(stderr, "Fehler: unbekannte Option für worktree: %s\n", first)
			return 2
		}
		// Convenience: `zenit-ops worktree <pfad>` defaults to list if <pfad> is an existing directory.
		if info, err := os.Stat(expandHomePath(first)); err == nil && info.IsDir() {
			return runWorktreeList(args, stdout, stderr, dataDir)
		}
		fmt.Fprintf(stderr, "Fehler: unbekannter worktree-Unterbefehl %q (verfügbar: list, create, diff, merge, remove, prune).\n", first)
		return 2
	}
}

func printWorktreeUsage(w io.Writer) {
	fmt.Fprintln(w, "Verwendung:")
	fmt.Fprintln(w, "  zenit-ops worktree list [pfad]")
	fmt.Fprintln(w, "  zenit-ops worktree create <name> [--branch <branch>] [--base <ref>] [--existing] [pfad]")
	fmt.Fprintln(w, "  zenit-ops worktree diff <worktree-pfad-oder-name> [--base <ref>] [--stat] [--path <repo>] [--json] [repo-pfad]")
	fmt.Fprintln(w, "  zenit-ops worktree merge <branch-oder-name> [--strategy no-ff|squash|ff-only] [--delete-after-merge] [--delete-branch] [--force-dirty] [--message \"...\"] [--path <repo>] [--json] [repo-pfad]")
	fmt.Fprintln(w, "  zenit-ops worktree remove <worktree-pfad-oder-name> [--force] [--delete-branch] [--path <repo>] [--json] [repo-pfad]")
	fmt.Fprintln(w, "  zenit-ops worktree prune [pfad]")
}

func runWorktreeList(args []string, stdout, stderr io.Writer, dataDir string) int {
	repoArg := "."

	fs := newFlagSet("worktree list", stderr)
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops worktree list [pfad]") }
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[1])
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

	resolvedDataDir := resolveDataDir(dataDir)
	wsID, _ := resolveWorkspaceIdentity(resolvedDataDir, absPath)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	resp, err := worktree.List(ctx, resolvedDataDir, wsID, absPath)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Auflisten der Git-Worktrees: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Zenit Ops Git-Worktrees: %s\n", resp.RepoPath)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Gesamt: %d Worktree(s) · Verwaltet: %d · Dirty: %d\n\n",
		len(resp.Worktrees), resp.Managed, resp.Dirty)

	for _, wt := range resp.Worktrees {
		role := "LINKED"
		if wt.IsMain {
			role = "MAIN"
		} else if wt.IsManaged {
			role = "MANAGED"
		}
		branch := wt.Branch
		if branch == "" {
			if wt.IsDetached {
				branch = "(detached)"
			} else {
				branch = "-"
			}
		}
		shortSHA := wt.HeadSHA
		if len(shortSHA) > 7 {
			shortSHA = shortSHA[:7]
		}
		statusPart := "sauber"
		if wt.DirtyCount > 0 || wt.Untracked > 0 {
			statusPart = fmt.Sprintf("dirty=%d (untracked=%d)", wt.DirtyCount, wt.Untracked)
		}
		aheadBehind := ""
		if wt.Ahead > 0 || wt.Behind > 0 {
			aheadBehind = fmt.Sprintf(" [+%d/-%d]", wt.Ahead, wt.Behind)
		}
		fmt.Fprintf(stdout, "  [%-7s] %-20s Branch: %-24s HEAD: %-7s %s%s\n",
			role, wt.ID, branch, shortSHA, statusPart, aheadBehind)
		fmt.Fprintf(stdout, "            Pfad: %s\n", wt.Path)
	}
	return 0
}

func runWorktreeCreate(args []string, stdout, stderr io.Writer, dataDir string) int {
	var name, branch, baseRef string
	repoArg := "."
	pathSet := false
	existing := false

	fs := newFlagSet("worktree create", stderr)
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops worktree create <name> [--branch <branch>] [--base <ref>] [--existing] [pfad]")
	}
	fs.StringVar(&branch, "branch", "", "")
	fs.StringVar(&branch, "b", "", "")
	fs.StringVar(&baseRef, "base", "", "")
	fs.BoolVar(&existing, "existing", false, "")
	fs.Func("path", "", func(v string) error { repoArg, pathSet = v, true; return nil })
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		name = strings.TrimSpace(pos[0])
		pos = pos[1:]
	}
	if len(pos) > 0 && !pathSet {
		repoArg, pathSet = pos[0], true
		pos = pos[1:]
	}
	if len(pos) > 0 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[0])
		return 2
	}
	branch = strings.TrimSpace(branch)
	baseRef = strings.TrimSpace(baseRef)

	if name == "" {
		fmt.Fprintln(stderr, "Fehler: worktree create benötigt einen Namen (z. B. zenit-ops worktree create feature-auth).")
		return 2
	}

	absPath, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	resolvedDataDir := resolveDataDir(dataDir)
	wsID, _ := resolveWorkspaceIdentity(resolvedDataDir, absPath)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	wt, err := worktree.Create(ctx, resolvedDataDir, wsID, absPath, worktree.CreateRequest{
		Name:     name,
		Branch:   branch,
		BaseRef:  baseRef,
		Existing: existing,
	})
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Erstellen des Git-Worktrees: %v\n", err)
		return 1
	}

	shortSHA := wt.HeadSHA
	if len(shortSHA) > 7 {
		shortSHA = shortSHA[:7]
	}

	fmt.Fprintln(stdout, "Git-Worktree erstellt:")
	fmt.Fprintf(stdout, "  ID:            %s\n", wt.ID)
	fmt.Fprintf(stdout, "  Branch:        %s\n", wt.Branch)
	if shortSHA != "" {
		fmt.Fprintf(stdout, "  HEAD:          %s\n", shortSHA)
	}
	fmt.Fprintf(stdout, "  Pfad:          %s\n", wt.Path)
	return 0
}

func resolveWorktreeTarget(ctx context.Context, resolvedDataDir, repoArg string, pathSet bool, target string) (repoRoot, wtPath, branch string, err error) {
	trimmed := strings.TrimSpace(target)
	if trimmed == "" {
		return "", "", "", fmt.Errorf("Worktree-Ziel darf nicht leer sein")
	}

	expanded := expandHomePath(trimmed)
	if info, statErr := os.Stat(expanded); statErr == nil && info.IsDir() {
		absTarget, absErr := filepath.Abs(expanded)
		if absErr != nil {
			return "", "", "", fmt.Errorf("ungültiger Worktree-Pfad %q: %w", target, absErr)
		}
		absTarget = filepath.Clean(absTarget)
		if pathSet {
			absRepo, rErr := resolveExistingDir(repoArg)
			if rErr != nil {
				return "", "", "", rErr
			}
			wsID, _ := resolveWorkspaceIdentity(resolvedDataDir, absRepo)
			if resp, lErr := worktree.List(ctx, resolvedDataDir, wsID, absRepo); lErr == nil {
				for _, wt := range resp.Worktrees {
					if filepath.Clean(wt.Path) == absTarget {
						branch = wt.Branch
						break
					}
				}
			}
			return absRepo, absTarget, branch, nil
		}
		if resp, lErr := worktree.List(ctx, resolvedDataDir, "", absTarget); lErr == nil {
			var mainPath string
			for _, wt := range resp.Worktrees {
				if wt.IsMain && mainPath == "" {
					mainPath = wt.Path
				}
				if filepath.Clean(wt.Path) == absTarget {
					branch = wt.Branch
				}
			}
			if mainPath != "" {
				return mainPath, absTarget, branch, nil
			}
		}
		absRepo, rErr := resolveExistingDir(repoArg)
		if rErr != nil {
			return "", absTarget, branch, nil
		}
		return absRepo, absTarget, branch, nil
	}

	absRepo, err := resolveExistingDir(repoArg)
	if err != nil {
		return "", "", "", err
	}
	wsID, _ := resolveWorkspaceIdentity(resolvedDataDir, absRepo)
	resp, err := worktree.List(ctx, resolvedDataDir, wsID, absRepo)
	if err != nil {
		return "", "", "", err
	}

	// Prefer linked (non-main) worktrees matching ID, branch, or directory basename.
	for _, wt := range resp.Worktrees {
		if wt.IsMain {
			continue
		}
		if wt.ID == trimmed || wt.Branch == trimmed || filepath.Base(wt.Path) == trimmed {
			return absRepo, wt.Path, wt.Branch, nil
		}
	}
	for _, wt := range resp.Worktrees {
		if wt.ID == trimmed || wt.Branch == trimmed || filepath.Base(wt.Path) == trimmed {
			return absRepo, wt.Path, wt.Branch, nil
		}
	}
	return "", "", "", fmt.Errorf("Worktree %q nicht gefunden im Repository %s", trimmed, absRepo)
}

func runWorktreeDiff(args []string, stdout, stderr io.Writer, dataDir string) int {
	var target, baseRef string
	repoArg := "."
	pathSet := false
	statOnly := false
	maxBytes := 0
	asJSON := false

	var maxBytesRaw *string
	fs := newFlagSet("worktree diff", stderr)
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops worktree diff <worktree-pfad-oder-name> [--base <ref>] [--stat] [--path <repo>] [--json] [repo-pfad]")
	}
	fs.StringVar(&baseRef, "base", "", "")
	fs.StringVar(&baseRef, "b", "", "")
	fs.BoolVar(&statOnly, "stat", false, "")
	fs.Func("max-bytes", "", func(v string) error { maxBytesRaw = &v; return nil })
	fs.Func("path", "", func(v string) error { repoArg, pathSet = v, true; return nil })
	fs.BoolVar(&asJSON, "json", false, "")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		target = strings.TrimSpace(pos[0])
		pos = pos[1:]
	}
	if len(pos) > 0 && !pathSet {
		repoArg, pathSet = pos[0], true
		pos = pos[1:]
	}
	if len(pos) > 0 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[0])
		return 2
	}
	baseRef = strings.TrimSpace(baseRef)
	if maxBytesRaw != nil {
		n, err := strconv.Atoi(*maxBytesRaw)
		if err != nil || n <= 0 {
			fmt.Fprintf(stderr, "Fehler: ungültiger Wert für --max-bytes: %s\n", *maxBytesRaw)
			return 2
		}
		maxBytes = n
	}

	if target == "" {
		fmt.Fprintln(stderr, "Fehler: worktree diff benötigt einen Worktree-Pfad oder -Namen (z. B. zenit-ops worktree diff feature-auth).")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	resolvedDataDir := resolveDataDir(dataDir)
	_, wtPath, _, err := resolveWorktreeTarget(ctx, resolvedDataDir, repoArg, pathSet, target)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	var summary worktree.DiffSummary
	if baseRef != "" {
		summary, err = worktree.DiffAgainst(ctx, wtPath, baseRef, maxBytes)
	} else {
		summary, err = worktree.Diff(ctx, wtPath, maxBytes)
	}
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Erstellen des Worktree-Diffs: %v\n", err)
		return 1
	}

	if asJSON {
		return writeCLIJSON(stdout, summary)
	}

	fmt.Fprintf(stdout, "Zenit Ops Git-Worktree Diff: %s\n", summary.Path)
	fmt.Fprintln(stdout, "================================================================")
	fmt.Fprintf(stdout, "  Branch:         %s\n", fallbackDash(summary.Branch))
	if strings.TrimSpace(summary.BaseBranch) != "" {
		fmt.Fprintf(stdout, "  Basis-Branch:   %s\n", summary.BaseBranch)
	}
	fmt.Fprintf(stdout, "  Commits:        %d  |  Geänderte Dateien: %d\n", summary.CommitCount, len(summary.ChangedFiles))
	if len(summary.ChangedFiles) > 0 {
		fmt.Fprintln(stdout, "\nGeänderte Dateien:")
		for _, f := range summary.ChangedFiles {
			fmt.Fprintf(stdout, "  - %s\n", f)
		}
	}
	if strings.TrimSpace(summary.Stat) != "" {
		fmt.Fprintln(stdout, "\nStatistik:")
		fmt.Fprintln(stdout, strings.TrimRight(summary.Stat, "\n"))
	}
	if !statOnly {
		if strings.TrimSpace(summary.Diff) != "" {
			fmt.Fprintln(stdout, "\nDiff:")
			fmt.Fprintln(stdout, strings.TrimRight(summary.Diff, "\n"))
		} else {
			fmt.Fprintln(stdout, "\nKeine Änderungen gegenüber dem Basis-Branch.")
		}
	}
	if summary.Truncated {
		fmt.Fprintln(stdout, "\n(Hinweis: Diff wurde aus Größengründen gekürzt.)")
	}
	return 0
}

func runWorktreeMerge(args []string, stdout, stderr io.Writer, dataDir string) int {
	var target, strategy, commitMsg string
	repoArg := "."
	pathSet := false
	deleteAfterMerge := false
	deleteBranch := false
	forceDirty := false
	asJSON := false

	fs := newFlagSet("worktree merge", stderr)
	fs.Usage = func() {
		fmt.Fprintln(stdout, `Verwendung: zenit-ops worktree merge <branch-oder-name> [--strategy no-ff|squash|ff-only] [--delete-after-merge] [--delete-branch] [--force-dirty] [--message "..."] [--path <repo>] [--json] [repo-pfad]`)
	}
	fs.StringVar(&strategy, "strategy", "", "")
	fs.StringVar(&strategy, "s", "", "")
	fs.BoolVar(&deleteAfterMerge, "delete-after-merge", false, "")
	fs.BoolVar(&deleteBranch, "delete-branch", false, "")
	fs.BoolVar(&forceDirty, "force-dirty", false, "")
	fs.StringVar(&commitMsg, "message", "", "")
	fs.StringVar(&commitMsg, "m", "", "")
	fs.Func("path", "", func(v string) error { repoArg, pathSet = v, true; return nil })
	fs.BoolVar(&asJSON, "json", false, "")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		target = strings.TrimSpace(pos[0])
		pos = pos[1:]
	}
	if len(pos) > 0 && !pathSet {
		repoArg, pathSet = pos[0], true
		pos = pos[1:]
	}
	if len(pos) > 0 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[0])
		return 2
	}
	strategy = strings.ToLower(strings.TrimSpace(strategy))

	if target == "" {
		fmt.Fprintln(stderr, "Fehler: worktree merge benötigt einen Quell-Branch oder Worktree-Namen.")
		return 2
	}

	switch strategy {
	case "", "no-ff", "squash", "ff-only":
	default:
		fmt.Fprintf(stderr, "Fehler: ungültige Merge-Strategie %q (erlaubt: no-ff, squash, ff-only).\n", strategy)
		return 2
	}

	absRepo, err := resolveExistingDir(repoArg)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Resolve worktree ID or path to its checked-out branch name when applicable.
	sourceBranch := target
	resolvedDataDir := resolveDataDir(dataDir)
	wsID, _ := resolveWorkspaceIdentity(resolvedDataDir, absRepo)
	if resp, lErr := worktree.List(ctx, resolvedDataDir, wsID, absRepo); lErr == nil {
		matchedBranch := false
		for _, wt := range resp.Worktrees {
			if !wt.IsMain && wt.Branch == target {
				matchedBranch = true
				break
			}
		}
		if !matchedBranch {
			absCand := ""
			if expanded := expandHomePath(target); expanded != "" {
				if a, aErr := filepath.Abs(expanded); aErr == nil {
					absCand = filepath.Clean(a)
				}
			}
			for _, wt := range resp.Worktrees {
				if wt.IsMain || wt.Branch == "" {
					continue
				}
				if wt.ID == target || filepath.Base(wt.Path) == target || (absCand != "" && filepath.Clean(wt.Path) == absCand) {
					sourceBranch = wt.Branch
					break
				}
			}
		}
	}

	res, err := worktree.MergeIntoMain(ctx, absRepo, sourceBranch, worktree.MergeOptions{
		Strategy:         strategy,
		ForceDirtySource: forceDirty,
		DeleteAfterMerge: deleteAfterMerge,
		DeleteBranch:     deleteBranch,
		CommitMessage:    commitMsg,
	})
	if err != nil {
		if asJSON {
			_ = writeCLIJSON(stdout, res)
		}
		fmt.Fprintf(stderr, "Fehler beim Mergen des Worktrees: %v\n", err)
		return 1
	}

	if asJSON {
		return writeCLIJSON(stdout, res)
	}

	fmt.Fprintln(stdout, "Git-Worktree Merge abgeschlossen:")
	fmt.Fprintf(stdout, "  Quell-Branch:      %s\n", fallbackDash(res.SourceBranch))
	fmt.Fprintf(stdout, "  Ziel-Branch:       %s\n", fallbackDash(res.TargetBranch))
	fmt.Fprintf(stdout, "  Strategie:         %s\n", fallbackDash(res.Strategy))
	if strings.TrimSpace(res.CommitSHA) != "" {
		fmt.Fprintf(stdout, "  Commit:            %s\n", res.CommitSHA)
	}
	if res.WorktreeDeleted {
		fmt.Fprintln(stdout, "  Worktree entfernt: ja")
	}
	if res.BranchDeleted {
		fmt.Fprintln(stdout, "  Branch gelöscht:   ja")
	}
	if strings.TrimSpace(res.Message) != "" {
		fmt.Fprintf(stdout, "  Status:            %s\n", res.Message)
	}
	return 0
}

type worktreeRemoveOutput struct {
	Removed       bool   `json:"removed"`
	RepoPath      string `json:"repoPath"`
	WorktreePath  string `json:"worktreePath"`
	Branch        string `json:"branch,omitempty"`
	Force         bool   `json:"force"`
	BranchDeleted bool   `json:"branchDeleted"`
}

func runWorktreeRemove(args []string, stdout, stderr io.Writer, dataDir string) int {
	var target string
	repoArg := "."
	pathSet := false
	force := false
	deleteBranch := false
	asJSON := false

	fs := newFlagSet("worktree remove", stderr)
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops worktree remove <worktree-pfad-oder-name> [--force] [--delete-branch] [--path <repo>] [--json] [repo-pfad]")
	}
	fs.BoolVar(&force, "force", false, "")
	fs.BoolVar(&force, "f", false, "")
	fs.BoolVar(&deleteBranch, "delete-branch", false, "")
	fs.Func("path", "", func(v string) error { repoArg, pathSet = v, true; return nil })
	fs.BoolVar(&asJSON, "json", false, "")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 0 {
		target = strings.TrimSpace(pos[0])
		pos = pos[1:]
	}
	if len(pos) > 0 && !pathSet {
		repoArg, pathSet = pos[0], true
		pos = pos[1:]
	}
	if len(pos) > 0 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[0])
		return 2
	}

	if target == "" {
		fmt.Fprintln(stderr, "Fehler: worktree remove benötigt einen Worktree-Pfad oder -Namen.")
		return 2
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	resolvedDataDir := resolveDataDir(dataDir)
	absRepo, wtPath, branch, err := resolveWorktreeTarget(ctx, resolvedDataDir, repoArg, pathSet, target)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler: %v\n", err)
		return 1
	}

	if err := worktree.Remove(ctx, absRepo, wtPath, force, worktree.RemoveOptions{
		DeleteBranch: deleteBranch,
	}); err != nil {
		fmt.Fprintf(stderr, "Fehler beim Entfernen des Git-Worktrees: %v\n", err)
		return 1
	}

	if asJSON {
		return writeCLIJSON(stdout, worktreeRemoveOutput{
			Removed:       true,
			RepoPath:      absRepo,
			WorktreePath:  wtPath,
			Branch:        branch,
			Force:         force,
			BranchDeleted: deleteBranch && branch != "",
		})
	}

	fmt.Fprintln(stdout, "Git-Worktree entfernt:")
	fmt.Fprintf(stdout, "  Pfad:            %s\n", wtPath)
	if branch != "" {
		fmt.Fprintf(stdout, "  Branch:          %s\n", branch)
	}
	if deleteBranch && branch != "" {
		fmt.Fprintln(stdout, "  Branch gelöscht: ja")
	}
	return 0
}

func runWorktreePrune(args []string, stdout, stderr io.Writer) int {
	repoArg := "."

	fs := newFlagSet("worktree prune", stderr)
	fs.Usage = func() { fmt.Fprintln(stdout, "Verwendung: zenit-ops worktree prune [pfad]") }
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[1])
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

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	out, err := worktree.Prune(ctx, absPath)
	if err != nil {
		fmt.Fprintf(stderr, "Fehler beim Bereinigen der Git-Worktrees: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "Git-Worktree Prune abgeschlossen (%s):\n", absPath)
	if strings.TrimSpace(out) == "" {
		fmt.Fprintln(stdout, "  Keine verwaisten Worktree-Einträge gefunden.")
	} else {
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			fmt.Fprintf(stdout, "  %s\n", line)
		}
	}
	return 0
}

func runMCPProbe(args []string, stdout, stderr io.Writer) int {
	repoArg := "."
	confirmed := false
	var filterIDs []string

	fs := newFlagSet("mcp-probe", stderr)
	fs.Usage = func() {
		fmt.Fprintln(stdout, "Verwendung: zenit-ops mcp-probe [pfad] [--server <id>] [--yes]")
		fmt.Fprintln(stdout, "  --yes, -y  Befehle aus .agent/mcp.json ohne Rückfrage ausführen")
	}
	fs.BoolVar(&confirmed, "yes", false, "")
	fs.BoolVar(&confirmed, "y", false, "")
	serverFlag := func(v string) error { filterIDs = append(filterIDs, splitCommaValues(v)...); return nil }
	fs.Func("server", "", serverFlag)
	fs.Func("s", "", serverFlag)
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2
	}
	if len(pos) > 1 {
		fmt.Fprintf(stderr, "Fehler: zu viele Positionsargumente: %s\n", pos[1])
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

	exePath, err := os.Executable()
	if err != nil || strings.TrimSpace(exePath) == "" {
		exePath = "zenit-ops"
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	results, plan := mcp.ProbeWorkspaceConfigs(ctx, absPath, exePath, filterIDs, confirmed)
	if len(plan) > 0 {
		fmt.Fprintln(stdout, "Die Live-Probe würde folgende Befehle aus der Workspace-Konfiguration ausführen:")
		for _, p := range plan {
			fmt.Fprintf(stdout, "  %-18s %s\n", p.ID, strings.Join(append([]string{p.Command}, p.Args...), " "))
			if len(p.EnvKeys) > 0 {
				fmt.Fprintf(stdout, "  %-18s env: %s\n", "", strings.Join(p.EnvKeys, ", "))
			}
			fmt.Fprintf(stdout, "  %-18s Quelle: %s\n", "", p.Source)
		}
		if !stdinIsTerminal() {
			fmt.Fprintln(stderr, "Fehler: Ausführung nicht bestätigt. Mit --yes erneut starten, um die Befehle auszuführen.")
			return 1
		}
		fmt.Fprint(stdout, "Diese Befehle jetzt ausführen? [y/N] ")
		answer, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); a != "y" && a != "j" && a != "yes" && a != "ja" {
			fmt.Fprintln(stderr, "Abgebrochen, nichts ausgeführt.")
			return 1
		}
		// Fresh timeout: the prompt may have outlasted the original one.
		confirmCtx, confirmCancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer confirmCancel()
		results, _ = mcp.ProbeWorkspaceConfigs(confirmCtx, absPath, exePath, filterIDs, true)
	}

	fmt.Fprintf(stdout, "Zenit Ops MCP-Server Live-Probe: %s\n", absPath)
	fmt.Fprintln(stdout, "================================================================")

	if len(results) == 0 {
		if len(filterIDs) > 0 {
			fmt.Fprintf(stdout, "  Keine passenden MCP-Server für Filter %q gefunden.\n", strings.Join(filterIDs, ", "))
		} else {
			fmt.Fprintln(stdout, "  Keine MCP-Server zur Prüfung gefunden.")
		}
		return 1
	}

	okCount := 0
	for _, r := range results {
		if r.OK {
			okCount++
			proto := r.ProtocolVersion
			if proto == "" {
				proto = "-"
			}
			srvMeta := r.ServerName
			if r.ServerVersion != "" {
				srvMeta = fmt.Sprintf("%s v%s", srvMeta, r.ServerVersion)
			}
			if srvMeta == "" {
				srvMeta = r.Name
			}
			fmt.Fprintf(stdout, "  [OK]     %-18s %4d ms · Protokoll: %-10s · %d Tools (%s)\n",
				r.ID, r.LatencyMs, proto, r.ToolCount, srvMeta)
		} else {
			errText := r.Error
			if errText == "" {
				errText = "Handshake fehlgeschlagen"
			}
			fmt.Fprintf(stdout, "  [FEHLER] %-18s %4d ms · %s\n", r.ID, r.LatencyMs, errText)
		}
	}

	fmt.Fprintf(stdout, "\nErgebnis: %d/%d MCP-Server erreichbar.\n", okCount, len(results))
	if okCount != len(results) {
		return 1
	}
	return 0
}

func resolveWorkspaceConfigForCLI(dataDir, absPath string) config.Workspace {
	cleanRepo := filepath.Clean(absPath)
	cfgPath := filepath.Join(dataDir, "config.json")
	if _, err := os.Stat(cfgPath); err == nil {
		if cfgStore, err := config.NewStore(dataDir); err == nil {
			for _, ws := range cfgStore.ListWorkspaces() {
				if filepath.Clean(ws.Path) == cleanRepo {
					return ws
				}
			}
		}
	}
	wsID, wsName := resolveWorkspaceIdentity(dataDir, cleanRepo)
	return config.Workspace{
		ID:   wsID,
		Name: wsName,
		Path: cleanRepo,
	}
}

func collectRecommendedMCPsForCLI(ws config.Workspace) []envarch.MCPServerSpec {
	exePath, err := os.Executable()
	if err != nil || strings.TrimSpace(exePath) == "" {
		exePath = "zenit-ops"
	}
	profile := envarch.DetectWorkspace(ws, envarch.AnalyzeRequest{
		BinaryPath: exePath,
	})
	all := envarch.RecommendMCPs(profile, exePath)
	recommended := make([]envarch.MCPServerSpec, 0, len(all))
	for _, spec := range all {
		if spec.SelectedByDefault {
			recommended = append(recommended, spec)
		}
	}
	return recommended
}

func splitCommaValues(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func stdinIsTerminal() bool {
	info, err := os.Stdin.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
