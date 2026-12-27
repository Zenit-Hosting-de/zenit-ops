package gitops

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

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

// --- Unexported helpers (all strictly prefixed with `chg`) ---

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
