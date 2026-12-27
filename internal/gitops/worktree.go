package gitops

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

var managedWorktreeBases sync.Map // canonical baseDir string -> struct{}

// RegisterManagedWorktreeBase registers baseDir as an authorized managed worktree root
// so RemoveWorktree can safely clean up pruned worktrees strictly inside it.
func RegisterManagedWorktreeBase(baseDir string) {
	if trimmed := strings.TrimSpace(baseDir); trimmed != "" {
		managedWorktreeBases.Store(canonicalizePath(trimmed), struct{}{})
	}
}

// WorktreeResult describes an isolated git worktree prepared for an ephemeral agent session.
type WorktreeResult struct {
	WorktreeRoot string `json:"worktreeRoot"`
	WorkDir      string `json:"workDir"`
	Branch       string `json:"branch"`
	BaseBranch   string `json:"baseBranch"`
	Reused       bool   `json:"reused"`
	Message      string `json:"message,omitempty"`
}

// LayerReviewDiff captures all changes (working tree + commits ahead of baseBranch) for review.
type LayerReviewDiff struct {
	LayerID       string       `json:"layerId"`
	LayerName     string       `json:"layerName"`
	Role          string       `json:"role,omitempty"`
	RepoPath      string       `json:"repoPath"`
	WorkDir       string       `json:"workDir"`
	UsingWorktree bool         `json:"usingWorktree"`
	Branch        string       `json:"branch"`
	BaseBranch    string       `json:"baseBranch,omitempty"`
	CommitCount   int          `json:"commitCount"`
	ChangedFiles  []FileChange `json:"changedFiles"`
	DiffStat      string       `json:"diffStat,omitempty"`
	Diff          string       `json:"diff,omitempty"`
	HasChanges    bool         `json:"hasChanges"`
	PRURL         string       `json:"prUrl,omitempty"`
	Error         string       `json:"error,omitempty"`
}

// PRResult reports the outcome of creating or reusing a GitHub Pull Request for one repo layer.
type PRResult struct {
	LayerID  string `json:"layerId"`
	RepoPath string `json:"repoPath"`
	Branch   string `json:"branch"`
	Title    string `json:"title,omitempty"`
	URL      string `json:"url,omitempty"`
	Created  bool   `json:"created"`
	Skipped  bool   `json:"skipped,omitempty"`
	Message  string `json:"message,omitempty"`
	Error    string `json:"error,omitempty"`
}

// EnsureWorktree prepares an isolated git worktree under worktreeBaseDir for repoPath on a fresh
// feature branch (leaving the user's primary working tree untouched).
func EnsureWorktree(ctx context.Context, repoPath, worktreeBaseDir, branchPrefix, suffix string) (WorktreeResult, error) {
	res := WorktreeResult{}

	baseDirTrimmed := strings.TrimSpace(worktreeBaseDir)
	if baseDirTrimmed == "" {
		return res, errors.New("worktreeBaseDir must not be empty")
	}
	if strings.HasPrefix(baseDirTrimmed, "-") {
		return res, fmt.Errorf("invalid worktreeBaseDir %q: cannot start with '-'", worktreeBaseDir)
	}

	prefix := strings.TrimSpace(branchPrefix)
	if prefix == "" {
		prefix = "feat/agent-"
	}
	if strings.HasPrefix(prefix, "-") || hbHasControlOrSpace(prefix, false) {
		return res, fmt.Errorf("invalid branchPrefix %q", branchPrefix)
	}

	safeSuffix := sanitizeBranchSuffix(suffix)
	targetBranch := prefix + safeSuffix
	cleanBranch, bErr := hbValidateBranchName(targetBranch, "branch")
	if bErr != nil {
		return res, bErr
	}
	targetBranch = cleanBranch

	topRaw, err := runGit(ctx, repoPath, "rev-parse", "--show-toplevel")
	if err != nil {
		return res, fmt.Errorf("not a git repository: %w", err)
	}
	repoRoot := strings.TrimSpace(topRaw)
	absRepoPath, _ := filepath.Abs(repoPath)
	absRepoRoot, _ := filepath.Abs(repoRoot)
	relSubdir, relErr := filepath.Rel(absRepoRoot, absRepoPath)
	if relErr != nil || relSubdir == "." || strings.HasPrefix(relSubdir, "..") {
		relSubdir = ""
	}

	baseBranch := ""
	if b, bErr := runGit(ctx, repoRoot, "rev-parse", "--abbrev-ref", "HEAD"); bErr == nil {
		baseBranch = strings.TrimSpace(b)
	}
	res.BaseBranch = baseBranch
	res.Branch = targetBranch

	absBaseDir, err := filepath.Abs(baseDirTrimmed)
	if err != nil {
		return res, fmt.Errorf("resolve worktree base dir: %w", err)
	}
	if err := os.MkdirAll(absBaseDir, 0o755); err != nil {
		return res, fmt.Errorf("create worktree base dir: %w", err)
	}
	RegisterManagedWorktreeBase(absBaseDir)

	wtRoot := filepath.Join(absBaseDir, safeSuffix)
	if !isStrictSubpath(canonicalizePath(absBaseDir), canonicalizePath(wtRoot)) {
		return res, errors.New("invalid worktree path outside worktreeBaseDir")
	}
	res.WorktreeRoot = wtRoot
	if relSubdir != "" {
		res.WorkDir = filepath.Join(wtRoot, relSubdir)
	} else {
		res.WorkDir = wtRoot
	}

	ctx, unlock := LockRepo(ctx, repoRoot)
	defer unlock()

	// If worktree already exists from an earlier step/retry in the same run, reuse it cleanly
	// ONLY after verifying its --git-common-dir matches repoRoot (never reuse another repo's worktree).
	if info, statErr := os.Stat(wtRoot); statErr == nil && info.IsDir() {
		if _, gErr := runGit(ctx, wtRoot, "rev-parse", "--is-inside-work-tree"); gErr == nil {
			repoCommon := probeGitCommonDir(ctx, repoRoot)
			wtCommon := probeGitCommonDir(ctx, wtRoot)
			if repoCommon == "" || wtCommon == "" || repoCommon != wtCommon {
				return res, fmt.Errorf("existing worktree directory %q belongs to a different git repository", wtRoot)
			}
			linkWorktreeDependencies(ctx, repoRoot, wtRoot)
			res.Reused = true
			res.Message = fmt.Sprintf("Isolierten Worktree wiederverwendet: %s (Branch %s)", wtRoot, targetBranch)
			return res, nil
		}
		_ = os.RemoveAll(wtRoot)
	}

	// Prune any stale worktree metadata first
	_, _ = runGitMutating(ctx, repoRoot, "worktree", "prune")

	// Check if target branch already exists in git
	if _, revErr := runGit(ctx, repoRoot, "rev-parse", "--verify", "refs/heads/"+targetBranch); revErr == nil {
		if _, addErr := runGitMutating(ctx, repoRoot, "worktree", "add", wtRoot, targetBranch); addErr != nil {
			return res, fmt.Errorf("git worktree add existing branch: %w", addErr)
		}
	} else {
		if _, addErr := runGitMutating(ctx, repoRoot, "worktree", "add", "-b", targetBranch, wtRoot, "HEAD"); addErr != nil {
			return res, fmt.Errorf("git worktree add -b: %w", addErr)
		}
	}

	linkWorktreeDependencies(ctx, repoRoot, wtRoot)
	res.Message = fmt.Sprintf("Isolierter Worktree erstellt: %s (Branch %s ab %s)", wtRoot, targetBranch, baseBranch)
	return res, nil
}

// linkWorktreeDependencies symlinks gitignored node_modules directories from repoRoot
// into an isolated worktree so npm/ng/vitest postHooks work immediately without npm ci.
func linkWorktreeDependencies(ctx context.Context, repoRoot, wtRoot string) {
	if strings.TrimSpace(repoRoot) == "" || strings.TrimSpace(wtRoot) == "" || filepath.Clean(repoRoot) == filepath.Clean(wtRoot) {
		return
	}
	for _, rel := range []string{"node_modules", filepath.Join("frontend", "node_modules"), filepath.Join("web", "node_modules")} {
		src := filepath.Join(repoRoot, rel)
		info, err := os.Stat(src)
		if err != nil || !info.IsDir() {
			continue
		}
		dst := filepath.Join(wtRoot, rel)
		if _, dstErr := os.Lstat(dst); dstErr == nil {
			continue
		}
		// Only link if the parent directory exists inside the worktree (e.g. frontend/)
		if parentInfo, pErr := os.Stat(filepath.Dir(dst)); pErr != nil || !parentInfo.IsDir() {
			continue
		}
		// Only link if git ignores this path so git status stays completely clean.
		relSlash := strings.TrimRight(filepath.ToSlash(rel), "/")
		if relSlash == "" {
			continue
		}
		if _, ignErr := runGit(ctx, wtRoot, "check-ignore", "-q", "--", relSlash); ignErr != nil {
			// Directory-only .gitignore patterns like "node_modules/" do not match before
			// the directory exists (or for a symlink), so probe with a trailing slash.
			if !isWorktreeDirIgnored(ctx, wtRoot, relSlash) {
				continue
			}
			// Git does not treat a symlink to a directory as matching a trailing-slash
			// directory rule; add an anchored local exclude so git status stays clean.
			if err := ensureGitInfoExclude(ctx, wtRoot, "/"+relSlash); err != nil {
				continue
			}
		}
		_ = os.Symlink(src, dst)
	}
}

func isWorktreeDirIgnored(ctx context.Context, wtRoot, relSlash string) bool {
	res, err := RunGit(ctx, RunOptions{
		Dir:     wtRoot,
		Timeout: DefaultGitTimeout,
		Stdin:   bytes.NewBufferString(relSlash + "/\x00"),
	}, "check-ignore", "-v", "-z", "--stdin")
	if err != nil {
		return false
	}
	parts := strings.Split(res.Stdout, "\x00")
	if len(parts) < 4 {
		return false
	}
	pattern := parts[2]
	if pattern == "" || strings.HasPrefix(pattern, "!") {
		return false
	}
	// Contents-only rules (e.g. "node_modules/*" or "node_modules/**") do not ignore
	// the directory entry itself, so avoid linking a symlink that represents the directory.
	if strings.HasSuffix(pattern, "/*") || strings.HasSuffix(pattern, "/**") {
		return false
	}
	return true
}

func ensureGitInfoExclude(ctx context.Context, wtRoot, pattern string) error {
	commonDir := probeGitCommonDir(ctx, wtRoot)
	if commonDir == "" {
		return errors.New("could not resolve git common dir")
	}
	excludePath := filepath.Join(commonDir, "info", "exclude")
	existingBytes, err := os.ReadFile(excludePath)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	existing := string(existingBytes)
	bare := strings.TrimPrefix(pattern, "/")
	for _, line := range strings.Split(existing, "\n") {
		trimmed := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if trimmed == pattern || trimmed == bare {
			return nil
		}
	}
	var sb strings.Builder
	sb.WriteString(existing)
	if existing != "" && !strings.HasSuffix(existing, "\n") {
		sb.WriteByte('\n')
	}
	sb.WriteString(pattern)
	sb.WriteByte('\n')
	return fsutil.WriteFileAtomicWithDir(excludePath, []byte(sb.String()), 0o755, 0o644)
}

// RemoveWorktree removes an isolated worktree directory cleanly without touching the main repo.
// Before any os.RemoveAll fallback, worktreeRoot is strictly verified to resolve inside a managed
// worktree base directory so arbitrary filesystem paths can never be deleted.
func RemoveWorktree(ctx context.Context, repoPath, worktreeRoot string) error {
	trimmedWT := strings.TrimSpace(worktreeRoot)
	if trimmedWT == "" {
		return nil
	}
	if strings.HasPrefix(trimmedWT, "-") {
		return fmt.Errorf("invalid worktree path %q: cannot start with '-'", worktreeRoot)
	}

	canonWT := canonicalizePath(trimmedWT)
	if canonWT == "" || canonWT == string(filepath.Separator) || canonWT == "." {
		return fmt.Errorf("refusing to remove unsafe worktree path: %q", worktreeRoot)
	}
	if home, hErr := os.UserHomeDir(); hErr == nil && home != "" {
		if canonWT == canonicalizePath(home) {
			return fmt.Errorf("refusing to remove home directory: %q", worktreeRoot)
		}
	}

	canonRepo := ""
	if strings.TrimSpace(repoPath) != "" {
		if topRaw, err := runGit(ctx, repoPath, "rev-parse", "--show-toplevel"); err == nil && strings.TrimSpace(topRaw) != "" {
			canonRepo = canonicalizePath(strings.TrimSpace(topRaw))
		} else {
			canonRepo = canonicalizePath(repoPath)
		}
	}
	if canonRepo != "" && (canonWT == canonRepo || isStrictSubpath(canonWT, canonRepo)) {
		return fmt.Errorf("refusing to remove main repository or its ancestor: %q", worktreeRoot)
	}

	ctx, unlock := LockRepo(ctx, repoPath)
	defer unlock()

	// Unlink any auto-linked dependency symlinks before removal (only if safe path).
	for _, rel := range []string{"node_modules", filepath.Join("frontend", "node_modules"), filepath.Join("web", "node_modules")} {
		dst := filepath.Join(canonWT, rel)
		if info, err := os.Lstat(dst); err == nil && info.Mode()&os.ModeSymlink != 0 {
			_ = os.Remove(dst)
		}
	}

	if _, err := runGitMutating(ctx, repoPath, "worktree", "remove", "--force", canonWT); err != nil {
		// Fallback removal ONLY if worktreeRoot resolves strictly inside a managed worktree base directory.
		if !isManagedWorktreeFallbackTarget(canonRepo, canonWT) {
			return fmt.Errorf("refusing fallback removal of path %q outside managed worktree directories: %w", canonWT, err)
		}
		if rmErr := os.RemoveAll(canonWT); rmErr != nil {
			return fmt.Errorf("remove managed worktree %q: %w", canonWT, rmErr)
		}
	}
	_, _ = runGitMutating(ctx, repoPath, "worktree", "prune")
	return nil
}

func isManagedWorktreeFallbackTarget(canonRepo, canonWT string) bool {
	if canonWT == "" || canonWT == string(filepath.Separator) {
		return false
	}
	// Never os.RemoveAll a main git repository (which has a .git directory rather than a linked .git file).
	if dotGitInfo, err := os.Lstat(filepath.Join(canonWT, ".git")); err == nil && dotGitInfo.IsDir() {
		return false
	}

	// 1. Strictly inside <repo>/.zenit-worktrees
	if canonRepo != "" {
		repoWTBase := canonicalizePath(filepath.Join(canonRepo, ".zenit-worktrees"))
		if isStrictSubpath(repoWTBase, canonWT) {
			return true
		}
	}

	// 2. Strictly inside any base directory registered by EnsureWorktree / RegisterManagedWorktreeBase
	matched := false
	managedWorktreeBases.Range(func(key, _ any) bool {
		if base, ok := key.(string); ok && isStrictSubpath(base, canonWT) {
			matched = true
			return false
		}
		return true
	})
	if matched {
		return true
	}

	// 3. Strictly inside ~/.zenit-ops/worktrees (handles post-restart cleanup of managed worktrees)
	if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
		defaultBase := canonicalizePath(filepath.Join(home, ".zenit-ops", "worktrees"))
		if isStrictSubpath(defaultBase, canonWT) {
			return true
		}
	}

	return false
}

func isStrictSubpath(base, target string) bool {
	if base == "" || target == "" {
		return false
	}
	rel, err := filepath.Rel(base, target)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// InspectReviewDiff collects all changes made in workDir (uncommitted files plus commits ahead of baseBranch).
func InspectReviewDiff(ctx context.Context, workDir, baseBranch string) LayerReviewDiff {
	out := LayerReviewDiff{
		WorkDir:      workDir,
		BaseBranch:   strings.TrimSpace(baseBranch),
		ChangedFiles: []FileChange{},
	}
	if out.BaseBranch != "" && (strings.HasPrefix(out.BaseBranch, "-") || hbHasControlOrSpace(out.BaseBranch, false)) {
		out.Error = fmt.Sprintf("ungültiger Base-Branch: %q", baseBranch)
		return out
	}

	st := Status(ctx, workDir)
	if !st.IsGitRepo {
		out.Error = "Kein Git-Repository"
		return out
	}
	out.Branch = st.Branch

	seen := make(map[string]bool)
	for _, f := range st.ChangedFiles {
		if !seen[f.Path] {
			seen[f.Path] = true
			out.ChangedFiles = append(out.ChangedFiles, f)
		}
	}

	// Count commits ahead of baseBranch and gather committed changed files
	compareRef := ""
	if out.BaseBranch != "" && out.BaseBranch != out.Branch {
		if cntOut, err := runGit(ctx, workDir, "rev-list", "--count", out.BaseBranch+"..HEAD", "--"); err == nil {
			var n int
			_, _ = fmt.Sscanf(strings.TrimSpace(cntOut), "%d", &n)
			out.CommitCount = n
		}
		if out.CommitCount > 0 {
			compareRef = out.BaseBranch
			if nameStatus, err := runGit(ctx, workDir, "diff", "--name-status", "-z", out.BaseBranch+"...HEAD", "--"); err == nil {
				for _, stat := range hbParseNameStatusZ(nameStatus) {
					if stat.Path != "" && !seen[stat.Path] {
						seen[stat.Path] = true
						out.ChangedFiles = append(out.ChangedFiles, FileChange{
							Status:  stat.Status,
							Path:    stat.Path,
							OldPath: stat.OldPath,
						})
					}
				}
			}
		}
	}

	// Compute diff stat & unified diff against baseBranch (covering both committed + working tree changes) or HEAD
	diffTarget := "HEAD"
	if compareRef != "" {
		diffTarget = compareRef
	}
	if statOut, err := runGit(ctx, workDir, "diff", "--stat", diffTarget, "--"); err == nil {
		out.DiffStat = strings.TrimSpace(statOut)
	}
	var untracked []string
	for _, f := range st.ChangedFiles {
		if f.Status == "??" || f.Status == "?" {
			untracked = append(untracked, f.Path)
		}
	}
	if len(untracked) > 0 {
		preview := untracked
		extra := ""
		if len(preview) > 3 {
			extra = fmt.Sprintf(" (+%d weitere)", len(preview)-3)
			preview = preview[:3]
		}
		note := fmt.Sprintf("+ %d untracked: %s%s", len(untracked), strings.Join(preview, ", "), extra)
		if out.DiffStat != "" {
			out.DiffStat += "\n" + note
		} else {
			out.DiffStat = note
		}
	}
	if diffOut, err := runGit(ctx, workDir, "diff", diffTarget, "--"); err == nil {
		trimmed := strings.TrimSpace(diffOut)
		if len(trimmed) > 24000 {
			trimmed = TruncateUTF8(trimmed, 24000) + "\n... [Diff gekürzt auf 24 KB]"
		}
		out.Diff = trimmed
	}

	// Include untracked files summary if diff didn't cover them
	if out.Diff == "" && len(out.ChangedFiles) > 0 {
		var sb strings.Builder
		for _, f := range out.ChangedFiles {
			fmt.Fprintf(&sb, "%s %s\n", f.Status, f.Path)
		}
		out.Diff = strings.TrimSpace(sb.String())
	}

	out.HasChanges = len(out.ChangedFiles) > 0 || out.CommitCount > 0 || out.Diff != ""
	return out
}

// CreateLinkedPR commits any uncommitted changes in workDir, pushes the branch, and opens (or reuses)
// a GitHub Pull Request using the official `gh` CLI.
func CreateLinkedPR(ctx context.Context, workDir, branch, title, body, commitMsg string, draft bool) (PRResult, error) {
	res := PRResult{
		RepoPath: workDir,
		Branch:   strings.TrimSpace(branch),
		Title:    title,
	}

	st := Status(ctx, workDir)
	if !st.IsGitRepo {
		res.Error = "Kein Git-Repository"
		return res, fmt.Errorf("not a git repository: %s", workDir)
	}
	if res.Branch == "" {
		res.Branch = st.Branch
	}
	cleanBranch, bErr := hbValidateBranchName(res.Branch, "branch")
	if bErr != nil {
		res.Error = bErr.Error()
		return res, bErr
	}
	res.Branch = cleanBranch

	ctx, unlock := LockRepo(ctx, workDir)
	defer unlock()

	// Stage and commit uncommitted changes if present
	if !st.Clean {
		if strings.TrimSpace(commitMsg) == "" {
			commitMsg = title
		}
		if _, err := runGitMutating(ctx, workDir, "add", "-A"); err != nil {
			res.Error = err.Error()
			return res, err
		}
		// Never commit temporary pipeline state files if unignored
		unstagePipelineDoneFiles(ctx, workDir)
		if _, err := runGitMutating(ctx, workDir, "commit", "-m", commitMsg); err != nil {
			// Ignore "nothing to commit" if only state files existed
			if !strings.Contains(strings.ToLower(err.Error()), "nothing to commit") {
				res.Error = err.Error()
				return res, err
			}
		}
	}

	// Push feature branch with upstream tracking
	if pushOut, err := runGitMutating(ctx, workDir, "push", "-u", "origin", res.Branch); err != nil {
		res.Error = fmt.Sprintf("git push fehlgeschlagen: %s", strings.TrimSpace(pushOut))
		return res, fmt.Errorf("%s: %w", res.Error, err)
	}

	// Check if gh CLI is installed
	if _, err := exec.LookPath("gh"); err != nil {
		res.Message = fmt.Sprintf("Branch %s gepusht (`gh` CLI nicht installiert — PR bitte auf GitHub öffnen)", res.Branch)
		return res, nil
	}

	// Reuse existing open PR if one already exists for this branch
	if existingURL, err := runGH(ctx, workDir, "pr", "view", res.Branch, "--json", "url", "-q", ".url"); err == nil && strings.HasPrefix(strings.TrimSpace(existingURL), "http") {
		res.URL = strings.TrimSpace(existingURL)
		res.Created = false
		res.Message = "Bestehender PR aktualisiert"
		return res, nil
	}

	args := []string{"pr", "create", "--head", res.Branch, "--title", title, "--body", body}
	if draft {
		args = append(args, "--draft")
	}
	prOut, err := runGH(ctx, workDir, args...)
	if err != nil {
		res.Error = fmt.Sprintf("gh pr create fehlgeschlagen: %s", strings.TrimSpace(prOut))
		return res, fmt.Errorf("%s: %w", res.Error, err)
	}

	for _, line := range strings.Split(strings.TrimSpace(prOut), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "http") {
			res.URL = strings.TrimSpace(line)
		}
	}
	res.Created = true
	res.Message = "GitHub-PR erstellt"
	return res, nil
}

func runGH(ctx context.Context, dir string, args ...string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "gh", args...)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(nil)
	cmd.Env = append(os.Environ(),
		"GH_PROMPT_DISABLED=1",
		"GIT_TERMINAL_PROMPT=0",
		"NO_COLOR=1",
	)
	out := NewLimitedBuffer(DefaultMaxGitOutputBytes)
	stderr := NewLimitedBuffer(DefaultMaxGitOutputBytes)
	cmd.Stdout = out
	cmd.Stderr = stderr
	err := cmd.Run()
	combined := strings.TrimSpace(out.String())
	if stderr.Len() > 0 {
		if combined != "" {
			combined += "\n"
		}
		combined += strings.TrimSpace(stderr.String())
	}
	if err != nil {
		return combined, err
	}
	return out.String(), nil
}
