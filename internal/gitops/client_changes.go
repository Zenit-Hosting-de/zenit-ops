package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

const chgMaxUntrackedDiffBytes = 64 * 1024

// WorkingStatus inspects the live working tree, index, branch, upstream divergence,
// last commit subject, and any in-progress git operation for repoPath using a single
// porcelain v2 NUL-delimited git status invocation.
func WorkingStatus(ctx context.Context, repoPath string) WorkingTreeStatus {
	st := WorkingTreeStatus{
		RepoPath:   strings.TrimSpace(repoPath),
		Staged:     []FileChange{},
		Unstaged:   []FileChange{},
		Untracked:  []FileChange{},
		Conflicted: []FileChange{},
		Files:      []FileChange{},
	}
	if st.RepoPath == "" {
		return st
	}
	st.RepoPath = filepath.Clean(st.RepoPath)

	info, err := os.Stat(st.RepoPath)
	if err != nil || !info.IsDir() {
		return st
	}

	statusOut, err := runGit(ctx, st.RepoPath, "status", "--porcelain=v2", "--branch", "-uall", "-z")
	if err != nil {
		return st
	}
	st.IsGitRepo = true

	parsed := parsePorcelainV2Z(statusOut)
	st.Branch = parsed.Branch
	st.HeadSHA = parsed.HeadShort
	st.Upstream = parsed.Upstream
	st.Ahead = parsed.Ahead
	st.Behind = parsed.Behind
	st.Staged = parsed.Staged
	st.Unstaged = parsed.Unstaged
	st.Untracked = parsed.Untracked
	st.Conflicted = parsed.Conflicted
	st.Files = parsed.Files

	// Last commit subject (skip on unborn HEAD)
	if !parsed.Unborn {
		if subjOut, lErr := runGit(ctx, st.RepoPath, "log", "-1", "--pretty=%s"); lErr == nil {
			st.LastCommitSubj = strings.TrimSpace(subjOut)
		}
	}

	// In-progress operation (merge, rebase, cherry-pick, revert)
	st.InProgressOp = chgDetectInProgressOp(ctx, st.RepoPath)

	st.Clean = len(st.Files) == 0
	return st
}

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

// FileDiff returns the unified diff for a single file (staged or unstaged).
// For untracked files when staged is false, it synthesizes a unified diff preview capped at 64KB.
func FileDiff(ctx context.Context, repoPath, filePath string, staged bool) (string, error) {
	cleanRel, absPath, err := chgSafeAbsPath(repoPath, filePath)
	if err != nil {
		return "", err
	}

	if staged {
		out, err := runGit(ctx, repoPath, "diff", "--cached", "--", cleanRel)
		if err != nil {
			return "", err
		}
		return out, nil
	}

	out, err := runGit(ctx, repoPath, "diff", "--", cleanRel)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(out) != "" {
		return out, nil
	}

	// If tracked, empty diff means no unstaged changes.
	if chgIsTracked(ctx, repoPath, cleanRel) {
		return "", nil
	}

	// Untracked file inside repoPath: synthesize a unified diff preview.
	return chgSynthesizeUntrackedDiff(cleanRel, absPath)
}

// Commit creates or amends a git commit with the given request parameters.
func Commit(ctx context.Context, repoPath string, req CommitRequest) (CommitResult, error) {
	if strings.TrimSpace(repoPath) == "" {
		err := errors.New("repository path is required")
		return CommitResult{OK: false, Error: err.Error()}, err
	}

	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		err := errors.New("commit message is required")
		return CommitResult{OK: false, Error: err.Error()}, err
	}

	ctx, unlock := LockRepo(ctx, repoPath)
	defer unlock()

	if req.StageAll {
		if out, err := runGitMutating(ctx, repoPath, "add", "-A"); err != nil {
			return CommitResult{OK: false, Output: out, Error: err.Error()}, err
		}
	}

	args := []string{"commit"}
	if req.Amend {
		args = append(args, "--amend")
	}
	args = append(args, "-m", msg)
	if body := strings.TrimSpace(req.Body); body != "" {
		args = append(args, "-m", body)
	}

	out, err := runGitMutating(ctx, repoPath, args...)
	if err != nil {
		return CommitResult{
			OK:     false,
			Output: strings.TrimSpace(out),
			Error:  err.Error(),
		}, err
	}

	res := CommitResult{
		OK:      true,
		Subject: msg,
		Output:  strings.TrimSpace(out),
	}
	if logOut, err := runGit(ctx, repoPath, "log", "-1", "--pretty=format:%H%x1f%h%x1f%s"); err == nil {
		parts := strings.Split(strings.TrimSpace(logOut), "\x1f")
		if len(parts) == 3 {
			res.SHA = parts[0]
			res.Short = parts[1]
			res.Subject = parts[2]
		}
	}
	return res, nil
}

// GetConflictDetails extracts 3-way merge inputs (:1: base, :2: ours, :3: theirs),
// current working-tree file content, and in-progress operation metadata (noting rebase ours/theirs inversion).
func GetConflictDetails(ctx context.Context, dir, relPath string) (ConflictDetail, error) {
	cleanRel, absPath, err := chgSafeAbsPath(dir, relPath)
	if err != nil {
		return ConflictDetail{}, err
	}

	op := chgDetectInProgressOp(ctx, dir)
	detail := ConflictDetail{
		Path:              cleanRel,
		InProgressOp:      op,
		OursTheirsSwapped: op == "rebase",
		OursLabel:         "Ours (HEAD / :2:)",
		TheirsLabel:       "Theirs (incoming / :3:)",
	}
	if detail.OursTheirsSwapped {
		detail.OursLabel = "Upstream (rebase target / :2:)"
		detail.TheirsLabel = "Your Commit (replayed / :3:)"
	}

	if baseRes, bErr := RunGit(ctx, RunOptions{Dir: dir, Timeout: DefaultGitTimeout}, "show", ":1:"+cleanRel); bErr == nil {
		detail.Base = baseRes.Stdout
		detail.HasBase = true
	}
	if oursRes, oErr := RunGit(ctx, RunOptions{Dir: dir, Timeout: DefaultGitTimeout}, "show", ":2:"+cleanRel); oErr == nil {
		detail.Ours = oursRes.Stdout
		detail.HasOurs = true
	}
	if theirsRes, tErr := RunGit(ctx, RunOptions{Dir: dir, Timeout: DefaultGitTimeout}, "show", ":3:"+cleanRel); tErr == nil {
		detail.Theirs = theirsRes.Stdout
		detail.HasTheirs = true
	}

	if info, statErr := os.Lstat(absPath); statErr == nil && !info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
		if f, oErr := os.Open(absPath); oErr == nil {
			raw, rErr := io.ReadAll(io.LimitReader(f, DefaultMaxGitOutputBytes))
			_ = f.Close()
			if rErr == nil {
				detail.Working = string(raw)
			}
		}
	}

	switch {
	case detail.HasOurs && detail.HasTheirs:
		if detail.HasBase {
			detail.ConflictType = "modify/modify"
		} else {
			detail.ConflictType = "add/add"
		}
	case detail.HasOurs && !detail.HasTheirs:
		detail.ConflictType = "modify/delete"
	case !detail.HasOurs && detail.HasTheirs:
		detail.ConflictType = "delete/modify"
	default:
		detail.ConflictType = "delete/delete"
	}

	return detail, nil
}

// SaveConflictResolution writes user-edited merged content safely inside the repository
// and optionally stages the resolved file via `git add`.
func SaveConflictResolution(ctx context.Context, dir, relPath, content string, stage bool) error {
	cleanRel, absPath, err := chgSafeAbsPath(dir, relPath)
	if err != nil {
		return err
	}

	ctx, unlock := LockRepo(ctx, dir)
	defer unlock()

	var filePerm os.FileMode = 0o644
	if info, statErr := os.Lstat(absPath); statErr == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("invalid file path %q: refusing to overwrite symlink", relPath)
		}
		if info.IsDir() {
			return fmt.Errorf("invalid file path %q: target is a directory", relPath)
		}
		if p := info.Mode().Perm(); p != 0 {
			filePerm = p
		}
	} else if !os.IsNotExist(statErr) {
		return statErr
	}

	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return fmt.Errorf("create parent directory for %q: %w", cleanRel, err)
	}
	// Re-verify resolved path after MkdirAll.
	if _, verifiedAbs, vErr := chgSafeAbsPath(dir, cleanRel); vErr != nil {
		return vErr
	} else {
		absPath = verifiedAbs
	}

	if err := fsutil.WriteFileAtomic(absPath, []byte(content), filePerm); err != nil {
		return fmt.Errorf("write conflict resolution %q: %w", cleanRel, err)
	}

	if stage {
		if _, err := runGitMutating(ctx, dir, "add", "--", cleanRel); err != nil {
			return err
		}
	}
	return nil
}

// ResolveConflict resolves a conflicted file using strategy ("ours", "theirs", or "mark_resolved").
// For delete/modify conflicts where --ours or --theirs has no version, it falls back to `git rm -f -- <rel>`.
func ResolveConflict(ctx context.Context, repoPath, filePath, strategy string) (ActionResult, error) {
	cleanRel, absPath, err := chgSafeAbsPath(repoPath, filePath)
	if err != nil {
		return ActionResult{Action: "resolve-conflict", Success: false, Output: err.Error()}, err
	}

	ctx, unlock := LockRepo(ctx, repoPath)
	defer unlock()

	strat := strings.ToLower(strings.TrimSpace(strategy))
	var outputs []string

	switch strat {
	case "ours":
		out, err := runGitMutating(ctx, repoPath, "checkout", "--ours", "--", cleanRel)
		if err != nil {
			if chgIsMissingConflictSide(ctx, repoPath, cleanRel, "2", out, err) {
				rmOut, rmErr := runGitMutating(ctx, repoPath, "rm", "-f", "--", cleanRel)
				if rmErr != nil {
					return ActionResult{Action: "resolve-conflict", Success: false, Output: rmOut}, rmErr
				}
				return ActionResult{
					Action:  "resolve-conflict",
					Success: true,
					Output:  strings.TrimSpace(rmOut),
				}, nil
			}
			return ActionResult{Action: "resolve-conflict", Success: false, Output: out}, err
		}
		if t := strings.TrimSpace(out); t != "" {
			outputs = append(outputs, t)
		}
	case "theirs":
		out, err := runGitMutating(ctx, repoPath, "checkout", "--theirs", "--", cleanRel)
		if err != nil {
			if chgIsMissingConflictSide(ctx, repoPath, cleanRel, "3", out, err) {
				rmOut, rmErr := runGitMutating(ctx, repoPath, "rm", "-f", "--", cleanRel)
				if rmErr != nil {
					return ActionResult{Action: "resolve-conflict", Success: false, Output: rmOut}, rmErr
				}
				return ActionResult{
					Action:  "resolve-conflict",
					Success: true,
					Output:  strings.TrimSpace(rmOut),
				}, nil
			}
			return ActionResult{Action: "resolve-conflict", Success: false, Output: out}, err
		}
		if t := strings.TrimSpace(out); t != "" {
			outputs = append(outputs, t)
		}
	case "mark_resolved":
		// If file was deleted from the working tree as the manual resolution, stage the removal cleanly.
		if _, statErr := os.Lstat(absPath); os.IsNotExist(statErr) {
			rmOut, rmErr := runGitMutating(ctx, repoPath, "rm", "-f", "--ignore-unmatch", "--", cleanRel)
			if rmErr != nil {
				return ActionResult{Action: "resolve-conflict", Success: false, Output: rmOut}, rmErr
			}
			return ActionResult{
				Action:  "resolve-conflict",
				Success: true,
				Output:  strings.TrimSpace(rmOut),
			}, nil
		}
	default:
		err := fmt.Errorf("invalid conflict resolution strategy %q: must be ours, theirs, or mark_resolved", strategy)
		return ActionResult{Action: "resolve-conflict", Success: false, Output: err.Error()}, err
	}

	addOut, err := runGitMutating(ctx, repoPath, "add", "--", cleanRel)
	if err != nil {
		return ActionResult{Action: "resolve-conflict", Success: false, Output: addOut}, err
	}
	if t := strings.TrimSpace(addOut); t != "" {
		outputs = append(outputs, t)
	}

	return ActionResult{
		Action:  "resolve-conflict",
		Success: true,
		Output:  strings.Join(outputs, "\n"),
	}, nil
}

// InitRepository initializes a new local Git repository with optional README, .gitignore,
// remote origin, and initial commit.
func InitRepository(ctx context.Context, req InitRepoRequest) (InitRepoResult, error) {
	parentDir, err := chgExpandHomeDir(req.ParentDir)
	if err != nil {
		return InitRepoResult{OK: false, Error: err.Error()}, err
	}

	folderName := strings.TrimSpace(req.FolderName)
	if err := chgValidateFolderName(folderName); err != nil {
		return InitRepoResult{OK: false, Error: err.Error()}, err
	}

	branch := strings.TrimSpace(req.DefaultBranch)
	if branch == "" {
		branch = "main"
	}
	if err := chgValidateBranchName(branch); err != nil {
		return InitRepoResult{OK: false, Error: err.Error()}, err
	}

	gitignoreContent, hasGitignore, err := chgGitignoreTemplate(req.GitignoreKind)
	if err != nil {
		return InitRepoResult{OK: false, Error: err.Error()}, err
	}

	remoteURL := strings.TrimSpace(req.RemoteURL)
	if strings.HasPrefix(remoteURL, "-") {
		err := errors.New("invalid remote URL: cannot start with '-'")
		return InitRepoResult{OK: false, Error: err.Error()}, err
	}

	targetPath := filepath.Join(parentDir, folderName)
	if _, statErr := os.Stat(targetPath); statErr == nil {
		err := fmt.Errorf("target directory already exists: %s", targetPath)
		return InitRepoResult{OK: false, RepoPath: targetPath, Error: err.Error()}, err
	} else if !os.IsNotExist(statErr) {
		return InitRepoResult{OK: false, RepoPath: targetPath, Error: statErr.Error()}, statErr
	}

	if err := os.MkdirAll(targetPath, 0o755); err != nil {
		return InitRepoResult{OK: false, RepoPath: targetPath, Error: err.Error()}, err
	}

	ctx, unlock := LockRepo(ctx, targetPath)
	defer unlock()

	// Try modern `git init -b <branch>`, falling back to `git init` + `symbolic-ref`.
	if _, err := runGitMutating(ctx, targetPath, "init", "-b", branch); err != nil {
		if _, err2 := runGitMutating(ctx, targetPath, "init"); err2 != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Error: err2.Error()}, err2
		}
		if _, err3 := runGitMutating(ctx, targetPath, "symbolic-ref", "HEAD", "refs/heads/"+branch); err3 != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Error: err3.Error()}, err3
		}
	}

	if req.CreateReadme {
		readmeContent := fmt.Sprintf("# %s\n", folderName)
		if err := fsutil.WriteFileAtomic(filepath.Join(targetPath, "README.md"), []byte(readmeContent), 0o644); err != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Branch: branch, Error: err.Error()}, err
		}
	}

	if hasGitignore {
		if err := fsutil.WriteFileAtomic(filepath.Join(targetPath, ".gitignore"), []byte(gitignoreContent), 0o644); err != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Branch: branch, Error: err.Error()}, err
		}
	}

	if remoteURL != "" {
		if _, err := runGitMutating(ctx, targetPath, "remote", "add", "origin", remoteURL); err != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Branch: branch, Error: err.Error()}, err
		}
	}

	if req.InitialCommit {
		if err := chgEnsureCommitIdentity(ctx, targetPath); err != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Branch: branch, Error: err.Error()}, err
		}
		if _, err := runGitMutating(ctx, targetPath, "add", "-A"); err != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Branch: branch, Error: err.Error()}, err
		}
		stagedOut, _ := runGit(ctx, targetPath, "diff", "--cached", "--name-only")
		commitArgs := []string{"commit", "-m", "Initial commit"}
		if strings.TrimSpace(stagedOut) == "" {
			commitArgs = []string{"commit", "--allow-empty", "-m", "Initial commit"}
		}
		if _, err := runGitMutating(ctx, targetPath, commitArgs...); err != nil {
			return InitRepoResult{OK: false, RepoPath: targetPath, Branch: branch, Error: err.Error()}, err
		}
	}

	return InitRepoResult{
		OK:       true,
		RepoPath: targetPath,
		Branch:   branch,
		Message:  fmt.Sprintf("Initialized git repository in %s on branch %s", targetPath, branch),
	}, nil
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

func chgIsGitRepo(ctx context.Context, repoPath string) bool {
	info, err := os.Stat(repoPath)
	if err != nil || !info.IsDir() {
		return false
	}
	out, err := runGit(ctx, repoPath, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

func chgHasHead(ctx context.Context, repoPath string) bool {
	_, err := runGit(ctx, repoPath, "rev-parse", "--verify", "HEAD")
	return err == nil
}

func chgInHead(ctx context.Context, repoPath, cleanRel string) bool {
	_, err := runGit(ctx, repoPath, "cat-file", "-e", "HEAD:"+cleanRel)
	return err == nil
}

func chgHasIndexedFiles(ctx context.Context, repoPath string) bool {
	out, err := runGit(ctx, repoPath, "ls-files")
	return err == nil && strings.TrimSpace(out) != ""
}

func chgIsTracked(ctx context.Context, repoPath, cleanRel string) bool {
	_, err := runGit(ctx, repoPath, "ls-files", "--error-unmatch", "--", cleanRel)
	return err == nil
}

func chgIsConflicted(ctx context.Context, repoPath, cleanRel string) bool {
	out, err := runGit(ctx, repoPath, "ls-files", "-u", "--", cleanRel)
	return err == nil && strings.TrimSpace(out) != ""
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

func chgIsMissingConflictSide(ctx context.Context, repoPath, cleanRel, stage, cmdOut string, cmdErr error) bool {
	combined := strings.ToLower(cmdOut)
	if cmdErr != nil {
		combined += " " + strings.ToLower(cmdErr.Error())
	}
	if strings.Contains(combined, "does not have our version") ||
		strings.Contains(combined, "does not have their version") {
		return true
	}
	if chgIsConflicted(ctx, repoPath, cleanRel) {
		if _, err := runGit(ctx, repoPath, "cat-file", "-e", ":"+stage+":"+cleanRel); err != nil {
			return true
		}
	}
	return false
}

func chgDetectInProgressOp(ctx context.Context, repoPath string) string {
	var gitDir string
	dotGit := filepath.Join(repoPath, ".git")
	if info, err := os.Lstat(dotGit); err == nil {
		if info.IsDir() {
			gitDir = dotGit
		} else if info.Mode().IsRegular() {
			if raw, rErr := os.ReadFile(dotGit); rErr == nil {
				line := strings.TrimSpace(string(raw))
				if strings.HasPrefix(line, "gitdir:") {
					target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
					if target != "" {
						if !filepath.IsAbs(target) {
							target = filepath.Join(repoPath, target)
						}
						gitDir = filepath.Clean(target)
					}
				}
			}
		}
	}
	if gitDir == "" {
		gitDirOut, err := runGit(ctx, repoPath, "rev-parse", "--git-dir")
		if err != nil {
			return ""
		}
		gitDir = strings.TrimSpace(gitDirOut)
		if gitDir == "" {
			return ""
		}
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(repoPath, gitDir)
		}
	}

	if chgPathExists(filepath.Join(gitDir, "MERGE_HEAD")) {
		return "merge"
	}
	if chgPathExists(filepath.Join(gitDir, "rebase-merge")) || chgPathExists(filepath.Join(gitDir, "rebase-apply")) {
		return "rebase"
	}
	if chgPathExists(filepath.Join(gitDir, "CHERRY_PICK_HEAD")) {
		return "cherry-pick"
	}
	if chgPathExists(filepath.Join(gitDir, "REVERT_HEAD")) {
		return "revert"
	}
	return ""
}

func chgPathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func chgIsConflictedXY(xy string) bool {
	switch xy {
	case "DD", "AU", "UD", "UA", "DU", "AA", "UU":
		return true
	default:
		return false
	}
}

func chgParsePorcelainStatus(output string, st *WorkingTreeStatus) string {
	var headerBranch string
	lines := strings.Split(output, "\n")
	for _, rawLine := range lines {
		line := strings.TrimSuffix(rawLine, "\r")
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "## ") {
			headerBranch = chgParseBranchHeader(strings.TrimPrefix(line, "## "))
			continue
		}
		if strings.HasPrefix(line, "!! ") {
			continue
		}
		if len(line) < 4 || line[2] != ' ' {
			continue
		}

		xy := line[0:2]
		x := line[0:1]
		y := line[1:2]
		rawPath := line[3:]

		var path, oldPath string
		if x == "R" || x == "C" || y == "R" || y == "C" {
			if o, n, ok := chgSplitRenamePaths(rawPath); ok {
				oldPath = o
				path = n
			} else {
				path = chgUnquoteGitPath(rawPath)
			}
		} else {
			path = chgUnquoteGitPath(rawPath)
		}

		fc := FileChange{
			Path:           path,
			OldPath:        oldPath,
			IndexStatus:    x,
			WorktreeStatus: y,
		}

		switch {
		case chgIsConflictedXY(xy):
			fc.Conflicted = true
			st.Conflicted = append(st.Conflicted, fc)
		case xy == "??":
			fc.Untracked = true
			st.Untracked = append(st.Untracked, fc)
		default:
			if x != " " && x != "?" {
				fc.Staged = true
			}
			if y != " " && y != "?" {
				fc.Unstaged = true
			}
			if fc.Staged {
				st.Staged = append(st.Staged, fc)
			}
			if fc.Unstaged {
				st.Unstaged = append(st.Unstaged, fc)
			}
		}

		st.Files = append(st.Files, fc)
	}
	return headerBranch
}

func chgParseBranchHeader(header string) string {
	h := strings.TrimSpace(header)
	if h == "" {
		return ""
	}
	if strings.HasPrefix(h, "No commits yet on ") {
		return strings.TrimSpace(strings.TrimPrefix(h, "No commits yet on "))
	}
	if strings.HasPrefix(h, "Initial commit on ") {
		return strings.TrimSpace(strings.TrimPrefix(h, "Initial commit on "))
	}
	if strings.HasPrefix(h, "HEAD ") || h == "HEAD" {
		return "HEAD"
	}
	if idx := strings.Index(h, "..."); idx >= 0 {
		return strings.TrimSpace(h[:idx])
	}
	if idx := strings.Index(h, " "); idx >= 0 {
		return strings.TrimSpace(h[:idx])
	}
	return h
}

func chgSplitRenamePaths(raw string) (string, string, bool) {
	if strings.HasPrefix(raw, "\"") {
		endQuote := chgFindClosingQuote(raw)
		if endQuote > 0 && strings.HasPrefix(raw[endQuote+1:], " -> ") {
			left := chgUnquoteGitPath(raw[:endQuote+1])
			right := chgUnquoteGitPath(raw[endQuote+1+len(" -> "):])
			return left, right, true
		}
	}
	idx := strings.Index(raw, " -> ")
	if idx < 0 {
		return "", "", false
	}
	left := chgUnquoteGitPath(raw[:idx])
	right := chgUnquoteGitPath(raw[idx+len(" -> "):])
	return left, right, true
}

func chgFindClosingQuote(s string) int {
	for i := 1; i < len(s); i++ {
		if s[i] == '\\' {
			i++
			continue
		}
		if s[i] == '"' {
			return i
		}
	}
	return -1
}

// chgUnquoteGitPath decodes C-style quoted paths emitted by git status when core.quotepath is enabled.
func chgUnquoteGitPath(s string) string {
	if len(s) < 2 || s[0] != '"' || s[len(s)-1] != '"' {
		return s
	}
	inner := s[1 : len(s)-1]
	buf := make([]byte, 0, len(inner))
	for i := 0; i < len(inner); i++ {
		if inner[i] != '\\' || i+1 >= len(inner) {
			buf = append(buf, inner[i])
			continue
		}
		i++
		switch inner[i] {
		case 'a':
			buf = append(buf, '\a')
		case 'b':
			buf = append(buf, '\b')
		case 'f':
			buf = append(buf, '\f')
		case 'n':
			buf = append(buf, '\n')
		case 'r':
			buf = append(buf, '\r')
		case 't':
			buf = append(buf, '\t')
		case 'v':
			buf = append(buf, '\v')
		case '\\':
			buf = append(buf, '\\')
		case '"':
			buf = append(buf, '"')
		default:
			if inner[i] >= '0' && inner[i] <= '7' && i+2 < len(inner) &&
				inner[i+1] >= '0' && inner[i+1] <= '7' &&
				inner[i+2] >= '0' && inner[i+2] <= '7' {
				val := (inner[i]-'0')*64 + (inner[i+1]-'0')*8 + (inner[i+2] - '0')
				buf = append(buf, val)
				i += 2
			} else {
				buf = append(buf, inner[i])
			}
		}
	}
	return string(buf)
}

func chgValidateRelPath(repoPath, relPath string) (string, error) {
	if strings.TrimSpace(repoPath) == "" {
		return "", errors.New("repository path is required")
	}
	if strings.TrimSpace(relPath) == "" {
		return "", errors.New("file path is required")
	}
	if strings.ContainsRune(relPath, 0) {
		return "", errors.New("file path contains NUL byte")
	}
	if strings.HasPrefix(relPath, "-") {
		return "", fmt.Errorf("invalid file path %q: cannot start with '-'", relPath)
	}
	if filepath.IsAbs(relPath) || strings.HasPrefix(relPath, "/") || strings.HasPrefix(relPath, "\\") {
		return "", fmt.Errorf("invalid file path %q: must be relative", relPath)
	}

	normalized := strings.ReplaceAll(relPath, "\\", "/")
	for _, seg := range strings.Split(normalized, "/") {
		if seg == ".." {
			return "", fmt.Errorf("invalid file path %q: path traversal is not allowed", relPath)
		}
		if seg == ".git" {
			return "", fmt.Errorf("invalid file path %q: .git access is not allowed", relPath)
		}
	}

	cleaned := filepath.Clean(filepath.FromSlash(normalized))
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid file path %q: escapes repository root", relPath)
	}
	if strings.HasPrefix(cleaned, "-") {
		return "", fmt.Errorf("invalid file path %q: cannot start with '-'", relPath)
	}
	if cleaned == ".git" || strings.HasPrefix(cleaned, ".git"+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid file path %q: .git access is not allowed", relPath)
	}

	absRepo, err := filepath.Abs(filepath.Clean(repoPath))
	if err != nil {
		return "", fmt.Errorf("resolve repository path: %w", err)
	}
	absTarget := filepath.Join(absRepo, cleaned)
	rel, err := filepath.Rel(absRepo, absTarget)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid file path %q: escapes repository root", relPath)
	}
	if rel == ".git" || strings.HasPrefix(rel, ".git"+string(filepath.Separator)) {
		return "", fmt.Errorf("invalid file path %q: .git access is not allowed", relPath)
	}

	return filepath.ToSlash(rel), nil
}

func chgSafeAbsPath(repoPath, relPath string) (string, string, error) {
	cleanRel, err := chgValidateRelPath(repoPath, relPath)
	if err != nil {
		return "", "", err
	}

	absRepo, err := filepath.Abs(filepath.Clean(repoPath))
	if err != nil {
		return "", "", fmt.Errorf("resolve repository path: %w", err)
	}
	absTarget := filepath.Join(absRepo, filepath.FromSlash(cleanRel))

	// If parent directories exist, verify symlinks in ancestor paths do not escape absRepo.
	realRepo, err := filepath.EvalSymlinks(absRepo)
	if err == nil {
		parent := filepath.Dir(absTarget)
		for parent != absRepo && parent != string(filepath.Separator) && parent != "." {
			if realParent, errP := filepath.EvalSymlinks(parent); errP == nil {
				relCheck, errR := filepath.Rel(realRepo, realParent)
				if errR != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
					return "", "", fmt.Errorf("invalid file path %q: symlink escapes repository root", relPath)
				}
				break
			}
			parent = filepath.Dir(parent)
		}
	}

	return cleanRel, absTarget, nil
}

func chgSynthesizeUntrackedDiff(cleanRel, absPath string) (string, error) {
	info, err := os.Lstat(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	if info.IsDir() {
		return "", nil
	}

	f, err := os.Open(absPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	data, err := io.ReadAll(io.LimitReader(f, chgMaxUntrackedDiffBytes+1))
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	sb.WriteString("diff --git a/")
	sb.WriteString(cleanRel)
	sb.WriteString(" b/")
	sb.WriteString(cleanRel)
	sb.WriteString("\nnew file mode 100644\n")

	if bytes.IndexByte(data, 0) >= 0 {
		sb.WriteString("Binary files /dev/null and b/")
		sb.WriteString(cleanRel)
		sb.WriteString(" differ\n")
		return sb.String(), nil
	}

	truncated := false
	text := string(data)
	if len(data) > chgMaxUntrackedDiffBytes {
		text = TruncateUTF8(text, chgMaxUntrackedDiffBytes)
		truncated = true
	}

	sb.WriteString("--- /dev/null\n+++ b/")
	sb.WriteString(cleanRel)
	sb.WriteString("\n")

	if len(text) == 0 {
		return sb.String(), nil
	}

	hasTrailingNewline := strings.HasSuffix(text, "\n")
	trimmed := strings.TrimSuffix(text, "\n")
	lines := strings.Split(trimmed, "\n")

	sb.WriteString(fmt.Sprintf("@@ -0,0 +1,%d @@\n", len(lines)))
	for _, line := range lines {
		sb.WriteByte('+')
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	if !hasTrailingNewline && !truncated {
		sb.WriteString("\\ No newline at end of file\n")
	}
	if truncated {
		sb.WriteString("... (preview truncated at 64KB)\n")
	}
	return sb.String(), nil
}

func chgExpandHomeDir(dir string) (string, error) {
	d := strings.TrimSpace(dir)
	if d == "" {
		return "", errors.New("parent directory is required")
	}
	if d == "~" || strings.HasPrefix(d, "~/") || strings.HasPrefix(d, "~\\") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("resolve home directory: %w", err)
		}
		if d == "~" {
			d = home
		} else {
			d = filepath.Join(home, d[2:])
		}
	}
	return filepath.Clean(d), nil
}

func chgValidateFolderName(name string) error {
	if name == "" {
		return errors.New("folder name is required")
	}
	if name == "." || name == ".." {
		return fmt.Errorf("invalid folder name %q", name)
	}
	if strings.HasPrefix(name, "-") {
		return fmt.Errorf("invalid folder name %q: cannot start with '-'", name)
	}
	if strings.ContainsRune(name, 0) {
		return errors.New("invalid folder name: contains NUL byte")
	}
	if strings.Contains(name, "/") || strings.Contains(name, "\\") || strings.Contains(name, "..") {
		return fmt.Errorf("invalid folder name %q: must be a single directory name without path separators or '..'", name)
	}
	return nil
}

func chgValidateBranchName(branch string) error {
	if branch == "" {
		return errors.New("branch name is required")
	}
	if strings.HasPrefix(branch, "-") || strings.HasPrefix(branch, "/") || strings.HasSuffix(branch, "/") || strings.HasSuffix(branch, ".") {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	if strings.ContainsAny(branch, " \t\r\n~^:?*[\\") || strings.Contains(branch, "..") || strings.Contains(branch, "@{") {
		return fmt.Errorf("invalid branch name %q", branch)
	}
	return nil
}

func chgGitignoreTemplate(kind string) (string, bool, error) {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "":
		return "", false, nil
	case "node":
		return `# Dependencies
node_modules/
.pnp
.pnp.js

# Build & cache
dist/
build/
.next/
.nuxt/
.cache/
coverage/

# Logs & env
npm-debug.log*
yarn-debug.log*
pnpm-debug.log*
.env
.env.local
.env.*.local

# OS & editor
.DS_Store
Thumbs.db
`, true, nil
	case "go":
		return `# Binaries & build artifacts
*.exe
*.exe~
*.dll
*.so
*.dylib
*.test
*.out
bin/
dist/

# Coverage & workspace
coverage.txt
coverage.html
go.work
go.work.sum

# Env & OS
.env
.DS_Store
Thumbs.db
`, true, nil
	case "python":
		return `# Byte-compiled & caches
__pycache__/
*.py[cod]
*$py.class
.pytest_cache/
.mypy_cache/
.ruff_cache/

# Virtual environments
.venv/
venv/
env/

# Packaging & coverage
build/
dist/
*.egg-info/
.coverage
htmlcov/

# Env & OS
.env
.DS_Store
Thumbs.db
`, true, nil
	case "generic":
		return `# OS & editor files
.DS_Store
Thumbs.db
*.swp
*.swo
*~
.idea/
.vscode/

# Logs & local environment
*.log
.env
.env.local
tmp/
dist/
build/
`, true, nil
	default:
		return "", false, fmt.Errorf("unsupported gitignore template %q", kind)
	}
}

func chgEnsureCommitIdentity(ctx context.Context, repoPath string) error {
	nameOut, err := runGit(ctx, repoPath, "config", "user.name")
	if err != nil || strings.TrimSpace(nameOut) == "" {
		if _, err := runGit(ctx, repoPath, "config", "user.name", "Zenit Ops"); err != nil {
			return err
		}
	}
	emailOut, err := runGit(ctx, repoPath, "config", "user.email")
	if err != nil || strings.TrimSpace(emailOut) == "" {
		if _, err := runGit(ctx, repoPath, "config", "user.email", "zenit-ops@localhost"); err != nil {
			return err
		}
	}
	return nil
}
