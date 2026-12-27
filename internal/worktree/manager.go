package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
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
		canonDataDir, dirErr := resolveDataDir(dataDir)
		if dirErr != nil {
			return resp, dirErr
		}
		if isProtectedPath(wsID) {
			return resp, config.ErrProtectedPath
		}
		managedBase = canonicalPath(filepath.Join(canonDataDir, "worktrees", sanitizeID(wsID)))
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

	canonDataDir, err := resolveDataDir(dataDir)
	if err != nil {
		return zero, err
	}
	if isProtectedPath(wsID) {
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

	managedBase := canonicalPath(filepath.Join(canonDataDir, "worktrees", sanitizeID(wsID)))
	targetPath := filepath.Join(managedBase, slug)
	canonTarget := canonicalPath(targetPath)

	if isProtectedPath(managedBase) || isProtectedPath(targetPath) || isProtectedPath(canonTarget) {
		return zero, config.ErrProtectedPath
	}
	if !isSubpath(managedBase, targetPath) || !isSubpath(managedBase, canonTarget) {
		return zero, errors.New("ungültiger Worktree-Zielpfad außerhalb des verwalteten Verzeichnisses")
	}

	if _, statErr := os.Stat(targetPath); statErr == nil {
		return zero, fmt.Errorf("Zielverzeichnis existiert bereits: %s", targetPath)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return zero, fmt.Errorf("Zielverzeichnis konnte nicht geprüft werden: %w", statErr)
	}

	if err := os.MkdirAll(managedBase, 0o700); err != nil {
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

	canonTarget = canonicalPath(targetPath)
	listResp, err := List(ctx, canonDataDir, wsID, repoRoot)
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
	args = append(args, canonWT)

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

// --- Internal helpers ---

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
