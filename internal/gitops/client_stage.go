package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
)

// StageFiles stages all changes (when all is true) or the validated subset of relative paths.
func StageFiles(ctx context.Context, repoPath string, paths []string, all bool) (ActionResult, error) {
	if strings.TrimSpace(repoPath) == "" {
		err := errors.New("repository path is required")
		return ActionResult{Action: "stage", Success: false, Output: err.Error()}, err
	}
	if all {
		out, err := runGitMutating(ctx, repoPath, "add", "-A")
		if err != nil {
			return ActionResult{Action: "stage", Success: false, Output: out}, err
		}
		return ActionResult{Action: "stage", Success: true, Output: strings.TrimSpace(out)}, nil
	}
	if len(paths) == 0 {
		err := errors.New("no file paths provided to stage")
		return ActionResult{Action: "stage", Success: false, Output: err.Error()}, err
	}

	cleanPaths := make([]string, 0, len(paths))
	for _, p := range paths {
		rel, err := chgValidateRelPath(repoPath, p)
		if err != nil {
			return ActionResult{Action: "stage", Success: false, Output: err.Error()}, err
		}
		cleanPaths = append(cleanPaths, rel)
	}

	args := append([]string{"add", "--"}, cleanPaths...)
	out, err := runGitMutating(ctx, repoPath, args...)
	if err != nil {
		return ActionResult{Action: "stage", Success: false, Output: out}, err
	}
	return ActionResult{Action: "stage", Success: true, Output: strings.TrimSpace(out)}, nil
}

// UnstageFiles removes staged changes from the index, supporting both normal repos
// (git reset HEAD) and unborn HEAD repositories (git rm --cached -r).
func UnstageFiles(ctx context.Context, repoPath string, paths []string, all bool) (ActionResult, error) {
	if strings.TrimSpace(repoPath) == "" {
		err := errors.New("repository path is required")
		return ActionResult{Action: "unstage", Success: false, Output: err.Error()}, err
	}

	var cleanPaths []string
	if !all {
		if len(paths) == 0 {
			err := errors.New("no file paths provided to unstage")
			return ActionResult{Action: "unstage", Success: false, Output: err.Error()}, err
		}
		cleanPaths = make([]string, 0, len(paths))
		for _, p := range paths {
			rel, err := chgValidateRelPath(repoPath, p)
			if err != nil {
				return ActionResult{Action: "unstage", Success: false, Output: err.Error()}, err
			}
			cleanPaths = append(cleanPaths, rel)
		}
	}

	ctx, unlock := LockRepo(ctx, repoPath)
	defer unlock()

	if chgHasHead(ctx, repoPath) {
		var args []string
		if all {
			args = []string{"reset", "HEAD"}
		} else {
			args = append([]string{"reset", "HEAD", "--"}, cleanPaths...)
		}
		out, err := runGitMutating(ctx, repoPath, args...)
		if err != nil {
			return ActionResult{Action: "unstage", Success: false, Output: out}, err
		}
		return ActionResult{Action: "unstage", Success: true, Output: strings.TrimSpace(out)}, nil
	}

	// Unborn HEAD fallback: remove from index without deleting working-tree files.
	var args []string
	if all {
		args = []string{"rm", "--cached", "-r", "--ignore-unmatch", "--", "."}
	} else {
		args = append([]string{"rm", "--cached", "-r", "--ignore-unmatch", "--"}, cleanPaths...)
	}
	out, err := runGitMutating(ctx, repoPath, args...)
	if err != nil {
		return ActionResult{Action: "unstage", Success: false, Output: out}, err
	}
	return ActionResult{Action: "unstage", Success: true, Output: strings.TrimSpace(out)}, nil
}

// DiscardFiles reverts tracked worktree modifications, discards newly staged and conflicted files,
// and safely removes untracked files.
// When paths is empty, tracked/staged/conflicted changes are discarded and untracked files are cleaned only if includeUntracked is true.
// When paths are explicitly listed, each path is handled according to whether it is conflicted, newly staged, tracked, or untracked.
func DiscardFiles(ctx context.Context, repoPath string, paths []string, includeUntracked bool) (ActionResult, error) {
	if strings.TrimSpace(repoPath) == "" {
		err := errors.New("repository path is required")
		return ActionResult{Action: "discard", Success: false, Output: err.Error()}, err
	}

	ctx, unlock := LockRepo(ctx, repoPath)
	defer unlock()

	var outputs []string
	if len(paths) == 0 {
		if chgHasHead(ctx, repoPath) {
			// Remove newly staged (added in index, absent from HEAD) and conflicted paths absent from HEAD.
			toRemove := chgCollectIndexOnlyPaths(ctx, repoPath)
			if len(toRemove) > 0 {
				rmArgs := append([]string{"rm", "-f", "--ignore-unmatch", "--"}, toRemove...)
				out, err := runGitMutating(ctx, repoPath, rmArgs...)
				if err != nil {
					return ActionResult{Action: "discard", Success: false, Output: out}, err
				}
				if trimmed := strings.TrimSpace(out); trimmed != "" {
					outputs = append(outputs, trimmed)
				}
			}
			// Restore all HEAD-tracked and conflicted files cleanly without deleting MERGE_HEAD.
			out, err := runGitMutating(ctx, repoPath, "checkout", "-f", "HEAD", "--", ".")
			if err != nil {
				return ActionResult{Action: "discard", Success: false, Output: out}, err
			}
			if trimmed := strings.TrimSpace(out); trimmed != "" {
				outputs = append(outputs, trimmed)
			}
		} else if chgHasIndexedFiles(ctx, repoPath) {
			// Unborn HEAD: unstage all indexed files and remove them from the working tree.
			indexedRaw, _ := runGit(ctx, repoPath, "ls-files", "-z")
			if out, err := runGitMutating(ctx, repoPath, "rm", "--cached", "-r", "-f", "--ignore-unmatch", "--", "."); err != nil {
				return ActionResult{Action: "discard", Success: false, Output: out}, err
			}
			for _, rel := range strings.Split(indexedRaw, "\x00") {
				if rel == "" {
					continue
				}
				if _, absPath, pErr := chgSafeAbsPath(repoPath, rel); pErr == nil {
					_ = chgRemovePath(absPath)
					outputs = append(outputs, "removed "+rel)
				}
			}
		}
		if includeUntracked {
			out, err := runGitMutating(ctx, repoPath, "clean", "-fd")
			if err != nil {
				return ActionResult{Action: "discard", Success: false, Output: out}, err
			}
			if trimmed := strings.TrimSpace(out); trimmed != "" {
				outputs = append(outputs, trimmed)
			}
		}
		return ActionResult{Action: "discard", Success: true, Output: strings.Join(outputs, "\n")}, nil
	}

	type chgDiscardTarget struct {
		rel string
		abs string
	}
	targets := make([]chgDiscardTarget, 0, len(paths))
	for _, p := range paths {
		rel, absPath, err := chgSafeAbsPath(repoPath, p)
		if err != nil {
			return ActionResult{Action: "discard", Success: false, Output: err.Error()}, err
		}
		targets = append(targets, chgDiscardTarget{rel: rel, abs: absPath})
	}

	for _, t := range targets {
		if chgIsConflicted(ctx, repoPath, t.rel) {
			if chgInHead(ctx, repoPath, t.rel) {
				out, err := runGitMutating(ctx, repoPath, "checkout", "-f", "HEAD", "--", t.rel)
				if err != nil {
					return ActionResult{Action: "discard", Success: false, Output: out}, err
				}
				if trimmed := strings.TrimSpace(out); trimmed != "" {
					outputs = append(outputs, trimmed)
				}
			} else {
				out, err := runGitMutating(ctx, repoPath, "rm", "-f", "--ignore-unmatch", "--", t.rel)
				if err != nil {
					return ActionResult{Action: "discard", Success: false, Output: out}, err
				}
				_ = chgRemovePath(t.abs)
				if trimmed := strings.TrimSpace(out); trimmed != "" {
					outputs = append(outputs, trimmed)
				} else {
					outputs = append(outputs, "removed "+t.rel)
				}
			}
			continue
		}

		if chgIsTracked(ctx, repoPath, t.rel) {
			if !chgInHead(ctx, repoPath, t.rel) {
				// Newly staged file (in index but absent from HEAD / unborn HEAD): unstage and remove from disk.
				out, err := runGitMutating(ctx, repoPath, "rm", "--cached", "-f", "--ignore-unmatch", "--", t.rel)
				if err != nil {
					return ActionResult{Action: "discard", Success: false, Output: out}, err
				}
				if rmErr := chgRemovePath(t.abs); rmErr != nil && !os.IsNotExist(rmErr) {
					return ActionResult{Action: "discard", Success: false, Output: rmErr.Error()}, fmt.Errorf("remove newly staged %q: %w", t.rel, rmErr)
				}
				if trimmed := strings.TrimSpace(out); trimmed != "" {
					outputs = append(outputs, trimmed)
				} else {
					outputs = append(outputs, "removed "+t.rel)
				}
				continue
			}

			// File exists in HEAD: discard unstaged diff if present, otherwise discard staged diff against HEAD.
			args := []string{"checkout", "--", t.rel}
			if _, diffErr := runGit(ctx, repoPath, "diff", "--quiet", "--", t.rel); diffErr == nil {
				args = []string{"checkout", "HEAD", "--", t.rel}
			}
			out, err := runGitMutating(ctx, repoPath, args...)
			if err != nil {
				return ActionResult{Action: "discard", Success: false, Output: out}, err
			}
			if trimmed := strings.TrimSpace(out); trimmed != "" {
				outputs = append(outputs, trimmed)
			}
			continue
		}

		// Untracked file/directory listed explicitly: remove safely inside repoPath.
		if err := chgRemovePath(t.abs); err != nil {
			return ActionResult{Action: "discard", Success: false, Output: err.Error()}, fmt.Errorf("discard untracked %q: %w", t.rel, err)
		}
		outputs = append(outputs, "removed "+t.rel)
	}

	return ActionResult{Action: "discard", Success: true, Output: strings.Join(outputs, "\n")}, nil
}

// ApplyPatchToIndex stages (reverse=false) or unstages (reverse=true) a unified diff hunk
// directly against the Git index using `git apply --cached --unidiff-zero` via stdin.
func ApplyPatchToIndex(ctx context.Context, dir, patch string, reverse bool) error {
	cleanDir := strings.TrimSpace(dir)
	if cleanDir == "" {
		return errors.New("repository path is required")
	}
	normalized, err := chgNormalizePatch(patch)
	if err != nil {
		return err
	}

	args := []string{"apply", "--cached", "--unidiff-zero"}
	if reverse {
		args = append(args, "--reverse")
	}

	_, err = RunGit(ctx, RunOptions{
		Dir:      cleanDir,
		Timeout:  DefaultGitTimeout,
		Stdin:    strings.NewReader(normalized),
		Mutating: true,
	}, args...)
	return err
}

// DiscardPatch reverts a unified diff hunk directly from the working tree
// using `git apply --reverse --unidiff-zero` via stdin.
func DiscardPatch(ctx context.Context, dir, patch string) error {
	cleanDir := strings.TrimSpace(dir)
	if cleanDir == "" {
		return errors.New("repository path is required")
	}
	normalized, err := chgNormalizePatch(patch)
	if err != nil {
		return err
	}

	_, err = RunGit(ctx, RunOptions{
		Dir:      cleanDir,
		Timeout:  DefaultGitTimeout,
		Stdin:    strings.NewReader(normalized),
		Mutating: true,
	}, "apply", "--reverse", "--unidiff-zero")
	return err
}

// --- Unexported helpers (all strictly prefixed with `chg`) ---

func chgNormalizePatch(patch string) (string, error) {
	if strings.TrimSpace(patch) == "" {
		return "", errors.New("patch content is required")
	}
	if strings.ContainsRune(patch, 0) {
		return "", errors.New("patch content contains NUL byte")
	}
	if !strings.HasSuffix(patch, "\n") {
		patch += "\n"
	}
	return patch, nil
}

func chgRemovePath(absPath string) error {
	info, err := os.Lstat(absPath)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return os.Remove(absPath)
	}
	return os.RemoveAll(absPath)
}

func chgCollectIndexOnlyPaths(ctx context.Context, repoPath string) []string {
	seen := make(map[string]struct{})
	var out []string
	addUnique := func(rel string) {
		if rel == "" {
			return
		}
		if _, ok := seen[rel]; ok {
			return
		}
		seen[rel] = struct{}{}
		out = append(out, rel)
	}

	if addedRaw, err := runGit(ctx, repoPath, "diff", "--cached", "--name-only", "--diff-filter=A", "-z"); err == nil && addedRaw != "" {
		for _, p := range strings.Split(addedRaw, "\x00") {
			if p != "" {
				addUnique(p)
			}
		}
	}

	// Also catch unmerged paths that do not exist in HEAD (e.g., AA/UA conflicts).
	if unmergedRaw, err := runGit(ctx, repoPath, "ls-files", "-u", "-z"); err == nil && unmergedRaw != "" {
		for _, rec := range strings.Split(unmergedRaw, "\x00") {
			if rec == "" {
				continue
			}
			if _, rel, ok := strings.Cut(rec, "\t"); ok && rel != "" {
				if !chgInHead(ctx, repoPath, rel) {
					addUnique(rel)
				}
			}
		}
	}

	return out
}
