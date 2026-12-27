package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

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
	if strings.TrimSpace(repoRoot) == "" || isProtectedPath(repoRoot) || isProtectedPath(canonicalPath(repoRoot)) {
		return
	}
	gitDirOut, _, gdErr := runGit(ctx, repoRoot, "rev-parse", "--git-dir")
	if gdErr != nil {
		return
	}
	pOut, _, err := runGit(ctx, repoRoot, "rev-parse", "--git-path", "SQUASH_MSG")
	if err != nil {
		return
	}
	target, ok := squashMsgRemovalPath(repoRoot, gitDirOut, pOut)
	if !ok {
		return
	}
	_ = os.Remove(target)
}

func squashMsgRemovalPath(repoRoot, gitDirRaw, squashPathRaw string) (string, bool) {
	if strings.TrimSpace(repoRoot) == "" {
		return "", false
	}
	canonRepo := canonicalPath(repoRoot)
	if isProtectedPath(repoRoot) || isProtectedPath(canonRepo) {
		return "", false
	}

	gitDir := strings.TrimSpace(gitDirRaw)
	if gitDir == "" {
		return "", false
	}
	if !filepath.IsAbs(gitDir) {
		gitDir = filepath.Join(canonRepo, gitDir)
	}
	canonGitDir := canonicalPath(gitDir)
	if canonGitDir == canonRepo || isProtectedGitDir(canonGitDir) {
		return "", false
	}

	p := strings.TrimSpace(squashPathRaw)
	if p == "" {
		return "", false
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(canonRepo, p)
	}
	absP, err := filepath.Abs(p)
	if err != nil {
		return "", false
	}
	info, err := os.Lstat(absP)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}

	canonP := canonicalPath(absP)
	if !isSubpath(canonGitDir, canonP) {
		return "", false
	}
	rel, err := filepath.Rel(canonGitDir, canonP)
	if err != nil || rel != "SQUASH_MSG" || isProtectedPath(rel) {
		return "", false
	}
	if filepath.Base(absP) != "SQUASH_MSG" || isProtectedPath(filepath.Base(absP)) {
		return "", false
	}
	return canonP, true
}

func isProtectedGitDir(gitDir string) bool {
	slash := filepath.ToSlash(filepath.Clean(gitDir))
	lower := strings.ToLower(slash)
	switch {
	case strings.HasSuffix(lower, "/.git"):
		prefix := slash[:len(slash)-len("/.git")]
		if prefix == "" {
			return true
		}
		return isProtectedPath(prefix)
	case strings.Contains(lower, "/.git/worktrees/"):
		idx := strings.Index(lower, "/.git/worktrees/")
		prefix := slash[:idx]
		rest := slash[idx+len("/.git/worktrees/"):]
		if prefix == "" || rest == "" {
			return true
		}
		return isProtectedPath(prefix) || isProtectedPath(rest)
	default:
		return isProtectedPath(slash)
	}
}
