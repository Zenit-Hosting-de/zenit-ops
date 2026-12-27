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
	if config.IsProtectedPath(absRepo) || config.IsProtectedPath(realRepo) {
		return "", "", "", config.ErrProtectedPath
	}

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

	// Verify parent directory exists inside repo with no symlink components and is not protected.
	parentDirRel := filepath.Dir(cleanRel)
	if err := verifyNoSymlinkParentsInRoot(root, parentDirRel); err != nil {
		return "", "", "", err
	}
	parentDir := filepath.Dir(absTarget)
	parentInfo, err := root.Stat(parentDirRel)
	if err != nil || !parentInfo.IsDir() {
		return "", "", "", fmt.Errorf("target parent directory does not exist: %s", filepath.Dir(cleanRel))
	}
	realParent, err := filepath.EvalSymlinks(parentDir)
	if err != nil {
		return "", "", "", fmt.Errorf("resolve parent directory symlinks: %w", err)
	}
	realParent = filepath.Clean(realParent)
	if !isPathWithinDir(realRepo, realParent) {
		return "", "", "", fmt.Errorf("targetFile parent escapes repository via symlink: %q", targetFile)
	}
	if config.IsProtectedPath(realParent) || config.IsProtectedPath(filepath.ToSlash(realParent)+"/") {
		return "", "", "", config.ErrProtectedPath
	}
	absTarget = filepath.Join(realParent, base)

	// If target itself already exists, verify it is not a directory and does not escape repo or target protected paths.
	if linfo, err := root.Lstat(cleanRel); err == nil {
		if linfo.IsDir() {
			return "", "", "", fmt.Errorf("targetFile is a directory: %q", cleanRel)
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			if err := verifySafeTargetSymlinkInRoot(root, realRepo, cleanRel, targetFile, isLocalEnvFilename); err != nil {
				return "", "", "", err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", "", "", fmt.Errorf("stat targetFile: %w", err)
	}

	return realRepo, filepath.ToSlash(cleanRel), absTarget, nil
}

func verifyNoSymlinkParentsInRoot(root *os.Root, parentDirRel string) error {
	cleanParent := filepath.Clean(parentDirRel)
	if cleanParent == "." || cleanParent == "" {
		return nil
	}
	cur := ""
	for _, seg := range strings.Split(filepath.ToSlash(cleanParent), "/") {
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			return fmt.Errorf("path traversal rejected in target parent: %q", parentDirRel)
		}
		if cur == "" {
			cur = seg
		} else {
			cur = filepath.Join(cur, seg)
		}
		info, err := root.Lstat(cur)
		if err != nil {
			return fmt.Errorf("target parent directory does not exist: %s", cleanParent)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("targetFile parent symlink rejected: %q", parentDirRel)
		}
		if !info.IsDir() {
			return fmt.Errorf("target parent is not a directory: %s", cur)
		}
		if config.IsProtectedPath(cur) || config.IsProtectedPath(filepath.ToSlash(cur)+"/") {
			return config.ErrProtectedPath
		}
	}
	return nil
}

func verifySafeTargetSymlinkInRoot(root *os.Root, realRepo, relOS, displayTarget string, validBase func(string) bool) error {
	absTarget := filepath.Join(realRepo, relOS)
	realTarget, err := filepath.EvalSymlinks(absTarget)
	if err != nil {
		return fmt.Errorf("targetFile symlink escapes repository or targets protected path: %q", displayTarget)
	}
	realTarget = filepath.Clean(realTarget)
	if !isPathWithinDir(realRepo, realTarget) || config.IsProtectedPath(filepath.Dir(realTarget)) || config.IsProtectedPath(filepath.ToSlash(filepath.Dir(realTarget))+"/") || !validBase(filepath.Base(realTarget)) {
		return fmt.Errorf("targetFile symlink escapes repository or targets protected path: %q", displayTarget)
	}
	// Enforce OS root containment (rejects absolute symlinks and escapes even within realRepo).
	f, err := root.Open(relOS)
	if err != nil {
		return fmt.Errorf("targetFile symlink rejected by repository root: %w", err)
	}
	defer f.Close()
	finfo, err := f.Stat()
	if err != nil || !finfo.Mode().IsRegular() {
		return fmt.Errorf("targetFile symlink does not resolve to a regular file: %q", displayTarget)
	}
	return nil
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

func writeFileStrict0600InRoot(realRepo, relTarget string, data []byte) error {
	return writeFileModeAtomicInRoot(realRepo, relTarget, data, 0o600, isLocalEnvFilename)
}

func writeFileModeAtomicInRoot(realRepo, relTarget string, data []byte, mode os.FileMode, validBase func(string) bool) error {
	if config.IsProtectedPath(realRepo) {
		return config.ErrProtectedPath
	}
	root, err := os.OpenRoot(realRepo)
	if err != nil {
		return fmt.Errorf("open repository root: %w", err)
	}
	defer root.Close()

	relOS := filepath.FromSlash(relTarget)
	parentRel := filepath.Dir(relOS)
	if err := verifyNoSymlinkParentsInRoot(root, parentRel); err != nil {
		return err
	}
	if linfo, err := root.Lstat(relOS); err == nil {
		if linfo.IsDir() {
			return fmt.Errorf("targetFile is a directory: %q", relTarget)
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			if err := verifySafeTargetSymlinkInRoot(root, realRepo, relOS, relTarget, validBase); err != nil {
				return err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	parentRoot, err := root.OpenRoot(parentRel)
	if err != nil {
		return fmt.Errorf("open target parent root: %w", err)
	}
	defer parentRoot.Close()

	parentDir := realRepo
	if parentRel != "." {
		parentDir = filepath.Join(realRepo, parentRel)
	}
	if config.IsProtectedPath(parentDir) {
		return config.ErrProtectedPath
	}
	rootInfo, err := parentRoot.Stat(".")
	if err != nil {
		return fmt.Errorf("stat target parent root: %w", err)
	}
	diskInfo, err := os.Stat(parentDir)
	if err != nil || !os.SameFile(rootInfo, diskInfo) {
		return fmt.Errorf("target parent directory changed during write: %q", relTarget)
	}
	return fsutil.WriteFileAtomic(filepath.Join(parentDir, filepath.Base(relOS)), data, mode)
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
	absRepo, err := filepath.Abs(repoPath)
	if err != nil {
		return gitIgnoreMatcher{}
	}
	realRepo, err := filepath.EvalSymlinks(absRepo)
	if err != nil {
		return gitIgnoreMatcher{}
	}
	realRepo = filepath.Clean(realRepo)
	if config.IsProtectedPath(repoPath) || config.IsProtectedPath(absRepo) || config.IsProtectedPath(realRepo) {
		return gitIgnoreMatcher{}
	}

	gitIgnorePath := filepath.Join(realRepo, ".gitignore")
	var data []byte
	if linfo, err := os.Lstat(gitIgnorePath); err == nil {
		if linfo.IsDir() {
			return gitIgnoreMatcher{}
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			realGI, err := filepath.EvalSymlinks(gitIgnorePath)
			if err != nil || !isPathWithinDir(realRepo, realGI) || config.IsProtectedPath(realGI) || config.IsProtectedPath(filepath.Dir(realGI)) {
				return gitIgnoreMatcher{}
			}
			data, err = os.ReadFile(realGI)
			if err != nil {
				return gitIgnoreMatcher{}
			}
		} else {
			data, err = fsutil.ReadFileInRoot(realRepo, ".gitignore", 0)
			if err != nil {
				return gitIgnoreMatcher{}
			}
		}
	} else {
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
	if strings.TrimSpace(repoPath) == "" {
		return false, errors.New("repoPath is required")
	}
	if config.IsProtectedPath(repoPath) {
		return false, config.ErrProtectedPath
	}
	absRepo, err := filepath.Abs(repoPath)
	if err != nil {
		return false, fmt.Errorf("resolve repo path: %w", err)
	}
	realRepo, err := filepath.EvalSymlinks(absRepo)
	if err != nil {
		return false, fmt.Errorf("resolve repo symlinks: %w", err)
	}
	realRepo = filepath.Clean(realRepo)
	if config.IsProtectedPath(absRepo) || config.IsProtectedPath(realRepo) {
		return false, config.ErrProtectedPath
	}

	gitIgnorePath := filepath.Join(realRepo, ".gitignore")
	isSymlink := false
	readPath := gitIgnorePath
	if linfo, err := os.Lstat(gitIgnorePath); err == nil {
		if linfo.IsDir() {
			return false, errors.New(".gitignore is a directory")
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			realGI, err := filepath.EvalSymlinks(gitIgnorePath)
			if err != nil || !isPathWithinDir(realRepo, realGI) || config.IsProtectedPath(realGI) || config.IsProtectedPath(filepath.Dir(realGI)) {
				return false, errors.New("refusing to modify .gitignore symlink outside repository")
			}
			isSymlink = true
			readPath = realGI
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, fmt.Errorf("stat .gitignore: %w", err)
	}

	matcher := loadGitIgnoreMatcher(realRepo)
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
	var readErr error
	if isSymlink {
		existing, readErr = os.ReadFile(readPath)
	} else {
		existing, readErr = fsutil.ReadFileInRoot(realRepo, ".gitignore", 0)
	}
	if readErr != nil {
		if !errors.Is(readErr, os.ErrNotExist) {
			return false, fmt.Errorf("read .gitignore: %w", readErr)
		}
		existing = nil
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
