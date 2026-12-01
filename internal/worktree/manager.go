package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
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
		if isProtectedPath(dataDir) || isProtectedPath(wsID) {
			return resp, config.ErrProtectedPath
		}
		managedBase = canonicalPath(filepath.Join(dataDir, "worktrees", sanitizeID(wsID)))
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

	if strings.TrimSpace(dataDir) == "" {
		return zero, errors.New("dataDir darf nicht leer sein")
	}
	if isProtectedPath(dataDir) || isProtectedPath(wsID) {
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

	managedBase := filepath.Join(dataDir, "worktrees", sanitizeID(wsID))
	targetPath := filepath.Join(managedBase, slug)

	if isProtectedPath(managedBase) || isProtectedPath(targetPath) {
		return zero, config.ErrProtectedPath
	}
	if !isSubpath(managedBase, targetPath) {
		return zero, errors.New("ungültiger Worktree-Zielpfad außerhalb des verwalteten Verzeichnisses")
	}

	if _, statErr := os.Stat(targetPath); statErr == nil {
		return zero, fmt.Errorf("Zielverzeichnis existiert bereits: %s", targetPath)
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return zero, fmt.Errorf("Zielverzeichnis konnte nicht geprüft werden: %w", statErr)
	}

	if err := os.MkdirAll(managedBase, 0o755); err != nil {
		return zero, fmt.Errorf("Worktree-Basisverzeichnis konnte nicht erstellt werden: %w", err)
	}

	var args []string
	if req.Existing {
		args = []string{"worktree", "add", targetPath, branch}
	} else {
		args = []string{"worktree", "add", "-b", branch, targetPath, baseRef}
	}

	if stdout, stderr, err := runGit(ctx, repoRoot, args...); err != nil {
		return zero, fmt.Errorf("git worktree add fehlgeschlagen: %w (%s)", err, combineOutput(stdout, stderr))
	}

	canonTarget := canonicalPath(targetPath)
	listResp, err := List(ctx, dataDir, wsID, repoRoot)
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

// Diff returns changed files, diff stat, and a bounded unified diff against HEAD
// for an existing Git worktree directory.
func Diff(ctx context.Context, wtPath string, maxBytes int) (DiffSummary, error) {
	summary := DiffSummary{
		ChangedFiles: []string{},
	}

	trimmed := strings.TrimSpace(wtPath)
	if trimmed == "" {
		return summary, errors.New("Worktree-Pfad darf nicht leer sein")
	}
	if isProtectedPath(trimmed) {
		return summary, config.ErrProtectedPath
	}

	info, err := os.Stat(trimmed)
	if err != nil {
		return summary, fmt.Errorf("Worktree-Verzeichnis existiert nicht: %w", err)
	}
	if !info.IsDir() {
		return summary, fmt.Errorf("Worktree-Pfad ist kein Verzeichnis: %s", trimmed)
	}

	canonWT := canonicalPath(trimmed)
	if isProtectedPath(canonWT) {
		return summary, config.ErrProtectedPath
	}

	// Validate that wtPath is an actual Git worktree root directory.
	if _, gitStatErr := os.Stat(filepath.Join(canonWT, ".git")); gitStatErr != nil {
		return summary, fmt.Errorf("Pfad ist kein gültiges Git-Worktree-Verzeichnis: %s", canonWT)
	}
	insideOut, stderr, err := runGit(ctx, canonWT, "rev-parse", "--is-inside-work-tree")
	if err != nil || strings.TrimSpace(insideOut) != "true" {
		return summary, fmt.Errorf("Pfad ist kein gültiger Git-Worktree: %s (%s)", canonWT, combineOutput(insideOut, stderr))
	}

	if maxBytes <= 0 {
		maxBytes = DefaultMaxDiffBytes
	}

	summary.Path = canonWT
	if branchOut, _, bErr := runGit(ctx, canonWT, "rev-parse", "--abbrev-ref", "HEAD"); bErr == nil {
		summary.Branch = strings.TrimSpace(branchOut)
	}

	statusOut, statusErrOut, err := runGit(ctx, canonWT, "status", "--porcelain")
	if err != nil {
		return summary, fmt.Errorf("git status fehlgeschlagen: %w (%s)", err, combineOutput(statusOut, statusErrOut))
	}
	for _, line := range splitNonEmptyLines(statusOut) {
		if len(line) < 4 {
			continue
		}
		filePath := strings.TrimSpace(line[3:])
		if filePath != "" {
			summary.ChangedFiles = append(summary.ChangedFiles, filePath)
		}
	}

	statOut, _, statErr := runGit(ctx, canonWT, "diff", "--stat", "HEAD")
	if statErr != nil {
		// Fallback for repositories without an initial commit (unborn HEAD).
		statOut, _, _ = runGit(ctx, canonWT, "diff", "--stat")
	}
	summary.Stat = strings.TrimSpace(statOut)

	diffOut, _, diffErr := runGit(ctx, canonWT, "diff", "HEAD")
	if diffErr != nil {
		diffOut, _, _ = runGit(ctx, canonWT, "diff")
	}

	if len(diffOut) > maxBytes {
		summary.Diff = truncateUTF8(diffOut, maxBytes)
		summary.Truncated = true
	} else {
		summary.Diff = diffOut
		summary.Truncated = false
	}

	return summary, nil
}

// Remove deletes a linked Git worktree. It strictly refuses to remove the main
// worktree or any protected Claude configuration path.
func Remove(ctx context.Context, repoPath, wtPath string, force bool) error {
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

	// Verify against git worktree list to catch any main worktree alias or symlink.
	if listResp, listErr := List(ctx, "", "", repoRoot); listErr == nil {
		for _, wt := range listResp.Worktrees {
			if wt.IsMain && canonicalPath(wt.Path) == canonWT {
				return errors.New("Haupt-Worktree darf nicht entfernt werden")
			}
		}
	}

	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	args = append(args, trimmedWT)

	if stdout, stderr, err := runGit(ctx, repoRoot, args...); err != nil {
		return fmt.Errorf("git worktree remove fehlgeschlagen: %w (%s)", err, combineOutput(stdout, stderr))
	}
	return nil
}

// Prune cleans up stale administrative metadata for deleted worktrees.
func Prune(ctx context.Context, repoPath string) (string, error) {
	repoRoot, err := resolveRepoRoot(ctx, repoPath)
	if err != nil {
		return "", err
	}

	stdout, stderr, err := runGit(ctx, repoRoot, "worktree", "prune", "-v")
	combined := combineOutput(stdout, stderr)
	if err != nil {
		return combined, fmt.Errorf("git worktree prune fehlgeschlagen: %w (%s)", err, combined)
	}
	return combined, nil
}

// MergeIntoMain safely merges sourceBranch into the currently checked-out main
// branch of repoPath using --no-ff. It refuses to run if repoPath has uncommitted
// changes and automatically runs `git merge --abort` on conflicts so the main
// repository is never left in a half-merged state.
func MergeIntoMain(ctx context.Context, repoPath, sourceBranch string) (MergeResult, error) {
	res := MergeResult{
		SourceBranch: strings.TrimSpace(sourceBranch),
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

	commitMsg := fmt.Sprintf("Merge worktree branch %s", validatedSource)
	mergeOut, mergeErrOut, mergeErr := runGit(ctx, repoRoot, "merge", "--no-ff", validatedSource, "-m", commitMsg)
	combined := combineOutput(mergeOut, mergeErrOut)
	res.Output = combined

	if mergeErr != nil {
		inProgress := false
		if _, _, mhErr := runGit(ctx, repoRoot, "rev-parse", "-q", "--verify", "MERGE_HEAD"); mhErr == nil {
			inProgress = true
		}
		if inProgress || strings.Contains(strings.ToUpper(combined), "CONFLICT") {
			_, _, _ = runGit(ctx, repoRoot, "merge", "--abort")
			msg := fmt.Sprintf("Merge-Konflikt beim Zusammenführen von %q in %q — Merge wurde automatisch abgebrochen, Haupt-Repository bleibt sauber", validatedSource, targetBranch)
			res.Message = msg
			return res, fmt.Errorf("%s: %s", msg, combined)
		}

		// Best-effort abort in case git left partial merge state on another error.
		_, _, _ = runGit(ctx, repoRoot, "merge", "--abort")
		msg := fmt.Sprintf("Merge von %q in %q fehlgeschlagen", validatedSource, targetBranch)
		res.Message = msg
		return res, fmt.Errorf("%s: %w (%s)", msg, mergeErr, combined)
	}

	if shaOut, _, shaErr := runGit(ctx, repoRoot, "rev-parse", "HEAD"); shaErr == nil {
		res.CommitSHA = strings.TrimSpace(shaOut)
	}
	res.Merged = true
	res.Message = fmt.Sprintf("Branch %q erfolgreich in %q gemergt", validatedSource, targetBranch)
	return res, nil
}

// --- Internal helpers ---

func resolveRepoRoot(ctx context.Context, repoPath string) (string, error) {
	trimmed := strings.TrimSpace(repoPath)
	if trimmed == "" {
		return "", errors.New("Repository-Pfad darf nicht leer sein")
	}
	if strings.HasPrefix(trimmed, "-") {
		return "", errors.New("ungültiger Repository-Pfad: führendes '-' ist nicht erlaubt")
	}
	if isProtectedPath(trimmed) {
		return "", config.ErrProtectedPath
	}

	info, err := os.Stat(trimmed)
	if err != nil {
		return "", fmt.Errorf("Repository-Pfad existiert nicht: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("Repository-Pfad ist kein Verzeichnis: %s", trimmed)
	}

	canon := canonicalPath(trimmed)
	if isProtectedPath(canon) {
		return "", config.ErrProtectedPath
	}

	stdout, stderr, err := runGit(ctx, canon, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("kein gültiges Git-Repository (%s): %w (%s)", canon, err, combineOutput(stdout, stderr))
	}
	root := strings.TrimSpace(stdout)
	if root == "" {
		return "", fmt.Errorf("Git-Repository-Wurzelverzeichnis konnte nicht ermittelt werden: %s", canon)
	}
	if isProtectedPath(root) {
		return "", config.ErrProtectedPath
	}
	return root, nil
}

func runGit(ctx context.Context, dir string, args ...string) (string, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx := ctx
	var cancel context.CancelFunc
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		runCtx, cancel = context.WithTimeout(ctx, defaultGitTimeout)
		defer cancel()
	}

	fullArgs := make([]string, 0, len(args)+2)
	fullArgs = append(fullArgs, "-C", dir)
	fullArgs = append(fullArgs, args...)

	cmd := exec.CommandContext(runCtx, "git", fullArgs...)
	cmd.Stdin = strings.NewReader("")
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"LC_ALL=C",
	)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.String(), stderr.String(), err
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
	if statusOut, _, err := runGit(ctx, wt.Path, "status", "--porcelain"); err == nil {
		for _, line := range splitNonEmptyLines(statusOut) {
			if strings.HasPrefix(line, "??") {
				wt.Untracked++
			}
			wt.DirtyCount++
		}
	}

	if revOut, _, err := runGit(ctx, wt.Path, "rev-list", "--left-right", "--count", "HEAD...@{u}"); err == nil {
		fields := strings.Fields(strings.TrimSpace(revOut))
		if len(fields) == 2 {
			if ahead, convErr := strconv.Atoi(fields[0]); convErr == nil {
				wt.Ahead = ahead
			}
			if behind, convErr := strconv.Atoi(fields[1]); convErr == nil {
				wt.Behind = behind
			}
		}
	}

	if logOut, _, err := runGit(ctx, wt.Path, "log", "-1", "--pretty=%s"); err == nil {
		wt.LastCommitMsg = strings.TrimSpace(logOut)
	}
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

func sanitizeID(id string) string {
	id = strings.TrimSpace(id)
	if id == "" {
		return "global"
	}
	var sb strings.Builder
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			sb.WriteRune(r)
		} else {
			sb.WriteByte('_')
		}
	}
	out := strings.TrimLeft(sb.String(), "-.")
	if out == "" || isProtectedPath(out) {
		return "global"
	}
	return out
}

func sanitizeSlug(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("Worktree-Name darf nicht leer sein")
	}
	if isProtectedPath(trimmed) {
		return "", config.ErrProtectedPath
	}
	if strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, ".") {
		return "", fmt.Errorf("ungültiger Worktree-Name %q: darf nicht mit '-' oder '.' beginnen", raw)
	}
	if strings.Contains(trimmed, "..") || strings.ContainsAny(trimmed, "/\\") {
		return "", fmt.Errorf("ungültiger Worktree-Name %q: Pfadsegmente und '..' sind nicht erlaubt", raw)
	}
	if hasShellMeta(trimmed) {
		return "", fmt.Errorf("ungültiger Worktree-Name %q: enthält unerlaubte Zeichen", raw)
	}

	lower := strings.ToLower(trimmed)
	var sb strings.Builder
	lastDash := false
	for _, r := range lower {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			sb.WriteRune(r)
			lastDash = false
		case r == '-' || r == '_' || r == ' ' || r == '.':
			if !lastDash && sb.Len() > 0 {
				sb.WriteByte('-')
				lastDash = true
			}
		default:
			return "", fmt.Errorf("ungültiger Worktree-Name %q: Zeichen %q ist nicht erlaubt", raw, r)
		}
		if sb.Len() >= maxSlugLength {
			break
		}
	}

	slug := strings.Trim(sb.String(), "-")
	if slug == "" {
		return "", fmt.Errorf("ungültiger Worktree-Name %q: ergibt keinen gültigen Slug", raw)
	}
	if isProtectedPath(slug) {
		return "", config.ErrProtectedPath
	}
	return slug, nil
}

func validateBranchName(branch string) (string, error) {
	return validateGitRef(branch, "Branch-Name")
}

func validateRef(ref string) (string, error) {
	return validateGitRef(ref, "Git-Ref")
}

func validateGitRef(ref, label string) (string, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return "", fmt.Errorf("%s darf nicht leer sein", label)
	}
	if isProtectedPath(trimmed) {
		return "", config.ErrProtectedPath
	}
	if strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, ".") {
		return "", fmt.Errorf("ungültiger %s %q: darf nicht mit '-', '/' oder '.' beginnen", label, ref)
	}
	if strings.HasSuffix(trimmed, "/") || strings.HasSuffix(trimmed, ".") || strings.HasSuffix(strings.ToLower(trimmed), ".lock") {
		return "", fmt.Errorf("ungültiger %s %q: ungültige Endung", label, ref)
	}
	if strings.Contains(trimmed, "..") || strings.Contains(trimmed, "//") || strings.Contains(trimmed, "/.") || strings.Contains(trimmed, "@{") {
		return "", fmt.Errorf("ungültiger %s %q: enthält unerlaubte Sequenz", label, ref)
	}
	if hasShellMeta(trimmed) {
		return "", fmt.Errorf("ungültiger %s %q: enthält unerlaubte Zeichen", label, ref)
	}

	for _, r := range trimmed {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '/' || r == '-') {
			return "", fmt.Errorf("ungültiger %s %q: Zeichen %q ist nicht erlaubt", label, ref, r)
		}
	}

	for _, seg := range strings.Split(trimmed, "/") {
		if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, ".") || isProtectedPath(seg) {
			return "", fmt.Errorf("ungültiger %s %q: ungültiges Pfadsegment %q", label, ref, seg)
		}
	}

	return trimmed, nil
}

func hasShellMeta(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
		switch r {
		case ';', '&', '|', '`', '$', '(', ')', '<', '>', '\\', '"', '\'', '*', '?', '[', ']', '{', '}', '!', '~', '^', ':':
			return true
		}
	}
	return false
}

func isProtectedPath(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	if config.IsProtectedClaudePath(trimmed) {
		return true
	}
	slash := filepath.ToSlash(filepath.Clean(trimmed))
	if config.IsProtectedClaudePath(slash + "/") {
		return true
	}
	if base := filepath.Base(slash); base != "" && base != "." && base != "/" {
		if config.IsProtectedClaudePath(base) {
			return true
		}
	}
	return false
}

// canonicalPath resolves symlinks on p or on its deepest existing ancestor so
// comparisons remain consistent even before target directories are created.
func canonicalPath(p string) string {
	abs, err := filepath.Abs(strings.TrimSpace(p))
	if err != nil {
		return filepath.Clean(p)
	}
	if realPath, err := filepath.EvalSymlinks(abs); err == nil {
		return filepath.Clean(realPath)
	}

	// Walk up until we find an existing ancestor, resolve symlinks there, and re-join.
	var suffix []string
	cur := abs
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(abs)
		}
		suffix = append([]string{filepath.Base(cur)}, suffix...)
		cur = parent
		if realParent, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{realParent}, suffix...)
			return filepath.Clean(filepath.Join(parts...))
		}
	}
}

func isSubpath(base, target string) bool {
	canonBase := canonicalPath(base)
	canonTarget := canonicalPath(target)
	rel, err := filepath.Rel(canonBase, canonTarget)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	if maxBytes <= 0 {
		return ""
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
