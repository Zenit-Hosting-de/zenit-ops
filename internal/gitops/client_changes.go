package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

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

// --- Unexported helpers (all strictly prefixed with `chg`) ---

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
