package gitops

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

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
	LayerID      string       `json:"layerId"`
	LayerName    string       `json:"layerName"`
	Role         string       `json:"role,omitempty"`
	RepoPath     string       `json:"repoPath"`
	WorkDir      string       `json:"workDir"`
	UsingWorktree bool        `json:"usingWorktree"`
	Branch       string       `json:"branch"`
	BaseBranch   string       `json:"baseBranch,omitempty"`
	CommitCount  int          `json:"commitCount"`
	ChangedFiles []FileChange `json:"changedFiles"`
	DiffStat     string       `json:"diffStat,omitempty"`
	Diff         string       `json:"diff,omitempty"`
	HasChanges   bool         `json:"hasChanges"`
	PRURL        string       `json:"prUrl,omitempty"`
	Error        string       `json:"error,omitempty"`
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

	prefix := strings.TrimSpace(branchPrefix)
	if prefix == "" {
		prefix = "feat/agent-"
	}
	safeSuffix := sanitizeBranchSuffix(suffix)
	targetBranch := prefix + safeSuffix
	res.Branch = targetBranch

	if err := os.MkdirAll(worktreeBaseDir, 0o755); err != nil {
		return res, fmt.Errorf("create worktree base dir: %w", err)
	}
	wtRoot := filepath.Join(worktreeBaseDir, safeSuffix)
	res.WorktreeRoot = wtRoot
	if relSubdir != "" {
		res.WorkDir = filepath.Join(wtRoot, relSubdir)
	} else {
		res.WorkDir = wtRoot
	}

	// If worktree already exists from an earlier step/retry in the same run, reuse it cleanly
	if info, statErr := os.Stat(wtRoot); statErr == nil && info.IsDir() {
		if _, gErr := runGit(ctx, wtRoot, "rev-parse", "--is-inside-work-tree"); gErr == nil {
			linkWorktreeDependencies(ctx, repoRoot, wtRoot)
			res.Reused = true
			res.Message = fmt.Sprintf("Isolierten Worktree wiederverwendet: %s (Branch %s)", wtRoot, targetBranch)
			return res, nil
		}
		_ = os.RemoveAll(wtRoot)
	}

	// Prune any stale worktree metadata first
	_, _ = runGit(ctx, repoRoot, "worktree", "prune")

	// Check if target branch already exists in git
	if _, revErr := runGit(ctx, repoRoot, "rev-parse", "--verify", "refs/heads/"+targetBranch); revErr == nil {
		if _, addErr := runGit(ctx, repoRoot, "worktree", "add", wtRoot, targetBranch); addErr != nil {
			return res, fmt.Errorf("git worktree add existing branch: %w", addErr)
		}
	} else {
		if _, addErr := runGit(ctx, repoRoot, "worktree", "add", "-b", targetBranch, wtRoot, "HEAD"); addErr != nil {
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
		// Only link if git ignores this path so git status stays completely clean
		if _, ignErr := runGit(ctx, wtRoot, "check-ignore", "-q", filepath.ToSlash(rel)); ignErr != nil {
			continue
		}
		_ = os.Symlink(src, dst)
	}
}

// RemoveWorktree removes an isolated worktree directory cleanly without touching the main repo.
func RemoveWorktree(ctx context.Context, repoPath, worktreeRoot string) error {
	if strings.TrimSpace(worktreeRoot) == "" {
		return nil
	}
	// Unlink any auto-linked dependency symlinks before removal
	for _, rel := range []string{"node_modules", filepath.Join("frontend", "node_modules"), filepath.Join("web", "node_modules")} {
		dst := filepath.Join(worktreeRoot, rel)
		if info, err := os.Lstat(dst); err == nil && info.Mode()&os.ModeSymlink != 0 {
			_ = os.Remove(dst)
		}
	}
	if _, err := runGit(ctx, repoPath, "worktree", "remove", "--force", worktreeRoot); err != nil {
		// Fallback removal if git metadata was already pruned
		_ = os.RemoveAll(worktreeRoot)
	}
	_, _ = runGit(ctx, repoPath, "worktree", "prune")
	return nil
}

// InspectReviewDiff collects all changes made in workDir (uncommitted files plus commits ahead of baseBranch).
func InspectReviewDiff(ctx context.Context, workDir, baseBranch string) LayerReviewDiff {
	out := LayerReviewDiff{
		WorkDir:      workDir,
		BaseBranch:   strings.TrimSpace(baseBranch),
		ChangedFiles: []FileChange{},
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
		if cntOut, err := runGit(ctx, workDir, "rev-list", "--count", out.BaseBranch+"..HEAD"); err == nil {
			var n int
			_, _ = fmt.Sscanf(strings.TrimSpace(cntOut), "%d", &n)
			out.CommitCount = n
		}
		if out.CommitCount > 0 {
			compareRef = out.BaseBranch
			if nameStatus, err := runGit(ctx, workDir, "diff", "--name-status", out.BaseBranch+"...HEAD"); err == nil {
				for _, line := range strings.Split(strings.TrimSpace(nameStatus), "\n") {
					fields := strings.Fields(line)
					if len(fields) >= 2 {
						p := fields[len(fields)-1]
						if !seen[p] {
							seen[p] = true
							out.ChangedFiles = append(out.ChangedFiles, FileChange{
								Status: fields[0],
								Path:   p,
							})
						}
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
	if statOut, err := runGit(ctx, workDir, "diff", "--stat", diffTarget); err == nil {
		out.DiffStat = strings.TrimSpace(statOut)
	}
	if diffOut, err := runGit(ctx, workDir, "diff", diffTarget); err == nil {
		trimmed := strings.TrimSpace(diffOut)
		if len(trimmed) > 24000 {
			trimmed = trimmed[:24000] + "\n... [Diff gekürzt auf 24 KB]"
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
		Branch:   branch,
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

	// Stage and commit uncommitted changes if present
	if !st.Clean {
		if strings.TrimSpace(commitMsg) == "" {
			commitMsg = title
		}
		if _, err := runGit(ctx, workDir, "add", "-A"); err != nil {
			res.Error = err.Error()
			return res, err
		}
		// Never commit temporary pipeline state files if unignored
		_, _ = runGit(ctx, workDir, "reset", "HEAD", "--", "state/done_*.md")
		if _, err := runGit(ctx, workDir, "commit", "-m", commitMsg); err != nil {
			// Ignore "nothing to commit" if only state files existed
			if !strings.Contains(strings.ToLower(err.Error()), "nothing to commit") {
				res.Error = err.Error()
				return res, err
			}
		}
	}

	// Push feature branch with upstream tracking
	if pushOut, err := runGit(ctx, workDir, "push", "-u", "origin", res.Branch); err != nil {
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
	cmd.Stdin = strings.NewReader("")
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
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
