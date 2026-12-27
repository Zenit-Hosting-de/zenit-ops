package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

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
	validated, err := validateGitRef(branch, "Branch-Name")
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(validated, "~^") {
		return "", fmt.Errorf("ungültiger Branch-Name %q: '~' und '^' sind in Branch-Namen nicht erlaubt", branch)
	}
	return validated, nil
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
	if strings.HasPrefix(trimmed, "-") || strings.HasPrefix(trimmed, "/") || strings.HasPrefix(trimmed, ".") ||
		strings.HasPrefix(trimmed, "~") || strings.HasPrefix(trimmed, "^") {
		return "", fmt.Errorf("ungültiger %s %q: darf nicht mit '-', '/', '.', '~' oder '^' beginnen", label, ref)
	}
	if strings.HasSuffix(trimmed, "/") || strings.HasSuffix(trimmed, ".") || strings.HasSuffix(strings.ToLower(trimmed), ".lock") {
		return "", fmt.Errorf("ungültiger %s %q: ungültige Endung", label, ref)
	}
	if strings.Contains(trimmed, "..") || strings.Contains(trimmed, "//") || strings.Contains(trimmed, "/.") || strings.Contains(trimmed, "@{") {
		return "", fmt.Errorf("ungültiger %s %q: enthält unerlaubte Sequenz", label, ref)
	}
	if hasRefShellMeta(trimmed) {
		return "", fmt.Errorf("ungültiger %s %q: enthält unerlaubte Zeichen", label, ref)
	}

	for _, r := range trimmed {
		if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') ||
			r == '.' || r == '_' || r == '/' || r == '-' || r == '~' || r == '^') {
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

func hasRefShellMeta(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
		switch r {
		case ';', '&', '|', '`', '$', '(', ')', '<', '>', '\\', '"', '\'', '*', '?', '[', ']', '{', '}', '!', ':':
			return true
		}
	}
	return false
}

func hasShellMeta(s string) bool {
	if hasRefShellMeta(s) {
		return true
	}
	return strings.ContainsAny(s, "~^")
}

func resolveDataDir(dataDir string) (string, error) {
	trimmed := strings.TrimSpace(dataDir)
	if trimmed == "" {
		return "", errors.New("dataDir darf nicht leer sein")
	}
	if isProtectedDataDir(trimmed) {
		return "", config.ErrProtectedPath
	}
	absDataDir, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("dataDir konnte nicht aufgelöst werden: %w", err)
	}
	canonDataDir := canonicalPath(absDataDir)
	if isProtectedDataDir(absDataDir) || isProtectedDataDir(canonDataDir) {
		return "", config.ErrProtectedPath
	}
	return canonDataDir, nil
}

// isProtectedDataDir allows Zenit Ops's own ~/.zenit-ops data directory while still
// rejecting .git, .ssh, .env, or secret files passed as dataDir.
func isProtectedDataDir(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	slash := filepath.ToSlash(filepath.Clean(trimmed))
	if strings.EqualFold(filepath.Base(slash), ".zenit-ops") {
		parent := filepath.Dir(slash)
		if parent == "." || parent == "/" || parent == slash {
			return false
		}
		return isProtectedPath(parent)
	}
	return isProtectedPath(trimmed)
}

func isProtectedPath(p string) bool {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return false
	}
	slash := filepath.ToSlash(filepath.Clean(trimmed))
	// Managed worktrees live under <dataDir>/worktrees/<wsID>/<slug> where <dataDir> is
	// typically ~/.zenit-ops. Strip the trusted .zenit-ops/worktrees/ prefix so the
	// directory itself is allowed while any .git/.env/.ssh/secret subpath inside remains blocked.
	const marker = "/.zenit-ops/worktrees/"
	lower := strings.ToLower(slash)
	if idx := strings.Index(lower, marker); idx >= 0 {
		prefix := slash[:idx]
		rest := slash[idx+len(marker):]
		if prefix != "" && config.IsProtectedPath(prefix) {
			return true
		}
		if rest == "" {
			return false
		}
		return isProtectedPath(rest)
	}
	if strings.HasSuffix(lower, "/.zenit-ops/worktrees") {
		prefix := slash[:len(slash)-len("/.zenit-ops/worktrees")]
		return prefix != "" && config.IsProtectedPath(prefix)
	}
	if config.IsProtectedPath(trimmed) {
		return true
	}
	if config.IsProtectedPath(slash + "/") {
		return true
	}
	if base := filepath.Base(slash); base != "" && base != "." && base != "/" {
		if config.IsProtectedPath(base) {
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
