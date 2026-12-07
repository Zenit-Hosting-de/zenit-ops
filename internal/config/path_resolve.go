package config

import (
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// ResolveLayerPath resolves a workspace layer path against wsBasePath.
//
// Resolution order:
//  1. Exact path (after ~ expansion and joining relative paths with wsBasePath).
//     If that directory exists on disk, it is returned immediately.
//  2. If the exact directory does not exist, search immediate subdirectories of
//     candidate parent directories (parent of exactPath, wsBasePath, parent of wsBasePath)
//     for an unambiguous existing match using:
//     - Case-insensitive exact basename match (e.g. App-Frontend <-> app-frontend)
//     - Separator-insensitive alphanumeric match (e.g. nodedaemon <-> node-daemon)
//     - Stripped-prefix / role-alias match (e.g. ../app-frontend -> frontend, web, panel;
//     ../node-daemon -> daemon, agent), preferring repos whose tech stack matches the role.
//
// Protected paths and hidden directories are never returned. If no unambiguous existing
// directory is found, the cleaned exact path is returned unchanged so callers report
// an accurate missing-directory error.
func ResolveLayerPath(wsBasePath, rawPath string, roleHint ...string) string {
	base := cleanAbsPath(wsBasePath)
	p := strings.TrimSpace(rawPath)
	if p == "" {
		return base
	}
	p = ExpandHome(p)
	if !filepath.IsAbs(p) && base != "" {
		p = filepath.Join(base, p)
	}
	exact := cleanAbsPath(p)
	if exact == "" || IsProtectedPath(exact) {
		return exact
	}
	if isExistingDir(exact) {
		return exact
	}

	role := ""
	if len(roleHint) > 0 {
		role = strings.ToLower(strings.TrimSpace(roleHint[0]))
	}
	wantBase := filepath.Base(exact)
	if wantBase == "" || wantBase == "." || wantBase == string(filepath.Separator) {
		return exact
	}

	parents := candidateSearchParents(exact, base)
	for _, parent := range parents {
		if matched := findMatchingSubdir(parent, wantBase, role, base); matched != "" {
			return matched
		}
	}
	return exact
}

// ConfineToWorkspace returns ErrProtectedPath unless target, with every symlink resolved
// (for a missing file: in its nearest existing ancestor), stays inside the resolved workspace
// and outside its protected paths. Repo content can plant symlinks, so lexical checks are not enough.
func ConfineToWorkspace(workspacePath, target string) error {
	root, rootOK := resolveExistingPrefix(workspacePath)
	real, ok := resolveExistingPrefix(target)
	if !rootOK || !ok || root == "" {
		return ErrProtectedPath
	}
	rel, err := filepath.Rel(root, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || IsProtectedPath(rel) {
		return ErrProtectedPath
	}
	return nil
}

// resolveExistingPrefix resolves symlinks in the longest existing prefix of p and re-joins the rest.
// It fails on a dangling symlink, whose eventual target cannot be checked.
func resolveExistingPrefix(p string) (string, bool) {
	abs := cleanAbsPath(p)
	if abs == "" {
		return "", false
	}
	rest := ""
	for cur := abs; ; {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(real, rest), true
		}
		if fi, err := os.Lstat(cur); err == nil {
			// A non-link may have been created concurrently between the two calls.
			if real, err := filepath.EvalSymlinks(cur); err == nil && fi.Mode()&os.ModeSymlink == 0 {
				return filepath.Join(real, rest), true
			}
			return "", false
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, true
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

func cleanAbsPath(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	p = ExpandHome(p)
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}

func isExistingDir(p string) bool {
	if p == "" {
		return false
	}
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}

func candidateSearchParents(exact, wsBase string) []string {
	var raw []string
	if dir := filepath.Dir(exact); dir != "" && dir != exact {
		raw = append(raw, dir)
	}
	if wsBase != "" {
		raw = append(raw, wsBase)
		if wsParent := filepath.Dir(wsBase); wsParent != "" && wsParent != wsBase {
			raw = append(raw, wsParent)
		}
	}
	seen := make(map[string]struct{}, len(raw))
	out := make([]string, 0, len(raw))
	for _, d := range raw {
		clean := filepath.Clean(d)
		if _, ok := seen[clean]; ok {
			continue
		}
		if !isExistingDir(clean) {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out
}

func findMatchingSubdir(parentDir, wantBase, role, wsBase string) string {
	entries, err := os.ReadDir(parentDir)
	if err != nil {
		return ""
	}

	type cand struct {
		name string
		norm string
		path string
	}
	wantNorm := normalizeRepoToken(wantBase)
	allowWSBase := role == "backend" || role == "qa-browser" || strings.EqualFold(wantBase, filepath.Base(wsBase))

	subdirs := make([]cand, 0, len(entries))
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		full := filepath.Join(parentDir, name)
		if IsProtectedPath(full) {
			continue
		}
		// Resolve symlinks via os.Stat so symlinked repo directories work too.
		if !isExistingDir(full) {
			continue
		}
		if !allowWSBase && wsBase != "" && filepath.Clean(full) == filepath.Clean(wsBase) {
			continue
		}
		subdirs = append(subdirs, cand{
			name: name,
			norm: normalizeRepoToken(name),
			path: filepath.Clean(full),
		})
	}
	if len(subdirs) == 0 {
		return ""
	}

	// Tier 1: Exact case-insensitive match (e.g. App-Frontend <-> app-frontend)
	var tier1 []cand
	for _, c := range subdirs {
		if strings.EqualFold(c.name, wantBase) {
			tier1 = append(tier1, c)
		}
	}
	if len(tier1) == 1 {
		return tier1[0].path
	}

	// Tier 2: Separator-insensitive alphanumeric match (e.g. nodedaemon <-> node-daemon)
	if wantNorm != "" {
		var tier2 []cand
		for _, c := range subdirs {
			if c.norm == wantNorm {
				tier2 = append(tier2, c)
			}
		}
		if len(tier2) == 1 {
			return tier2[0].path
		}
	}

	// Tier 3: Role / stripped-suffix match (only when wantBase or role carries a known role signal)
	suffix := extractTrailingRoleToken(wantBase)
	effectiveRole := role
	if effectiveRole == "" {
		effectiveRole = inferRoleFromToken(suffix)
	}
	if effectiveRole == "" && suffix == "" {
		return ""
	}

	// Tier 3a: Exact match on stripped suffix (e.g. ../app-frontend -> frontend, ../node-daemon -> daemon)
	if suffix != "" {
		var exactSuffix []cand
		for _, c := range subdirs {
			if c.norm == suffix {
				exactSuffix = append(exactSuffix, c)
			}
		}
		if len(exactSuffix) == 1 {
			return exactSuffix[0].path
		}
	}

	// Tier 3b: Role keyword/alias match among sibling directories (scored with stack verification)
	keywords := roleAliasKeywords(effectiveRole, suffix)
	if len(keywords) == 0 {
		return ""
	}

	bestScore := 0
	var best []cand
	for _, c := range subdirs {
		score := scoreCandidateForRole(c.norm, c.path, effectiveRole, keywords)
		if score <= 0 {
			continue
		}
		if score > bestScore {
			bestScore = score
			best = []cand{c}
		} else if score == bestScore {
			best = append(best, c)
		}
	}
	if len(best) == 1 {
		return best[0].path
	}
	return ""
}

func normalizeRepoToken(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func extractTrailingRoleToken(wantBase string) string {
	lower := strings.ToLower(strings.TrimSpace(wantBase))
	parts := strings.FieldsFunc(lower, func(r rune) bool {
		return r == '-' || r == '_' || r == ' ' || r == '.'
	})
	if len(parts) == 0 {
		return ""
	}
	last := normalizeRepoToken(parts[len(parts)-1])
	if inferRoleFromToken(last) != "" {
		return last
	}
	// Handle compound names without separator such as nodedaemon or appfrontend
	norm := normalizeRepoToken(lower)
	for _, known := range []string{"frontend", "backend", "daemon", "worker", "uilib", "ui"} {
		if strings.HasSuffix(norm, known) {
			return known
		}
	}
	return ""
}

func inferRoleFromToken(tok string) string {
	switch tok {
	case "frontend", "front", "web", "panel", "client":
		return "frontend"
	case "daemon", "agent", "node":
		return "daemon"
	case "backend", "back", "api", "server":
		return "backend"
	case "ui", "uilib", "designsystem", "components":
		return "ui-lib"
	case "worker", "queue":
		return "worker"
	default:
		return ""
	}
}

func roleAliasKeywords(role, suffix string) []string {
	var list []string
	if suffix != "" {
		list = append(list, suffix)
	}
	switch role {
	case "frontend", "qa-browser":
		list = append(list, "frontend", "front", "web", "panel", "client", "app")
	case "daemon":
		list = append(list, "daemon", "agent", "node", "nodeagent")
	case "ui-lib":
		list = append(list, "uilib", "designsystem", "components", "ui")
	case "backend":
		list = append(list, "backend", "api", "server")
	case "worker":
		list = append(list, "worker", "queue")
	}
	seen := make(map[string]struct{}, len(list))
	out := make([]string, 0, len(list))
	for _, k := range list {
		k = normalizeRepoToken(k)
		if k == "" {
			continue
		}
		if _, ok := seen[k]; ok {
			continue
		}
		seen[k] = struct{}{}
		out = append(out, k)
	}
	return out
}

func scoreCandidateForRole(normName, dirPath, role string, keywords []string) int {
	score := 0
	for i, kw := range keywords {
		if normName == kw {
			if i == 0 {
				score = max(score, 100)
			} else {
				score = max(score, 80)
			}
			continue
		}
		// Avoid overly broad 2-letter substring matches like "ui" inside "build" or "gui".
		if len(kw) <= 2 {
			if strings.HasSuffix(normName, kw) && len(normName) > len(kw) {
				score = max(score, 60)
			}
			continue
		}
		if strings.HasSuffix(normName, kw) {
			score = max(score, 70)
		} else if strings.Contains(normName, kw) {
			score = max(score, 50)
		}
	}
	if score == 0 {
		return 0
	}

	// Bonus when directory is a Git repo and its tech stack matches the expected role
	if _, err := os.Stat(filepath.Join(dirPath, ".git")); err == nil {
		score += 10
	}
	switch role {
	case "frontend", "qa-browser":
		if fileExists(filepath.Join(dirPath, "angular.json")) || fileExists(filepath.Join(dirPath, "package.json")) {
			score += 15
		}
	case "ui-lib":
		if fileExists(filepath.Join(dirPath, "angular.json")) || fileExists(filepath.Join(dirPath, "package.json")) {
			score += 15
		}
	case "daemon", "backend", "worker":
		if fileExists(filepath.Join(dirPath, "go.mod")) || fileExists(filepath.Join(dirPath, "Cargo.toml")) || fileExists(filepath.Join(dirPath, "package.json")) {
			score += 15
		}
	}
	return score
}

func fileExists(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}
