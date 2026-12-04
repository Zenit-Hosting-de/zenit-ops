package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

const (
	// DefaultMaxDiffBytes is the default maximum byte size for unified diffs (64 KiB).
	DefaultMaxDiffBytes = 64 * 1024

	defaultGitTimeout = 30 * time.Second
	maxSlugLength     = 64
)

// List lists all Git worktrees attached to repoPath and enriches each existing
// worktree with working-tree status, ahead/behind counts, and last commit subject.
func List(ctx context.Context, dataDir, wsID, repoPath string) (ListResponse, error) {
	resp := ListResponse{
		Worktrees: []WorktreeInfo{},
	}

	repoRoot, err := resolveRepoRoot(ctx, repoPath)
	if err != nil {
		return resp, err
	}
	canonRoot := canonicalPath(repoRoot)
	resp.RepoPath = canonRoot

	var managedBase string
	if strings.TrimSpace(dataDir) != "" {
		if isProtectedDataDir(dataDir) || isProtectedPath(wsID) {
			return resp, config.ErrProtectedPath
		}
		managedBase = canonicalPath(filepath.Join(dataDir, "worktrees", sanitizeID(wsID)))
		if isProtectedPath(managedBase) {
			return resp, config.ErrProtectedPath
		}
	}

	stdout, stderr, err := runGit(ctx, repoRoot, "worktree", "list", "--porcelain")
	if err != nil {
		return resp, fmt.Errorf("git worktree list fehlgeschlagen: %w (%s)", err, combineOutput(stdout, stderr))
	}

	entries := parseWorktreePorcelain(stdout)
	for i := range entries {
		wt := &entries[i]
		canonWT := canonicalPath(wt.Path)
		wt.Path = canonWT

		if i == 0 || canonWT == canonRoot {
			wt.IsMain = true
		}
		if !wt.IsMain && managedBase != "" && isSubpath(managedBase, canonWT) {
			wt.IsManaged = true
		}

		if wt.IsMain {
			wt.ID = "main"
		} else {
			base := filepath.Base(canonWT)
			if base == "" || base == "." || base == string(filepath.Separator) {
				wt.ID = sanitizeID(wt.Branch)
			} else {
				wt.ID = base
			}
		}

		if info, statErr := os.Stat(wt.Path); statErr == nil && info.IsDir() {
			wt.UpdatedAt = info.ModTime()
			enrichWorktreeStatus(ctx, wt)
		}

		if wt.IsManaged {
			resp.Managed++
		}
		if wt.DirtyCount > 0 || wt.Untracked > 0 {
			resp.Dirty++
		}
	}

	resp.Worktrees = entries
	return resp, nil
}

// Create provisions a new isolated Git worktree under
// filepath.Join(dataDir, "worktrees", sanitizeID(wsID), slug) and returns its WorktreeInfo.
func Create(ctx context.Context, dataDir, wsID, repoPath string, req CreateRequest) (WorktreeInfo, error) {
	var zero WorktreeInfo

	if strings.TrimSpace(dataDir) == "" {
		return zero, errors.New("dataDir darf nicht leer sein")
	}
	if isProtectedDataDir(dataDir) || isProtectedPath(wsID) {
		return zero, config.ErrProtectedPath
	}

	repoRoot, err := resolveRepoRoot(ctx, repoPath)
	if err != nil {
		return zero, err
	}

	slug, err := sanitizeSlug(req.Name)
	if err != nil {
		return zero, err
	}

	branch := strings.TrimSpace(req.Branch)
	if branch == "" {
		branch = "agent/" + slug
	}
	branch, err = validateBranchName(branch)
	if err != nil {
		return zero, err
	}

	baseRef := strings.TrimSpace(req.BaseRef)
	if baseRef == "" {
		baseRef = "HEAD"
	}
	baseRef, err = validateRef(baseRef)
	if err != nil {
		return zero, err
	}

	managedBase := filepath.Join(dataDir, "worktrees", sanitizeID(wsID))
	targetPath := filepath.Join(managedBase, slug)

	if isProtectedPath(managedBase) || isProtectedPath(targetPath) {
		return zero, config.ErrProtectedPath
	}
	if !isSubpath(managedBase, targetPath) {
		return zero, errors.New("ungültiger Worktree-Zielpfad außerhalb des verwalteten Verzeichnisses")
	}

	if _, statErr := os.Stat(targetPath); statErr == nil {
		return zero, fmt.Errorf("Zielverzeichnis existiert bereits: %s", targetPath)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return zero, fmt.Errorf("Zielverzeichnis konnte nicht geprüft werden: %w", statErr)
	}

	if err := os.MkdirAll(managedBase, 0o755); err != nil {
		return zero, fmt.Errorf("Worktree-Basisverzeichnis konnte nicht erstellt werden: %w", err)
	}

	ctx, unlock := gitops.LockRepo(ctx, repoRoot)
	defer unlock()

	var args []string
	if req.Existing {
		args = []string{"worktree", "add", targetPath, branch}
	} else {
		args = []string{"worktree", "add", "-b", branch, targetPath, baseRef}
	}

	if stdout, stderr, err := runGitMutating(ctx, repoRoot, args...); err != nil {
		return zero, fmt.Errorf("git worktree add fehlgeschlagen: %w (%s)", err, combineOutput(stdout, stderr))
	}

	canonTarget := canonicalPath(targetPath)
	listResp, err := List(ctx, dataDir, wsID, repoRoot)
	if err == nil {
		for _, wt := range listResp.Worktrees {
			if canonicalPath(wt.Path) == canonTarget {
				return wt, nil
			}
		}
	}

	// Fallback if the freshly added worktree was not matched in List.
	wt := WorktreeInfo{
		ID:        slug,
		Path:      canonTarget,
		Branch:    branch,
		IsManaged: true,
	}
	if sha, _, shaErr := runGit(ctx, canonTarget, "rev-parse", "HEAD"); shaErr == nil {
		wt.HeadSHA = strings.TrimSpace(sha)
	}
	if info, statErr := os.Stat(canonTarget); statErr == nil && info.IsDir() {
		wt.UpdatedAt = info.ModTime()
		enrichWorktreeStatus(ctx, &wt)
	}
	return wt, nil
}

// Diff returns changed files, diff stat, and a bounded unified diff against the
// worktree's base branch (<baseRef>...HEAD) plus uncommitted changes and untracked file previews.
func Diff(ctx context.Context, wtPath string, maxBytes int) (DiffSummary, error) {
	return DiffAgainst(ctx, wtPath, "", maxBytes)
}

// DiffAgainst returns changed files, diff stat, and a bounded unified diff comparing
// the worktree against baseRef (auto-detected from the main worktree branch when empty),
// including both committed branch changes (<baseRef>...HEAD), uncommitted working-tree
// modifications, and synthesized unified diff previews for untracked files.
func DiffAgainst(ctx context.Context, wtPath, baseRef string, maxBytes int) (DiffSummary, error) {
	summary := DiffSummary{
		ChangedFiles: []string{},
	}

	trimmed := strings.TrimSpace(wtPath)
	if trimmed == "" {
		return summary, errors.New("Worktree-Pfad darf nicht leer sein")
	}
	if isProtectedPath(trimmed) {
		return summary, config.ErrProtectedPath
	}

	info, err := os.Stat(trimmed)
	if err != nil {
		return summary, fmt.Errorf("Worktree-Verzeichnis existiert nicht: %w", err)
	}
	if !info.IsDir() {
		return summary, fmt.Errorf("Worktree-Pfad ist kein Verzeichnis: %s", trimmed)
	}

	canonWT := canonicalPath(trimmed)
	if isProtectedPath(canonWT) {
		return summary, config.ErrProtectedPath
	}

	// Validate that wtPath is an actual Git worktree root directory.
	if _, gitStatErr := os.Stat(filepath.Join(canonWT, ".git")); gitStatErr != nil {
		return summary, fmt.Errorf("Pfad ist kein gültiges Git-Worktree-Verzeichnis: %s", canonWT)
	}

	wtStatus := gitops.WorkingStatus(ctx, canonWT)
	if !wtStatus.IsGitRepo {
		return summary, fmt.Errorf("Pfad ist kein gültiger Git-Worktree: %s", canonWT)
	}

	effectiveBase := strings.TrimSpace(baseRef)
	if effectiveBase != "" {
		validated, vErr := validateRef(effectiveBase)
		if vErr != nil {
			return summary, vErr
		}
		effectiveBase = validated
	} else {
		effectiveBase = detectWorktreeBaseBranch(ctx, canonWT, wtStatus.Branch)
	}

	if maxBytes <= 0 {
		maxBytes = DefaultMaxDiffBytes
	}

	summary.Path = canonWT
	summary.Branch = wtStatus.Branch

	seenFiles := make(map[string]struct{})
	addChangedFile := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if _, exists := seenFiles[p]; exists {
			return
		}
		seenFiles[p] = struct{}{}
		summary.ChangedFiles = append(summary.ChangedFiles, p)
	}

	mergeBase := ""
	if effectiveBase != "" {
		if mbOut, _, mbErr := runGit(ctx, canonWT, "merge-base", effectiveBase, "HEAD"); mbErr == nil {
			mergeBase = strings.TrimSpace(mbOut)
		}
	}

	var statOut, diffOut string
	if mergeBase != "" {
		summary.BaseBranch = effectiveBase
		if cntOut, _, cntErr := runGit(ctx, canonWT, "rev-list", "--count", mergeBase+"..HEAD"); cntErr == nil {
			if n, convErr := strconv.Atoi(strings.TrimSpace(cntOut)); convErr == nil && n >= 0 {
				summary.CommitCount = n
			}
		}

		// Record committed branch files (<baseRef>...HEAD) plus net working-tree diff files.
		if committedOut, _, cErr := runGit(ctx, canonWT, "diff", "--name-only", mergeBase, "HEAD", "--"); cErr == nil {
			for _, f := range splitNonEmptyLines(committedOut) {
				addChangedFile(f)
			}
		}
		if netFilesOut, _, nErr := runGit(ctx, canonWT, "diff", "--name-only", mergeBase, "--"); nErr == nil {
			for _, f := range splitNonEmptyLines(netFilesOut) {
				addChangedFile(f)
			}
		}

		// Diffing mergeBase against working tree captures committed <baseRef>...HEAD
		// PLUS all staged and unstaged uncommitted modifications without duplicate hunks.
		statOut, _, _ = runGit(ctx, canonWT, "diff", "--stat", mergeBase, "--")
		diffOut, _, _ = runGit(ctx, canonWT, "diff", mergeBase, "--")
	} else {
		var statErr error
		statOut, _, statErr = runGit(ctx, canonWT, "diff", "--stat", "HEAD", "--")
		if statErr != nil {
			// Fallback for repositories without an initial commit (unborn HEAD).
			statOut, _, _ = runGit(ctx, canonWT, "diff", "--stat", "--")
		}

		var diffErr error
		diffOut, _, diffErr = runGit(ctx, canonWT, "diff", "HEAD", "--")
		if diffErr != nil {
			diffOut, _, _ = runGit(ctx, canonWT, "diff", "--")
		}
	}

	for _, f := range wtStatus.Files {
		addChangedFile(f.Path)
	}

	// Collect untracked files and append bounded unified diff previews.
	untrackedPaths := make([]string, 0, len(wtStatus.Untracked))
	seenUntracked := make(map[string]struct{}, len(wtStatus.Untracked))
	for _, uf := range wtStatus.Untracked {
		p := strings.TrimSpace(uf.Path)
		if p != "" {
			if _, ok := seenUntracked[p]; !ok {
				seenUntracked[p] = struct{}{}
				untrackedPaths = append(untrackedPaths, p)
				addChangedFile(p)
			}
		}
	}
	for _, f := range wtStatus.Files {
		if f.Status == "?" || f.Status == "??" {
			p := strings.TrimSpace(f.Path)
			if p != "" {
				if _, ok := seenUntracked[p]; !ok {
					seenUntracked[p] = struct{}{}
					untrackedPaths = append(untrackedPaths, p)
				}
			}
		}
	}

	var statBuf strings.Builder
	if trimmedStat := strings.TrimSpace(statOut); trimmedStat != "" {
		statBuf.WriteString(trimmedStat)
	}

	var diffBuf strings.Builder
	diffBuf.WriteString(diffOut)
	truncated := len(diffOut) > maxBytes

	for _, relPath := range untrackedPaths {
		if statBuf.Len() > 0 {
			statBuf.WriteByte('\n')
		}
		fmt.Fprintf(&statBuf, " %s | (untracked)", relPath)

		if diffBuf.Len() > maxBytes {
			truncated = true
			continue
		}
		preview, pErr := gitops.FileDiff(ctx, canonWT, relPath, false)
		if pErr != nil || strings.TrimSpace(preview) == "" {
			continue
		}
		if diffBuf.Len() > 0 && !strings.HasSuffix(diffBuf.String(), "\n") {
			diffBuf.WriteByte('\n')
		}
		diffBuf.WriteString(preview)
	}

	summary.Stat = strings.TrimSpace(statBuf.String())

	combinedDiff := diffBuf.String()
	if len(combinedDiff) > maxBytes {
		summary.Diff = truncateUTF8(combinedDiff, maxBytes)
		summary.Truncated = true
	} else {
		summary.Diff = combinedDiff
		summary.Truncated = truncated
	}

	return summary, nil
}

// Remove deletes a linked Git worktree. It strictly refuses to remove the main
// worktree or any protected Claude configuration path. When RemoveOptions.DeleteBranch
// is set, it also deletes the worktree's checked-out branch (refusing to delete the main branch).
func Remove(ctx context.Context, repoPath, wtPath string, force bool, opts ...RemoveOptions) error {
	var opt RemoveOptions
	if len(opts) > 0 {
		opt = opts[0]
	}

	trimmedWT := strings.TrimSpace(wtPath)
	if trimmedWT == "" {
		return errors.New("Worktree-Pfad darf nicht leer sein")
	}
	if strings.HasPrefix(trimmedWT, "-") {
		return errors.New("ungültiger Worktree-Pfad: führendes '-' ist nicht erlaubt")
	}
	if isProtectedPath(trimmedWT) {
		return config.ErrProtectedPath
	}

	repoRoot, err := resolveRepoRoot(ctx, repoPath)
	if err != nil {
		return err
	}

	canonRoot := canonicalPath(repoRoot)
	canonWT := canonicalPath(trimmedWT)
	if isProtectedPath(canonWT) {
		return config.ErrProtectedPath
	}

	if canonWT == canonRoot {
		return errors.New("Haupt-Worktree darf nicht entfernt werden")
	}

	ctx, unlock := gitops.LockRepo(ctx, repoRoot)
	defer unlock()

	// Verify against git worktree list to catch any main worktree alias or symlink
	// and record the worktree's checked-out branch for optional deletion.
	var targetBranch, mainBranch string
	var targetDetached bool
	if stdout, _, listErr := runGit(ctx, repoRoot, "worktree", "list", "--porcelain"); listErr == nil {
		entries := parseWorktreePorcelain(stdout)
		for i, wt := range entries {
			wtCanon := canonicalPath(wt.Path)
			isMain := i == 0 || wtCanon == canonRoot
			if isMain {
				mainBranch = wt.Branch
				if wtCanon == canonWT {
					return errors.New("Haupt-Worktree darf nicht entfernt werden")
				}
			} else if wtCanon == canonWT {
				targetBranch = wt.Branch
				targetDetached = wt.IsDetached
			}
		}
	}

	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, trimmedWT)

	if stdout, stderr, err := runGitMutating(ctx, repoRoot, args...); err != nil {
		return fmt.Errorf("git worktree remove fehlgeschlagen: %w (%s)", err, combineOutput(stdout, stderr))
	}

	if opt.DeleteBranch && targetBranch != "" && !targetDetached && targetBranch != mainBranch {
		delFlag := "-d"
		if force {
			delFlag = "-D"
		}
		if stdout, stderr, bErr := runGitMutating(ctx, repoRoot, "branch", delFlag, targetBranch); bErr != nil {
			return fmt.Errorf("Worktree entfernt, aber Branch %q konnte nicht gelöscht werden: %w (%s)", targetBranch, bErr, combineOutput(stdout, stderr))
		}
	}
	return nil
}

// LockWorktree prevents a linked Git worktree from being pruned or automatically moved.
func LockWorktree(ctx context.Context, repoPath, wtPath, reason string) error {
	trimmedWT := strings.TrimSpace(wtPath)
	if trimmedWT == "" {
		return errors.New("Worktree-Pfad darf nicht leer sein")
	}
	if strings.HasPrefix(trimmedWT, "-") {
		return errors.New("ungültiger Worktree-Pfad: führendes '-' ist nicht erlaubt")
	}
	if isProtectedPath(trimmedWT) {
		return config.ErrProtectedPath
	}

	repoRoot, err := resolveRepoRoot(ctx, repoPath)
	if err != nil {
		return err
	}

	canonRoot := canonicalPath(repoRoot)
	canonWT := canonicalPath(trimmedWT)
	if isProtectedPath(canonWT) {
		return config.ErrProtectedPath
	}
	if canonWT == canonRoot {
		return errors.New("Haupt-Worktree kann nicht gesperrt werden")
	}

	ctx, unlock := gitops.LockRepo(ctx, repoRoot)
	defer unlock()

	if isMainWorktreePath(ctx, repoRoot, canonWT) {
		return errors.New("Haupt-Worktree kann nicht gesperrt werden")
	}

	args := []string{"worktree", "lock"}
	cleanReason := strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(reason, "\r", " "), "\n", " "))
	if cleanReason != "" {
		if strings.ContainsRune(cleanReason, 0) {
			return errors.New("ungültiger Sperrgrund: enthält NUL-Zeichen")
		}
		args = append(args, "--reason", cleanReason)
	}
	args = append(args, trimmedWT)

	if stdout, stderr, err := runGitMutating(ctx, repoRoot, args...); err != nil {
		return fmt.Errorf("git worktree lock fehlgeschlagen: %w (%s)", err, combineOutput(stdout, stderr))
	}
	return nil
}

// UnlockWorktree removes an existing lock on a linked Git worktree.
func UnlockWorktree(ctx context.Context, repoPath, wtPath string) error {
	trimmedWT := strings.TrimSpace(wtPath)
	if trimmedWT == "" {
		return errors.New("Worktree-Pfad darf nicht leer sein")
	}
	if strings.HasPrefix(trimmedWT, "-") {
		return errors.New("ungültiger Worktree-Pfad: führendes '-' ist nicht erlaubt")
	}
	if isProtectedPath(trimmedWT) {
		return config.ErrProtectedPath
	}

	repoRoot, err := resolveRepoRoot(ctx, repoPath)
	if err != nil {
		return err
	}

	canonRoot := canonicalPath(repoRoot)
	canonWT := canonicalPath(trimmedWT)
	if isProtectedPath(canonWT) {
		return config.ErrProtectedPath
	}
	if canonWT == canonRoot {
		return errors.New("Haupt-Worktree kann nicht entsperrt werden")
	}

	ctx, unlock := gitops.LockRepo(ctx, repoRoot)
	defer unlock()

	if isMainWorktreePath(ctx, repoRoot, canonWT) {
		return errors.New("Haupt-Worktree kann nicht entsperrt werden")
	}

	if stdout, stderr, err := runGitMutating(ctx, repoRoot, "worktree", "unlock", trimmedWT); err != nil {
		return fmt.Errorf("git worktree unlock fehlgeschlagen: %w (%s)", err, combineOutput(stdout, stderr))
	}
	return nil
}

// Prune cleans up stale administrative metadata for deleted worktrees.
func Prune(ctx context.Context, repoPath string) (string, error) {
	repoRoot, err := resolveRepoRoot(ctx, repoPath)
	if err != nil {
		return "", err
	}

	stdout, stderr, err := runGitMutating(ctx, repoRoot, "worktree", "prune", "-v")
	combined := combineOutput(stdout, stderr)
	if err != nil {
		return combined, fmt.Errorf("git worktree prune fehlgeschlagen: %w (%s)", err, combined)
	}
	return combined, nil
}

// MergeIntoMain safely merges sourceBranch into the currently checked-out main
// branch of repoPath. It refuses to run if repoPath or the source worktree has
// uncommitted changes (unless MergeOptions.ForceDirtySource is true), supports
// "no-ff" (default), "squash", and "ff-only" strategies, automatically cleans up
// on conflicts so the main repository is never left half-merged, and optionally
// removes the linked worktree and/or deletes sourceBranch after a successful merge.
func MergeIntoMain(ctx context.Context, repoPath, sourceBranch string, opts ...MergeOptions) (MergeResult, error) {
	var opt MergeOptions
	if len(opts) > 0 {
		opt = opts[0]
	}

	strategy, err := normalizeMergeStrategy(opt.Strategy)
	res := MergeResult{
		SourceBranch: strings.TrimSpace(sourceBranch),
		Strategy:     strategy,
	}
	if err != nil {
		res.Message = err.Error()
		return res, err
	}

	repoRoot, err := resolveRepoRoot(ctx, repoPath)
	if err != nil {
		res.Message = err.Error()
		return res, err
	}

	validatedSource, err := validateBranchName(sourceBranch)
	if err != nil {
		res.Message = err.Error()
		return res, err
	}
	res.SourceBranch = validatedSource

	ctx, unlock := gitops.LockRepo(ctx, repoRoot)
	defer unlock()

	targetOut, targetErrOut, err := runGit(ctx, repoRoot, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		msg := fmt.Sprintf("Aktueller Haupt-Branch konnte nicht ermittelt werden: %s", combineOutput(targetOut, targetErrOut))
		res.Message = msg
		return res, errors.New(msg)
	}
	targetBranch := strings.TrimSpace(targetOut)
	if targetBranch == "" || targetBranch == "HEAD" {
		msg := "Haupt-Repository befindet sich im Detached-HEAD-Zustand und kann nicht gemergt werden"
		res.Message = msg
		return res, errors.New(msg)
	}
	res.TargetBranch = targetBranch

	if validatedSource == targetBranch {
		msg := fmt.Sprintf("Quell-Branch %q entspricht bereits dem aktuellen Haupt-Branch %q", validatedSource, targetBranch)
		res.Message = msg
		return res, errors.New(msg)
	}

	if _, _, verifyErr := runGit(ctx, repoRoot, "rev-parse", "--verify", "refs/heads/"+validatedSource); verifyErr != nil {
		msg := fmt.Sprintf("Quell-Branch %q existiert nicht im Repository", validatedSource)
		res.Message = msg
		return res, errors.New(msg)
	}

	// Check main worktree cleanliness.
	statusOut, statusErrOut, err := runGit(ctx, repoRoot, "status", "--porcelain")
	if err != nil {
		msg := fmt.Sprintf("Status des Haupt-Repositories konnte nicht geprüft werden: %s", combineOutput(statusOut, statusErrOut))
		res.Message = msg
		return res, errors.New(msg)
	}
	if len(splitNonEmptyLines(statusOut)) > 0 {
		msg := "Haupt-Repository enthält uncommittete Änderungen — bitte zuerst committen oder stashen, bevor gemergt wird"
		res.Message = msg
		return res, errors.New(msg)
	}

	// Locate any linked worktree checked out on validatedSource and reject dirty source unless forced.
	canonRoot := canonicalPath(repoRoot)
	sourceWTPath := ""
	if wtListOut, _, wtErr := runGit(ctx, repoRoot, "worktree", "list", "--porcelain"); wtErr == nil {
		for i, wt := range parseWorktreePorcelain(wtListOut) {
			wtCanon := canonicalPath(wt.Path)
			if i == 0 || wtCanon == canonRoot {
				continue
			}
			if wt.Branch == validatedSource {
				sourceWTPath = wtCanon
				break
			}
		}
	}
	if sourceWTPath != "" && !opt.ForceDirtySource {
		if st, statErr := os.Stat(sourceWTPath); statErr == nil && st.IsDir() {
			srcStatusOut, srcStatusErrOut, sErr := runGit(ctx, sourceWTPath, "status", "--porcelain")
			if sErr != nil {
				msg := fmt.Sprintf("Status des Quell-Worktrees (%s) konnte nicht geprüft werden: %s", sourceWTPath, combineOutput(srcStatusOut, srcStatusErrOut))
				res.Message = msg
				return res, errors.New(msg)
			}
			if len(splitNonEmptyLines(srcStatusOut)) > 0 {
				msg := fmt.Sprintf("Quell-Worktree für Branch %q enthält uncommittete Änderungen — bitte zuerst committen oder ForceDirtySource aktivieren", validatedSource)
				res.Message = msg
				return res, errors.New(msg)
			}
		}
	}

	commitMsg := strings.TrimSpace(opt.CommitMessage)
	if commitMsg == "" {
		if strategy == "squash" {
			commitMsg = fmt.Sprintf("Squash merge worktree branch %s", validatedSource)
		} else {
			commitMsg = fmt.Sprintf("Merge worktree branch %s", validatedSource)
		}
	}

	var combined string
	switch strategy {
	case "no-ff":
		mergeOut, mergeErrOut, mergeErr := runGitMutating(ctx, repoRoot, "merge", "--no-ff", validatedSource, "-m", commitMsg)
		combined = combineOutput(mergeOut, mergeErrOut)
		res.Output = combined
		if mergeErr != nil {
			inProgress := false
			if _, _, mhErr := runGit(ctx, repoRoot, "rev-parse", "-q", "--verify", "MERGE_HEAD"); mhErr == nil {
				inProgress = true
			}
			_, _, _ = runGitMutating(ctx, repoRoot, "merge", "--abort")
			if inProgress || strings.Contains(strings.ToUpper(combined), "CONFLICT") {
				msg := fmt.Sprintf("Merge-Konflikt beim Zusammenführen von %q in %q — Merge wurde automatisch abgebrochen, Haupt-Repository bleibt sauber", validatedSource, targetBranch)
				res.Message = msg
				return res, fmt.Errorf("%s: %s", msg, combined)
			}
			msg := fmt.Sprintf("Merge von %q in %q fehlgeschlagen", validatedSource, targetBranch)
			res.Message = msg
			return res, fmt.Errorf("%s: %w (%s)", msg, mergeErr, combined)
		}

	case "ff-only":
		mergeOut, mergeErrOut, mergeErr := runGitMutating(ctx, repoRoot, "merge", "--ff-only", validatedSource)
		combined = combineOutput(mergeOut, mergeErrOut)
		res.Output = combined
		if mergeErr != nil {
			_, _, _ = runGitMutating(ctx, repoRoot, "merge", "--abort")
			msg := fmt.Sprintf("Fast-Forward-Merge von %q in %q nicht möglich", validatedSource, targetBranch)
			res.Message = msg
			return res, fmt.Errorf("%s: %w (%s)", msg, mergeErr, combined)
		}

	case "squash":
		mergeOut, mergeErrOut, mergeErr := runGitMutating(ctx, repoRoot, "merge", "--squash", validatedSource)
		combined = combineOutput(mergeOut, mergeErrOut)
		res.Output = combined
		if mergeErr != nil {
			_, _, _ = runGitMutating(ctx, repoRoot, "reset", "--hard", "HEAD")
			cleanupSquashMsg(ctx, repoRoot)
			if strings.Contains(strings.ToUpper(combined), "CONFLICT") {
				msg := fmt.Sprintf("Merge-Konflikt beim Squash-Merge von %q in %q — Merge wurde automatisch abgebrochen, Haupt-Repository bleibt sauber", validatedSource, targetBranch)
				res.Message = msg
				return res, fmt.Errorf("%s: %s", msg, combined)
			}
			msg := fmt.Sprintf("Squash-Merge von %q in %q fehlgeschlagen", validatedSource, targetBranch)
			res.Message = msg
			return res, fmt.Errorf("%s: %w (%s)", msg, mergeErr, combined)
		}

		// Commit squashed staged changes if any exist.
		if _, _, quietErr := runGit(ctx, repoRoot, "diff", "--cached", "--quiet"); quietErr != nil {
			cOut, cErrOut, cErr := runGitMutating(ctx, repoRoot, "commit", "-m", commitMsg)
			commitCombined := combineOutput(cOut, cErrOut)
			if commitCombined != "" {
				if res.Output != "" {
					res.Output += "\n"
				}
				res.Output += commitCombined
			}
			if cErr != nil {
				_, _, _ = runGitMutating(ctx, repoRoot, "reset", "--hard", "HEAD")
				cleanupSquashMsg(ctx, repoRoot)
				msg := fmt.Sprintf("Squash-Commit für %q fehlgeschlagen", validatedSource)
				res.Message = msg
				return res, fmt.Errorf("%s: %w (%s)", msg, cErr, commitCombined)
			}
		} else {
			cleanupSquashMsg(ctx, repoRoot)
		}
	}

	if shaOut, _, shaErr := runGit(ctx, repoRoot, "rev-parse", "HEAD"); shaErr == nil {
		res.CommitSHA = strings.TrimSpace(shaOut)
	}
	res.Merged = true

	if opt.DeleteAfterMerge && sourceWTPath != "" && sourceWTPath != canonRoot && !isProtectedPath(sourceWTPath) {
		rmArgs := []string{"worktree", "remove"}
		if opt.ForceDirtySource {
			rmArgs = append(rmArgs, "--force")
		}
		rmArgs = append(rmArgs, sourceWTPath)
		if rmOut, rmErrOut, rmErr := runGitMutating(ctx, repoRoot, rmArgs...); rmErr != nil {
			msg := fmt.Sprintf("Branch %q gemergt, aber Worktree %q konnte nicht entfernt werden: %s", validatedSource, sourceWTPath, combineOutput(rmOut, rmErrOut))
			res.Message = msg
			return res, fmt.Errorf("%s: %w", msg, rmErr)
		}
		res.WorktreeDeleted = true
	}

	if opt.DeleteBranch {
		delFlag := "-d"
		if strategy == "squash" {
			delFlag = "-D"
		}
		if bOut, bErrOut, bErr := runGitMutating(ctx, repoRoot, "branch", delFlag, validatedSource); bErr != nil {
			msg := fmt.Sprintf("Branch %q gemergt, aber Branch konnte nicht gelöscht werden: %s", validatedSource, combineOutput(bOut, bErrOut))
			res.Message = msg
			return res, fmt.Errorf("%s: %w", msg, bErr)
		}
		res.BranchDeleted = true
	}

	res.Message = fmt.Sprintf("Branch %q erfolgreich in %q gemergt", validatedSource, targetBranch)
	return res, nil
}

// --- Internal helpers ---

func resolveRepoRoot(ctx context.Context, repoPath string) (string, error) {
	trimmed := strings.TrimSpace(repoPath)
	if trimmed == "" {
		return "", errors.New("Repository-Pfad darf nicht leer sein")
	}
	if strings.HasPrefix(trimmed, "-") {
		return "", errors.New("ungültiger Repository-Pfad: führendes '-' ist nicht erlaubt")
	}
	if isProtectedPath(trimmed) {
		return "", config.ErrProtectedPath
	}

	info, err := os.Stat(trimmed)
	if err != nil {
		return "", fmt.Errorf("Repository-Pfad existiert nicht: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("Repository-Pfad ist kein Verzeichnis: %s", trimmed)
	}

	canon := canonicalPath(trimmed)
	if isProtectedPath(canon) {
		return "", config.ErrProtectedPath
	}

	stdout, stderr, err := runGit(ctx, canon, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("kein gültiges Git-Repository (%s): %w (%s)", canon, err, combineOutput(stdout, stderr))
	}
	root := strings.TrimSpace(stdout)
	if root == "" {
		return "", fmt.Errorf("Git-Repository-Wurzelverzeichnis konnte nicht ermittelt werden: %s", canon)
	}
	if isProtectedPath(root) {
		return "", config.ErrProtectedPath
	}
	return root, nil
}

func runGit(ctx context.Context, dir string, args ...string) (string, string, error) {
	res, err := gitops.RunGit(ctx, gitops.RunOptions{
		Dir:     dir,
		Timeout: defaultGitTimeout,
	}, args...)
	return res.Stdout, res.Stderr, err
}

func runGitMutating(ctx context.Context, dir string, args ...string) (string, string, error) {
	res, err := gitops.RunGit(ctx, gitops.RunOptions{
		Dir:      dir,
		Timeout:  defaultGitTimeout,
		Mutating: true,
	}, args...)
	return res.Stdout, res.Stderr, err
}

func combineOutput(stdout, stderr string) string {
	out := strings.TrimSpace(stdout)
	errOut := strings.TrimSpace(stderr)
	if out == "" {
		return errOut
	}
	if errOut == "" {
		return out
	}
	return out + "\n" + errOut
}

func parseWorktreePorcelain(raw string) []WorktreeInfo {
	result := []WorktreeInfo{}
	var current *WorktreeInfo

	flush := func() {
		if current != nil && strings.TrimSpace(current.Path) != "" {
			result = append(result, *current)
		}
		current = nil
	}

	for _, rawLine := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, "worktree ") {
			flush()
			current = &WorktreeInfo{
				Path: strings.TrimSpace(strings.TrimPrefix(line, "worktree ")),
			}
			continue
		}
		if current == nil {
			continue
		}
		switch {
		case strings.HasPrefix(line, "HEAD "):
			current.HeadSHA = strings.TrimSpace(strings.TrimPrefix(line, "HEAD "))
		case strings.HasPrefix(line, "branch "):
			ref := strings.TrimSpace(strings.TrimPrefix(line, "branch "))
			current.Branch = strings.TrimPrefix(ref, "refs/heads/")
		case line == "detached":
			current.IsDetached = true
		case line == "locked" || strings.HasPrefix(line, "locked "):
			current.Locked = true
		case line == "prunable" || strings.HasPrefix(line, "prunable "):
			current.Prunable = true
		}
	}
	flush()

	return result
}

func enrichWorktreeStatus(ctx context.Context, wt *WorktreeInfo) {
	st := gitops.WorkingStatus(ctx, wt.Path)
	if !st.IsGitRepo {
		return
	}
	wt.Untracked = len(st.Untracked)
	wt.DirtyCount = len(st.Files)
	wt.Ahead = st.Ahead
	wt.Behind = st.Behind
	wt.LastCommitMsg = st.LastCommitSubj
}

func splitNonEmptyLines(s string) []string {
	normalized := strings.ReplaceAll(s, "\r\n", "\n")
	trimmed := strings.TrimRight(normalized, "\n")
	if trimmed == "" {
		return nil
	}
	rawLines := strings.Split(trimmed, "\n")
	out := make([]string, 0, len(rawLines))
	for _, line := range rawLines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		out = append(out, line)
	}
	return out
}

func sanitizeID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "global"
	}
	var sb strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	out := strings.TrimLeft(sb.String(), "-.")
	if out == "" || isProtectedPath(out) {
		return "global"
	}
	return out
}

func sanitizeSlug(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("Worktree-Name darf nicht leer sein")
	}
	if isProtectedPath(trimmed) {
		return "", config.ErrProtectedPath
	}
	if strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, ".") {
		return "", fmt.Errorf("ungültiger Worktree-Name %q: darf nicht mit '-' oder '.' beginnen", raw)
	}
	if strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, "/\\") {
		return "", fmt.Errorf("ungültiger Worktree-Name %q: Pfadsegmente und '..' sind nicht erlaubt", raw)
	}
	if hasShellMeta(trimmed) {
		return "", fmt.Errorf("ungültiger Worktree-Name %q: enthält unerlaubte Zeichen", raw)
	}

	lower := strings.ToLower(trimmed)
	var sb strings.Builder
	lastDash := false
	for _, r := range lower {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			sb.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || r == ' ' || r == '.':
			if !lastDash && sb.Len() > 0 {
				sb.WriteByte('-')
				lastDash = true
			}
		default:
			return "", fmt.Errorf("ungültiger Worktree-Name %q: Zeichen %q ist nicht erlaubt", raw, r)
		}
		if sb.Len() >= maxSlugLength {
			break
		}
	}

	slug := strings.Trim(sb.String(), "-")
	if slug == "" {
		return "", fmt.Errorf("ungültiger Worktree-Name %q: ergibt keinen gültigen Slug", raw)
	}
	if isProtectedPath(slug) {
		return "", config.ErrProtectedPath
	}
	return slug, nil
}

func detectWorktreeBaseBranch(ctx context.Context, canonWT, currentBranch string) string {
	stdout, _, err := runGit(ctx, canonWT, "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	entries := parseWorktreePorcelain(stdout)
	if len(entries) == 0 {
		return ""
	}
	mainWT := entries[0]
	mainCanon := canonicalPath(mainWT.Path)
	if mainCanon == canonWT {
		return ""
	}
	mainBranch := strings.TrimSpace(mainWT.Branch)
	if mainBranch == "" || mainBranch == strings.TrimSpace(currentBranch) {
		return ""
	}
	return mainBranch
}

func isMainWorktreePath(ctx context.Context, repoRoot, canonWT string) bool {
	canonRoot := canonicalPath(repoRoot)
	if canonWT == canonRoot {
		return true
	}
	if stdout, _, err := runGit(ctx, repoRoot, "worktree", "list", "--porcelain"); err == nil {
		for i, wt := range parseWorktreePorcelain(stdout) {
			wtCanon := canonicalPath(wt.Path)
			if (i == 0 || wtCanon == canonRoot) && wtCanon == canonWT {
				return true
			}
		}
	}
	return false
}

func normalizeMergeStrategy(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "no-ff", "merge":
		return "no-ff", nil
	case "squash":
		return "squash", nil
	case "ff-only", "ff":
		return "ff-only", nil
	default:
		return "", fmt.Errorf("nicht unterstützte Merge-Strategie %q (erwartet: no-ff, squash oder ff-only)", raw)
	}
}

func cleanupSquashMsg(ctx context.Context, repoRoot string) {
	if pOut, _, err := runGit(ctx, repoRoot, "rev-parse", "--git-path", "SQUASH_MSG"); err == nil {
		p := strings.TrimSpace(pOut)
		if p != "" {
			if !filepath.IsAbs(p) {
				p = filepath.Join(repoRoot, p)
			}
			_ = os.Remove(p)
		}
	}
}

func validateBranchName(branch string) (string, error) {
	validated, err := validateGitRef(branch, "Branch-Name")
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(validated, "~^") {
		return "", fmt.Errorf("ungültiger Branch-Name %q: '~' und '^' sind in Branch-Namen nicht erlaubt", branch)
	}
	return validated, nil
}

func validateRef(ref string) (string, error) {
	return validateGitRef(ref, "Git-Ref")
}

func validateGitRef(ref, label string) (string, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return "", fmt.Errorf("%s darf nicht leer sein", label)
	}
	if isProtectedPath(trimmed) {
		return "", config.ErrProtectedPath
	}
	if strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, ".") ||
		strings.HasPrefix(trimmed, "~") || strings.HasPrefix(trimmed, "^") {
		return "", fmt.Errorf("ungültiger %s %q: darf nicht mit '-', '/', '.', '~' oder '^' beginnen", label, ref)
	}
	if strings.HasSuffix(trimmed, "/") || strings.HasSuffix(trimmed, ".") || strings.HasSuffix(strings.ToLower(trimmed), ".lock") {
		return "", fmt.Errorf("ungültiger %s %q: ungültige Endung", label, ref)
	}
	if strings.Contains(trimmed, "..") || strings.Contains(trimmed, "//") || strings.Contains(trimmed, "/.") || strings.Contains(trimmed, "@{") {
		return "", fmt.Errorf("ungültiger %s %q: enthält unerlaubte Sequenz", label, ref)
	}
	if hasRefShellMeta(trimmed) {
		return "", fmt.Errorf("ungültiger %s %q: enthält unerlaubte Zeichen", label, ref)
	}

	for _, r := range trimmed {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == '/' || r == '-' || r == '~' || r == '^') {
			return "", fmt.Errorf("ungültiger %s %q: Zeichen %q ist nicht erlaubt", label, ref, r)
		}
	}

	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") || isProtectedPath(seg) {
			return "", fmt.Errorf("ungültiger %s %q: ungültiges Pfadsegment %q", label, ref, seg)
		}
	}

	return trimmed, nil
}

func hasRefShellMeta(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
		switch r {
		case ';', '&', '|', '`', '$', '(', ')', '<', '>', '\\', '"', '\'', '*', '?', '[', ']', '{', '}', '!', ':':
			return true
		}
	}
	return false
}

func hasShellMeta(s string) bool {
	if hasRefShellMeta(s) {
		return true
	}
	return strings.ContainsAny(s, "~^")
}

// isProtectedDataDir allows Zenit Ops's own ~/.zenit-ops data directory while still
// rejecting .git, .ssh, .env, or secret files passed as dataDir.
func isProtectedDataDir(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	slash := filepath.ToSlash(filepath.Clean(trimmed))
	if strings.EqualFold(filepath.Base(slash), ".zenit-ops") {
		parent := filepath.Dir(slash)
		if parent == "." || parent == "/" || parent == slash {
			return false
		}
		return isProtectedPath(parent)
	}
	return isProtectedPath(trimmed)
}

func isProtectedPath(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	slash := filepath.ToSlash(filepath.Clean(trimmed))
	// Managed worktrees live under <dataDir>/worktrees/<wsID>/<slug> where <dataDir> is
	// typically ~/.zenit-ops. Strip the trusted .zenit-ops/worktrees/ prefix so the
	// directory itself is allowed while any .git/.env/.ssh/secret subpath inside remains blocked.
	const marker = "/.zenit-ops/worktrees/"
	lower := strings.ToLower(slash)
	if idx := strings.Index(lower, marker); idx >= 0 {
		prefix := slash[:idx]
		rest := slash[idx+len(marker):]
		if prefix != "" && config.IsProtectedPath(prefix) {
			return true
		}
		if rest == "" {
			return false
		}
		return isProtectedPath(rest)
	}
	if strings.HasSuffix(lower, "/.zenit-ops/worktrees") {
		prefix := slash[:len(slash)-len("/.zenit-ops/worktrees")]
		return prefix != "" && config.IsProtectedPath(prefix)
	}
	if config.IsProtectedPath(trimmed) {
		return true
	}
	if config.IsProtectedPath(slash + "/") {
		return true
	}
	if base := filepath.Base(slash); base != "" && base != "." && base != "/" {
		if config.IsProtectedPath(base) {
			return true
		}
	}
	return false
}

// canonicalPath resolves symlinks on p or on its deepest existing ancestor so
// comparisons remain consistent even before target directories are created.
func canonicalPath(p string) string {
	abs, err := filepath.Abs(strings.TrimSpace(p))
	if err != nil {
		return filepath.Clean(p)
	}
	if realPath, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(realPath)
	}

	// Walk up until we find an existing ancestor, resolve symlinks there, and re-join.
	var suffix []string
	cur := abs
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs)
		}
		suffix = append([]string{filepath.Base(cur)}, suffix...)
		cur = parent
		if realParent, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{realParent}, suffix...)
			return filepath.Clean(filepath.Join(parts...))
		}
	}
}

func isSubpath(base, target string) bool {
	canonBase := canonicalPath(base)
	canonTarget := canonicalPath(target)
	rel, err := filepath.Rel(canonBase, canonTarget)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func truncateUTF8(s string, maxBytes int) string {
	return gitops.TruncateUTF8(s, maxBytes)
}
