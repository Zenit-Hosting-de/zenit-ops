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
	"time"
)

// CommitInfo summarizes a single git commit.
type CommitInfo struct {
	Hash    string `json:"hash"`
	Short   string `json:"short"`
	Subject string `json:"subject"`
	Author  string `json:"author"`
	Date    string `json:"date"`
}

// FileChange represents a single file entry from `git status -s` or `git status --porcelain=v1`.
type FileChange struct {
	Status         string `json:"status,omitempty"`
	Path           string `json:"path"`
	OldPath        string `json:"oldPath,omitempty"`
	IndexStatus    string `json:"indexStatus,omitempty"`    // "M","A","D","R","C","U","?"," "
	WorktreeStatus string `json:"worktreeStatus,omitempty"` // "M","D","U","?"," "
	Staged         bool   `json:"staged,omitempty"`
	Unstaged       bool   `json:"unstaged,omitempty"`
	Untracked      bool   `json:"untracked,omitempty"`
	Conflicted     bool   `json:"conflicted,omitempty"`
}

// RepoStatus summarizes live git state for a workspace.
type RepoStatus struct {
	IsGitRepo    bool         `json:"isGitRepo"`
	Branch       string       `json:"branch"`
	LastCommit   *CommitInfo  `json:"lastCommit,omitempty"`
	ShortStatus  string       `json:"shortStatus"`
	ChangedFiles []FileChange `json:"changedFiles"`
	Clean        bool         `json:"clean"`
	RemoteURL    string       `json:"remoteUrl,omitempty"`
	Error        string       `json:"error,omitempty"`
}

// ActionResult reports the output of a git quick action (WIP commit, pull, push).
type ActionResult struct {
	Action  string `json:"action"`
	Success bool   `json:"success"`
	Output  string `json:"output"`
}

func runGit(ctx context.Context, repoPath string, args ...string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	cmd := exec.CommandContext(runCtx, "git", args...)
	cmd.Dir = repoPath
	cmd.Stdin = strings.NewReader("")
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
	)
	var out bytes.Buffer
	var stderr bytes.Buffer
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
		return combined, fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, combined)
	}
	return out.String(), nil
}

// Status inspects branch, status -s, last commit, and remote for repoPath.
func Status(ctx context.Context, repoPath string) RepoStatus {
	st := RepoStatus{
		ChangedFiles: []FileChange{},
	}
	if _, err := os.Stat(filepath.Join(repoPath, ".git")); err != nil {
		// Also check inside worktree / nested git repo
		if _, err2 := runGit(ctx, repoPath, "rev-parse", "--is-inside-work-tree"); err2 != nil {
			st.IsGitRepo = false
			return st
		}
	}
	st.IsGitRepo = true

	if branch, err := runGit(ctx, repoPath, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
		st.Branch = strings.TrimSpace(branch)
	} else {
		// Unborn branch (no commits yet)
		if sym, err2 := runGit(ctx, repoPath, "symbolic-ref", "--short", "HEAD"); err2 == nil {
			st.Branch = strings.TrimSpace(sym)
		} else {
			st.Branch = "main"
		}
	}

	if remote, err := runGit(ctx, repoPath, "remote", "get-url", "origin"); err == nil {
		st.RemoteURL = strings.TrimSpace(remote)
	}

	if logOut, err := runGit(ctx, repoPath, "log", "-1", "--pretty=format:%H%x1f%h%x1f%s%x1f%an%x1f%aI"); err == nil {
		parts := strings.Split(strings.TrimSpace(logOut), "\x1f")
		if len(parts) == 5 {
			st.LastCommit = &CommitInfo{
				Hash:    parts[0],
				Short:   parts[1],
				Subject: parts[2],
				Author:  parts[3],
				Date:    parts[4],
			}
		}
	}

	if statusOut, err := runGit(ctx, repoPath, "status", "-s"); err == nil {
		st.ShortStatus = strings.TrimRight(statusOut, "\n")
		for _, line := range strings.Split(st.ShortStatus, "\n") {
			if len(line) < 4 {
				continue
			}
			code := strings.TrimSpace(line[:2])
			path := strings.TrimSpace(line[3:])
			st.ChangedFiles = append(st.ChangedFiles, FileChange{
				Status: code,
				Path:   path,
			})
		}
		st.Clean = len(st.ChangedFiles) == 0
	} else {
		st.Error = err.Error()
	}

	return st
}

// Diff returns the unified diff for the repo or an optional single file.
func Diff(ctx context.Context, repoPath, filePath string) (string, error) {
	args := []string{"diff", "HEAD"}
	if strings.TrimSpace(filePath) != "" {
		args = append(args, "--", filePath)
	}
	out, err := runGit(ctx, repoPath, args...)
	if err != nil {
		// Fallback for repos without HEAD yet
		argsNoHead := []string{"diff"}
		if strings.TrimSpace(filePath) != "" {
			argsNoHead = append(argsNoHead, "--", filePath)
		}
		out2, err2 := runGit(ctx, repoPath, argsNoHead...)
		if err2 != nil {
			return "", err2
		}
		return out2, nil
	}
	return out, nil
}

// WIPCommit stages all changes and creates a WIP commit.
func WIPCommit(ctx context.Context, repoPath, message string) (ActionResult, error) {
	if strings.TrimSpace(message) == "" {
		message = fmt.Sprintf("wip: snapshot (%s)", time.Now().Format("2006-01-02 15:04"))
	}
	if _, err := runGit(ctx, repoPath, "add", "-A"); err != nil {
		return ActionResult{Action: "wip-commit", Success: false, Output: err.Error()}, err
	}
	out, err := runGit(ctx, repoPath, "commit", "-m", message)
	if err != nil {
		return ActionResult{Action: "wip-commit", Success: false, Output: out}, err
	}
	return ActionResult{Action: "wip-commit", Success: true, Output: strings.TrimSpace(out)}, nil
}

// Pull runs a non-interactive fast-forward git pull.
func Pull(ctx context.Context, repoPath string) (ActionResult, error) {
	out, err := runGit(ctx, repoPath, "pull", "--ff-only")
	if err != nil {
		return ActionResult{Action: "pull", Success: false, Output: out}, err
	}
	return ActionResult{Action: "pull", Success: true, Output: strings.TrimSpace(out)}, nil
}

// Push runs a non-interactive git push.
func Push(ctx context.Context, repoPath string) (ActionResult, error) {
	out, err := runGit(ctx, repoPath, "push")
	if err != nil {
		return ActionResult{Action: "push", Success: false, Output: out}, err
	}
	return ActionResult{Action: "push", Success: true, Output: strings.TrimSpace(out)}, nil
}

// ListTags returns git tags sorted by newest creation/commit date first, breaking same-second ties by descending version refname.
func ListTags(ctx context.Context, repoPath string) ([]string, error) {
	out, err := runGit(ctx, repoPath, "tag", "--sort=-v:refname", "--sort=-creatordate")
	if err != nil {
		return []string{}, err
	}
	var tags []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if t := strings.TrimSpace(line); t != "" {
			tags = append(tags, t)
		}
	}
	if tags == nil {
		return []string{}, nil
	}
	return tags, nil
}

// CommitsSince returns commits from sinceTag..HEAD (or recent commits if sinceTag is empty).
func CommitsSince(ctx context.Context, repoPath, sinceTag string, limit int) ([]CommitInfo, error) {
	if limit <= 0 {
		limit = 100
	}
	rangeArg := "HEAD"
	if strings.TrimSpace(sinceTag) != "" {
		rangeArg = fmt.Sprintf("%s..HEAD", strings.TrimSpace(sinceTag))
	}
	out, err := runGit(ctx, repoPath, "log", rangeArg, fmt.Sprintf("-n%d", limit), "--pretty=format:%H%x1f%h%x1f%s%x1f%an%x1f%aI")
	if err != nil {
		if strings.Contains(err.Error(), "does not have any commits yet") || strings.Contains(err.Error(), "unknown revision") {
			return []CommitInfo{}, nil
		}
		return nil, errors.New(err.Error())
	}
	var commits []CommitInfo
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		parts := strings.Split(line, "\x1f")
		if len(parts) == 5 {
			commits = append(commits, CommitInfo{
				Hash:    parts[0],
				Short:   parts[1],
				Subject: parts[2],
				Author:  parts[3],
				Date:    parts[4],
			})
		}
	}
	if commits == nil {
		return []CommitInfo{}, nil
	}
	return commits, nil
}

// BranchResult reports the outcome of EnsureFeatureBranch before an ephemeral pipeline session.
type BranchResult struct {
	Branch       string `json:"branch"`
	Created      bool   `json:"created"`
	DirtyWarning bool   `json:"dirtyWarning"`
	Message      string `json:"message,omitempty"`
}

// EnsureFeatureBranch switches to or creates a feature branch with the given prefix
// so main/master stays protected. If the working tree is dirty, it preserves work and returns a warning.
func EnsureFeatureBranch(ctx context.Context, repoPath, prefix, suffix string) (BranchResult, error) {
	prefix = strings.TrimSpace(prefix)
	st := Status(ctx, repoPath)
	if !st.IsGitRepo {
		return BranchResult{Message: "kein Git-Repository"}, nil
	}
	if prefix == "" {
		return BranchResult{
			Branch:       st.Branch,
			DirtyWarning: !st.Clean,
		}, nil
	}

	// Already on a feature branch matching the prefix
	if strings.HasPrefix(st.Branch, prefix) {
		return BranchResult{
			Branch:       st.Branch,
			DirtyWarning: !st.Clean,
			Message:      "bereits auf Feature-Branch " + st.Branch,
		}, nil
	}

	// Never blindly checkout over a dirty working tree
	if !st.Clean {
		return BranchResult{
			Branch:       st.Branch,
			DirtyWarning: true,
			Message:      fmt.Sprintf("Working Tree auf Branch %s ist dirty — Auto-Branch %s übersprungen", st.Branch, prefix),
		}, nil
	}

	target := prefix + sanitizeBranchSuffix(suffix)
	if _, err := runGit(ctx, repoPath, "checkout", "-b", target); err == nil {
		return BranchResult{
			Branch:  target,
			Created: true,
			Message: "Feature-Branch erstellt: " + target,
		}, nil
	}
	// Branch may already exist -> switch to it
	if _, err := runGit(ctx, repoPath, "checkout", target); err != nil {
		return BranchResult{Branch: st.Branch, Message: err.Error()}, err
	}
	return BranchResult{
		Branch:  target,
		Created: false,
		Message: "Auf bestehenden Feature-Branch gewechselt: " + target,
	}, nil
}

func sanitizeBranchSuffix(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var sb strings.Builder
	lastDash := false
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			sb.WriteRune(r)
			lastDash = false
		} else if !lastDash && sb.Len() > 0 {
			sb.WriteByte('-')
			lastDash = true
		}
		if sb.Len() >= 36 {
			break
		}
	}
	out := strings.Trim(sb.String(), "-")
	if out == "" {
		return "session"
	}
	return out
}

// ContractDiffResult summarizes detected API/contract file changes in a repository.
type ContractDiffResult struct {
	HasContractChange bool     `json:"hasContractChange"`
	ChangedFiles      []string `json:"changedFiles"`
	DiffExcerpt       string   `json:"diffExcerpt"`
}

// ContractDiff inspects working-tree and HEAD changes in repoPath and extracts a compact
// unified diff limited strictly to contractFile and files matching watchPatterns.
// This lets downstream repos (e.g. Frontend) receive exact API changes from Backend
// without exposing unrelated internal source code.
func ContractDiff(ctx context.Context, repoPath, contractFile string, watchPatterns []string) ContractDiffResult {
	res := ContractDiffResult{
		ChangedFiles: []string{},
	}
	st := Status(ctx, repoPath)
	if !st.IsGitRepo {
		return res
	}

	// Build normalized match patterns
	patterns := make([]string, 0, len(watchPatterns)+1)
	if cf := strings.TrimSpace(contractFile); cf != "" {
		patterns = append(patterns, strings.ToLower(filepath.ToSlash(cf)))
	}
	for _, p := range watchPatterns {
		if v := strings.ToLower(strings.TrimSpace(filepath.ToSlash(p))); v != "" {
			patterns = append(patterns, v)
		}
	}
	if len(patterns) == 0 {
		patterns = []string{"contracts.md", "openapi", "swagger", "api/", "dto/", "routes/", "schema"}
	}

	matchesPattern := func(path string) bool {
		lp := strings.ToLower(filepath.ToSlash(strings.TrimSpace(path)))
		for _, pat := range patterns {
			if lp == pat || strings.Contains(lp, pat) {
				return true
			}
		}
		return false
	}

	// Collect changed files from working tree (git status -s)
	seen := make(map[string]bool)
	for _, fc := range st.ChangedFiles {
		if matchesPattern(fc.Path) && !seen[fc.Path] {
			seen[fc.Path] = true
			res.ChangedFiles = append(res.ChangedFiles, fc.Path)
		}
	}

	// Also inspect the latest commit diff if working tree is clean (agent may have committed!)
	usedLastCommit := false
	if len(res.ChangedFiles) == 0 {
		if namesOut, err := runGit(ctx, repoPath, "diff-tree", "--no-commit-id", "--name-only", "-r", "HEAD"); err == nil {
			for _, line := range strings.Split(strings.TrimSpace(namesOut), "\n") {
				f := strings.TrimSpace(line)
				if f != "" && matchesPattern(f) && !seen[f] {
					seen[f] = true
					res.ChangedFiles = append(res.ChangedFiles, f)
					usedLastCommit = true
				}
			}
		}
	}

	if len(res.ChangedFiles) == 0 {
		return res
	}
	res.HasContractChange = true

	var diffBuf strings.Builder
	for _, f := range res.ChangedFiles {
		var chunk string
		if usedLastCommit {
			if out, err := runGit(ctx, repoPath, "show", "--format=", "HEAD", "--", f); err == nil {
				chunk = out
			}
		} else {
			if out, err := Diff(ctx, repoPath, f); err == nil && strings.TrimSpace(out) != "" {
				chunk = out
			} else if raw, err := os.ReadFile(filepath.Join(repoPath, f)); err == nil {
				// Untracked newly created API/contract file
				chunk = fmt.Sprintf("+++ new file: %s\n%s\n", f, string(raw))
			}
		}
		if strings.TrimSpace(chunk) != "" {
			diffBuf.WriteString(chunk)
			diffBuf.WriteString("\n")
		}
		if diffBuf.Len() >= 3200 {
			break
		}
	}

	excerpt := strings.TrimSpace(diffBuf.String())
	if len(excerpt) > 3200 {
		excerpt = excerpt[:3200] + "\n... [API-Diff gekürzt]"
	}
	res.DiffExcerpt = excerpt
	return res
}
