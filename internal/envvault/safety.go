package envvault

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

// --- Security & path validation helpers ---

func resolveSafeEnvTarget(repoPath, targetFile string) (string, string, error) {
	_, relTarget, absTarget, err := resolveSafeEnvTargetInRoot(repoPath, targetFile)
	return relTarget, absTarget, err
}

func resolveSafeEnvTargetInRoot(repoPath, targetFile string) (string, string, string, error) {
	if strings.TrimSpace(repoPath) == "" {
		return "", "", "", errors.New("repoPath is required")
	}
	if config.IsProtectedPath(repoPath) {
		return "", "", "", config.ErrProtectedPath
	}

	absRepo, err := filepath.Abs(repoPath)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve repo path: %w", err)
	}
	info, err := os.Stat(absRepo)
	if err != nil || !info.IsDir() {
		return "", "", "", fmt.Errorf("repository directory does not exist: %s", repoPath)
	}
	realRepo, err := filepath.EvalSymlinks(absRepo)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve repo symlinks: %w", err)
	}
	realRepo = filepath.Clean(realRepo)

	rawTarget := strings.TrimSpace(targetFile)
	if rawTarget == "" {
		rawTarget = ".env"
	}
	if filepath.IsAbs(rawTarget) {
		return "", "", "", fmt.Errorf("targetFile must be a relative path inside repository: %q", targetFile)
	}

	// Normalize separators and check traversal before joining.
	slashTarget := filepath.ToSlash(rawTarget)
	for _, seg := range strings.Split(slashTarget, "/") {
		if seg == ".." {
			return "", "", "", fmt.Errorf("path traversal rejected in targetFile: %q", targetFile)
		}
	}

	cleanRel := filepath.Clean(rawTarget)
	if cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return "", "", "", fmt.Errorf("path traversal rejected in targetFile: %q", targetFile)
	}
	parentRel := filepath.ToSlash(filepath.Dir(cleanRel))
	if parentRel != "." && (config.IsProtectedPath(parentRel) || config.IsProtectedPath(parentRel+"/")) {
		return "", "", "", config.ErrProtectedPath
	}

	base := filepath.Base(cleanRel)
	if !isLocalEnvFilename(base) {
		return "", "", "", fmt.Errorf("refusing to write non-local or example file %q: target must be a local .env* file (never .env.example)", cleanRel)
	}

	absTarget := filepath.Clean(filepath.Join(realRepo, cleanRel))
	if !strings.HasPrefix(absTarget, realRepo+string(filepath.Separator)) {
		return "", "", "", fmt.Errorf("targetFile escapes repository root: %q", targetFile)
	}
	relCheck, err := filepath.Rel(realRepo, absTarget)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", "", "", fmt.Errorf("targetFile escapes repository root: %q", targetFile)
	}

	root, err := os.OpenRoot(realRepo)
	if err != nil {
		return "", "", "", fmt.Errorf("open repository root: %w", err)
	}
	defer root.Close()

	// Verify parent directory exists inside repo and does not symlink outside.
	parentDirRel := filepath.Dir(cleanRel)
	parentDir := filepath.Dir(absTarget)
	parentInfo, err := root.Stat(parentDirRel)
	if err != nil || !parentInfo.IsDir() {
		return "", "", "", fmt.Errorf("target parent directory does not exist: %s", filepath.Dir(cleanRel))
	}
	realParent, err := filepath.EvalSymlinks(parentDir)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve parent directory symlinks: %w", err)
	}
	if !isPathWithinDir(realRepo, realParent) {
		return "", "", "", fmt.Errorf("targetFile parent escapes repository via symlink: %q", targetFile)
	}
	if config.IsProtectedPath(realParent) || config.IsProtectedPath(filepath.ToSlash(realParent)+"/") {
		return "", "", "", config.ErrProtectedPath
	}

	// If target itself already exists, verify it is not a directory and does not symlink outside repo.
	if linfo, err := root.Lstat(cleanRel); err == nil {
		if linfo.IsDir() {
			return "", "", "", fmt.Errorf("targetFile is a directory: %q", cleanRel)
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			realTarget, err := filepath.EvalSymlinks(absTarget)
			if err != nil || !isPathWithinDir(realRepo, realTarget) || config.IsProtectedPath(filepath.ToSlash(filepath.Dir(realTarget))+"/") || !isLocalEnvFilename(filepath.Base(realTarget)) {
				return "", "", "", fmt.Errorf("targetFile symlink escapes repository or targets protected path: %q", targetFile)
			}
		}
	}

	return realRepo, filepath.ToSlash(cleanRel), absTarget, nil
}

func isPathWithinDir(baseDir, candidate string) bool {
	rel, err := filepath.Rel(baseDir, candidate)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func isEnvFilename(name string) bool {
	base := filepath.Base(name)
	return base == ".env" || strings.HasPrefix(base, ".env.")
}

func isExampleEnvFile(name string) bool {
	lower := strings.ToLower(filepath.Base(name))
	if !isEnvFilename(lower) {
		return false
	}
	return strings.HasSuffix(lower, ".example") ||
		strings.HasSuffix(lower, ".sample") ||
		strings.HasSuffix(lower, ".template") ||
		strings.HasSuffix(lower, ".dist")
}

func isLocalEnvFilename(name string) bool {
	return isEnvFilename(name) && !isExampleEnvFile(name)
}

func writeFileStrict0600(targetPath string, data []byte) error {
	return writeFileModeAtomic(targetPath, data, 0o600)
}

func writeFileModeAtomic(targetPath string, data []byte, mode os.FileMode) error {
	return fsutil.WriteFileAtomic(targetPath, data, mode)
}

// --- .gitignore & Git tracking helpers ---

type gitIgnoreRule struct {
	pattern  string
	negated  bool
	anchored bool
	dirOnly  bool
}

type gitIgnoreMatcher struct {
	rules []gitIgnoreRule
}

func loadGitIgnoreMatcher(repoPath string) gitIgnoreMatcher {
	data, err := os.ReadFile(filepath.Join(repoPath, ".gitignore"))
	if err != nil {
		return gitIgnoreMatcher{}
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	var rules []gitIgnoreRule
	for _, rawLine := range lines {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		negated := false
		if strings.HasPrefix(line, "!") {
			negated = true
			line = strings.TrimPrefix(line, "!")
		}
		if line == "" {
			continue
		}
		dirOnly := strings.HasSuffix(line, "/")
		anchored := strings.HasPrefix(line, "/") || strings.Contains(strings.TrimSuffix(line, "/"), "/")
		line = strings.TrimPrefix(line, "/")
		line = strings.TrimSuffix(line, "/")
		if line == "" {
			continue
		}
		rules = append(rules, gitIgnoreRule{
			pattern:  line,
			negated:  negated,
			anchored: anchored,
			dirOnly:  dirOnly,
		})
	}
	return gitIgnoreMatcher{rules: rules}
}

func (m gitIgnoreMatcher) isIgnored(relPath string) bool {
	clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(relPath)), "./")
	base := path.Base(clean)
	ignored := false
	for _, r := range m.rules {
		if r.matches(clean, base) {
			ignored = !r.negated
		}
	}
	return ignored
}

func (r gitIgnoreRule) matches(clean, base string) bool {
	if r.anchored {
		if matched, _ := path.Match(r.pattern, clean); matched {
			return true
		}
	} else {
		if matched, _ := path.Match(r.pattern, base); matched {
			return true
		}
		if clean != base {
			if matched, _ := path.Match(r.pattern, clean); matched {
				return true
			}
		}
	}
	if !r.dirOnly {
		return false
	}
	for dir := clean; ; {
		idx := strings.LastIndexByte(dir, '/')
		if idx <= 0 {
			return false
		}
		dir = dir[:idx]
		if matched, _ := path.Match(r.pattern, dir); matched {
			return true
		}
		if !r.anchored {
			if matched, _ := path.Match(r.pattern, path.Base(dir)); matched {
				return true
			}
		}
	}
}

func ensureGitIgnoreEntries(repoPath, targetRel string) (bool, error) {
	if config.IsProtectedPath(repoPath) {
		return false, config.ErrProtectedPath
	}
	gitIgnorePath := filepath.Join(repoPath, ".gitignore")
	if linfo, err := os.Lstat(gitIgnorePath); err == nil && linfo.Mode()&os.ModeSymlink != 0 {
		absRepo, _ := filepath.Abs(repoPath)
		realRepo, _ := filepath.EvalSymlinks(absRepo)
		realGI, err := filepath.EvalSymlinks(gitIgnorePath)
		if err != nil || !isPathWithinDir(realRepo, realGI) || config.IsProtectedPath(realGI) {
			return false, errors.New("refusing to modify .gitignore symlink outside repository")
		}
	}

	matcher := loadGitIgnoreMatcher(repoPath)
	desired := []string{".env", ".env.local"}
	cleanTarget := filepath.ToSlash(filepath.Clean(targetRel))
	if cleanTarget != "" && cleanTarget != ".env" && cleanTarget != ".env.local" && isLocalEnvFilename(cleanTarget) {
		desired = append(desired, cleanTarget)
	}

	var missing []string
	for _, entry := range desired {
		if !matcher.isIgnored(entry) {
			missing = append(missing, entry)
		}
	}
	if len(missing) == 0 {
		return false, nil
	}

	var existing []byte
	if data, err := os.ReadFile(gitIgnorePath); err == nil {
		existing = data
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("read .gitignore: %w", err)
	}

	var buf bytes.Buffer
	buf.Write(existing)
	if len(existing) > 0 {
		if !bytes.HasSuffix(existing, []byte("\n")) {
			buf.WriteByte('\n')
		}
		buf.WriteByte('\n')
	}
	buf.WriteString("# Zenit Ops EnvVault - protect local env files\n")
	for _, entry := range missing {
		buf.WriteString(entry)
		buf.WriteByte('\n')
	}

	if err := fsutil.WriteFileAtomic(gitIgnorePath, buf.Bytes(), 0o644); err != nil {
		return false, fmt.Errorf("write .gitignore: %w", err)
	}
	return true, nil
}

func listGitTrackedEnvFiles(repoPath string) map[string]bool {
	tracked := map[string]bool{}
	if _, err := os.Stat(filepath.Join(repoPath, ".git")); err != nil {
		return tracked
	}

	ctx, cancel := context.WithTimeout(context.Background(), gitCommandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "-C", repoPath, "ls-files", "-z")
	out, err := cmd.Output()
	if err != nil || len(out) == 0 {
		return tracked
	}
	for _, raw := range bytes.Split(out, []byte{0}) {
		if len(raw) == 0 {
			continue
		}
		rel := filepath.ToSlash(string(raw))
		tracked[rel] = true
	}
	return tracked
}

// isGitTrackedFile checks whether relPath is tracked in Git index via `git ls-files --error-unmatch`.
func isGitTrackedFile(repoPath, relPath string) bool {
	relPath = strings.TrimSpace(filepath.ToSlash(relPath))
	if repoPath == "" || relPath == "" {
		return false
	}

	ctx, cancel := context.WithTimeout(context.Background(), gitCommandTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "git", "-C", repoPath, "ls-files", "--error-unmatch", "--", relPath)
	return cmd.Run() == nil
}
