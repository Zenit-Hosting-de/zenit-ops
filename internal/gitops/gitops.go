package gitops

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// CommitInfo summarizes a single git commit.
type CommitInfo struct {
	Hash    string `json:"hash"`
	Short   string `json:"short"`
	Subject string `json:"subject"`
	Body    string `json:"body,omitempty"`
	Author  string `json:"author"`
	Date    string `json:"date"`
}

// FileChange represents a single file entry from `git status --porcelain=v2`.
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

// literalPathspecEnv makes per-file commands match file names exactly (no glob/magic). Not set in RunGit
// globally because `git stash -u` relies on ":/" magic internally.
var literalPathspecEnv = []string{"GIT_LITERAL_PATHSPECS=1"}

func runGit(ctx context.Context, repoPath string, args ...string) (string, error) {
	res, err := RunGit(ctx, RunOptions{
		Dir:     repoPath,
		Timeout: DefaultGitTimeout,
		Env:     literalPathspecEnv,
	}, args...)
	if err != nil {
		return res.Combined(), err
	}
	return res.Stdout, nil
}

func runGitMutating(ctx context.Context, repoPath string, args ...string) (string, error) {
	res, err := RunGit(ctx, RunOptions{
		Dir:      repoPath,
		Timeout:  DefaultGitTimeout,
		Env:      literalPathspecEnv,
		Mutating: true,
	}, args...)
	if err != nil {
		return res.Combined(), err
	}
	return res.Stdout, nil
}

// Status inspects branch, status, last commit, and sanitized remote URL for repoPath
// using a single porcelain v2 NUL-delimited git status invocation.
func Status(ctx context.Context, repoPath string) RepoStatus {
	st := RepoStatus{
		ChangedFiles: []FileChange{},
	}
	dir := strings.TrimSpace(repoPath)
	if dir == "" {
		return st
	}
	info, statErr := os.Stat(dir)
	if statErr != nil || !info.IsDir() {
		return st
	}

	statusOut, err := runGit(ctx, dir, "status", "--porcelain=v2", "--branch", "-uall", "-z")
	if err != nil {
		st.IsGitRepo = false
		return st
	}
	st.IsGitRepo = true

	parsed := parsePorcelainV2Z(statusOut)
	st.Branch = parsed.Branch
	if st.Branch == "" {
		st.Branch = "main"
	}
	st.ChangedFiles = parsed.Files
	st.ShortStatus = strings.Join(parsed.ShortLines, "\n")
	st.Clean = len(st.ChangedFiles) == 0

	if remote, rErr := runGit(ctx, dir, "remote", "get-url", "origin"); rErr == nil {
		st.RemoteURL = SanitizeURL(remote)
	}

	if !parsed.Unborn {
		if logOut, lErr := runGit(ctx, dir, "log", "-1", "--pretty=format:%H%x1f%h%x1f%s%x1f%an%x1f%aI%x1f%b"); lErr == nil {
			parts := strings.SplitN(logOut, "\x1f", 6)
			if len(parts) == 6 {
				st.LastCommit = &CommitInfo{
					Hash:    strings.TrimSpace(parts[0]),
					Short:   strings.TrimSpace(parts[1]),
					Subject: strings.TrimRight(parts[2], "\r\n"),
					Author:  parts[3],
					Date:    strings.TrimSpace(parts[4]),
					Body:    strings.TrimSpace(parts[5]),
				}
			}
		}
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

// WIPCommit stages all changes (excluding ephemeral state/done_*.md files) and creates a WIP commit.
func WIPCommit(ctx context.Context, repoPath, message string) (ActionResult, error) {
	if strings.TrimSpace(message) == "" {
		message = fmt.Sprintf("wip: snapshot (%s)", time.Now().Format("2006-01-02 15:04"))
	}

	ctx, unlock := LockRepo(ctx, repoPath)
	defer unlock()

	if _, err := runGitMutating(ctx, repoPath, "add", "-A"); err != nil {
		return ActionResult{Action: "wip-commit", Success: false, Output: err.Error()}, err
	}

	// Unstage any ephemeral pipeline state/done_*.md marker files before committing.
	unstagePipelineDoneFiles(ctx, repoPath)

	// Without a fallback identity the commit fails on machines with no git user configured,
	// and callers that snapshot work before deleting a worktree would never clean up.
	out, err := runGitMutating(ctx, repoPath, append(IdentityFallbackArgs(ctx, repoPath), "commit", "-m", message)...)
	if err != nil {
		return ActionResult{Action: "wip-commit", Success: false, Output: out}, err
	}
	return ActionResult{Action: "wip-commit", Success: true, Output: strings.TrimSpace(out)}, nil
}

// IdentityFallbackArgs returns `-c user.name=…`/`-c user.email=…` pairs for whichever git
// identity fields are unset in repoPath, so commits work on machines without a git user.
func IdentityFallbackArgs(ctx context.Context, repoPath string) []string {
	var args []string
	if name, _ := runGit(ctx, repoPath, "config", "user.name"); strings.TrimSpace(name) == "" {
		args = append(args, "-c", "user.name=Zenit Ops")
	}
	if email, _ := runGit(ctx, repoPath, "config", "user.email"); strings.TrimSpace(email) == "" {
		args = append(args, "-c", "user.email=zenit-ops@local")
	}
	return args
}

// unstagePipelineDoneFiles removes any staged state/done_*.md files from the index.
func unstagePipelineDoneFiles(ctx context.Context, repoPath string) {
	stagedOut, err := runGit(ctx, repoPath, "diff", "--cached", "--name-only", "-z")
	if err != nil || stagedOut == "" {
		return
	}
	var doneFiles []string
	for _, entry := range strings.Split(stagedOut, "\x00") {
		if entry == "" {
			continue
		}
		norm := filepath.ToSlash(entry)
		if matched, mErr := path.Match("state/done_*.md", norm); mErr == nil && matched {
			doneFiles = append(doneFiles, entry)
		}
	}
	if len(doneFiles) == 0 {
		return
	}
	resetArgs := append([]string{"reset", "-q", "HEAD", "--"}, doneFiles...)
	if _, rErr := runGitMutating(ctx, repoPath, resetArgs...); rErr != nil {
		rmArgs := append([]string{"rm", "--cached", "-q", "--"}, doneFiles...)
		_, _ = runGitMutating(ctx, repoPath, rmArgs...)
	}
}

// Pull runs a non-interactive fast-forward git pull.
func Pull(ctx context.Context, repoPath string) (ActionResult, error) {
	out, err := runGitMutating(ctx, repoPath, "pull", "--ff-only")
	if err != nil {
		return ActionResult{Action: "pull", Success: false, Output: out}, err
	}
	return ActionResult{Action: "pull", Success: true, Output: strings.TrimSpace(out)}, nil
}

// Push runs a non-interactive git push.
func Push(ctx context.Context, repoPath string) (ActionResult, error) {
	out, err := runGitMutating(ctx, repoPath, "push")
	if err != nil {
		return ActionResult{Action: "push", Success: false, Output: out}, err
	}
	return ActionResult{Action: "push", Success: true, Output: strings.TrimSpace(out)}, nil
}

// ListTags returns git tags sorted by newest creation/commit date first, breaking same-second ties by descending version refname.
// Tags starting with '-' (only creatable by a hostile remote) are skipped.
func ListTags(ctx context.Context, repoPath string) ([]string, error) {
	out, err := runGit(ctx, repoPath, "tag", "--sort=-v:refname", "--sort=-creatordate")
	if err != nil {
		return []string{}, err
	}
	var tags []string
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "-") {
			tags = append(tags, t)
		}
	}
	if tags == nil {
		return []string{}, nil
	}
	return tags, nil
}

// CommitsSince returns commits from sinceTag..HEAD (or recent commits if sinceTag is empty),
// capturing commit bodies via safe record/field delimiters (%x1e / %x1f) so footers like BREAKING CHANGE: are preserved.
func CommitsSince(ctx context.Context, repoPath, sinceTag string, limit int) ([]CommitInfo, error) {
	if limit <= 0 {
		limit = 100
	}
	rangeArg := "HEAD"
	if tag := strings.TrimSpace(sinceTag); tag != "" {
		if strings.HasPrefix(tag, "-") || hbHasControlOrSpace(tag, false) {
			return nil, fmt.Errorf("invalid sinceTag %q", sinceTag)
		}
		// Prefer the tag when a branch has the same name, but keep SHAs and branches working.
		if !strings.HasPrefix(tag, "refs/") {
			if _, err := runGit(ctx, repoPath, "rev-parse", "--verify", "--quiet", "refs/tags/"+tag); err == nil {
				tag = "refs/tags/" + tag
			}
		}
		rangeArg = tag + "..HEAD"
	}
	out, err := runGit(ctx, repoPath, "log", fmt.Sprintf("-n%d", limit), "--pretty=format:%x1e%H%x1f%h%x1f%s%x1f%an%x1f%aI%x1f%b", rangeArg, "--")
	if err != nil {
		if strings.Contains(err.Error(), "does not have any commits yet") || strings.Contains(err.Error(), "unknown revision") {
			return []CommitInfo{}, nil
		}
		return nil, errors.New(err.Error())
	}
	var commits []CommitInfo
	for _, rec := range strings.Split(out, "\x1e") {
		if rec == "" {
			continue
		}
		parts := strings.SplitN(rec, "\x1f", 6)
		if len(parts) == 6 {
			commits = append(commits, CommitInfo{
				Hash:    strings.TrimSpace(parts[0]),
				Short:   strings.TrimSpace(parts[1]),
				Subject: strings.TrimRight(parts[2], "\r\n"),
				Author:  parts[3],
				Date:    strings.TrimSpace(parts[4]),
				Body:    strings.TrimSpace(parts[5]),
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
	if strings.HasPrefix(prefix, "-") || hbHasControlOrSpace(prefix, false) {
		return BranchResult{}, fmt.Errorf("invalid branch prefix: %q", prefix)
	}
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
	cleanTarget, valErr := hbValidateBranchName(target, "branch")
	if valErr != nil {
		return BranchResult{Branch: st.Branch, Message: valErr.Error()}, valErr
	}

	ctx, unlock := LockRepo(ctx, repoPath)
	defer unlock()

	if _, err := runGitMutating(ctx, repoPath, "checkout", "-b", cleanTarget); err == nil {
		return BranchResult{
			Branch:  cleanTarget,
			Created: true,
			Message: "Feature-Branch erstellt: " + cleanTarget,
		}, nil
	}
	// Branch may already exist -> switch to it
	if _, err := runGitMutating(ctx, repoPath, "checkout", cleanTarget, "--"); err != nil {
		return BranchResult{Branch: st.Branch, Message: err.Error()}, err
	}
	return BranchResult{
		Branch:  cleanTarget,
		Created: false,
		Message: "Auf bestehenden Feature-Branch gewechselt: " + cleanTarget,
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
		excerpt = TruncateUTF8(excerpt, 3200) + "\n... [API-Diff gekürzt]"
	}
	res.DiffExcerpt = excerpt
	return res
}
