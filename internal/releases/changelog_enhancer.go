package releases

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

// DefaultChangelogMaxBytes is the default read cap for ReadExistingChangelog.
const DefaultChangelogMaxBytes = 16384

// ChangelogFileResult summarizes the outcome of creating or updating CHANGELOG.md.
type ChangelogFileResult struct {
	Path           string `json:"path"`
	Created        bool   `json:"created"`
	Updated        bool   `json:"updated"`
	AlreadyPresent bool   `json:"alreadyPresent"`
	BytesWritten   int    `json:"bytesWritten"`
}

var (
	conventionalCommitRe = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9_-]*)(?:\(([^)]*)\))?(!)?:\s*(.*)$`)
	cveMentionRe         = regexp.MustCompile(`(?i)\bcve-\d{4}-\d+\b`)
)

type parsedCommit struct {
	typ      string
	scope    string
	breaking bool
	security bool
}

func hasBreakingChangeBody(body string) bool {
	if strings.TrimSpace(body) == "" {
		return false
	}
	normalized := strings.ReplaceAll(body, "\r\n", "\n")
	for _, rawLine := range strings.Split(normalized, "\n") {
		line := strings.ToLower(strings.TrimSpace(rawLine))
		if strings.HasPrefix(line, "breaking change:") ||
			strings.HasPrefix(line, "breaking-change:") ||
			strings.Contains(line, "breaking change:") ||
			strings.Contains(line, "breaking-change:") {
			return true
		}
	}
	return false
}

func parseCommit(c gitops.CommitInfo) parsedCommit {
	pc := parseConventionalCommit(c.Subject)
	if !pc.breaking && hasBreakingChangeBody(c.Body) {
		pc.breaking = true
	}
	return pc
}

func parseConventionalCommit(subject string) parsedCommit {
	trimmed := strings.TrimSpace(subject)
	lower := strings.ToLower(trimmed)

	var pc parsedCommit
	if m := conventionalCommitRe.FindStringSubmatch(trimmed); len(m) == 5 {
		pc.typ = strings.ToLower(strings.TrimSpace(m[1]))
		pc.scope = strings.ToLower(strings.TrimSpace(m[2]))
		if m[3] == "!" {
			pc.breaking = true
		}
	}

	if !pc.breaking {
		if strings.Contains(lower, "breaking change") ||
			strings.Contains(lower, "breaking-change") ||
			strings.Contains(lower, "breaking:") ||
			strings.Contains(lower, "[breaking]") ||
			strings.HasPrefix(lower, "breaking ") ||
			lower == "breaking" {
			pc.breaking = true
		}
	}

	if pc.typ == "security" || pc.typ == "sec" || pc.typ == "cve" ||
		pc.scope == "security" || pc.scope == "sec" ||
		cveMentionRe.MatchString(lower) {
		pc.security = true
	}

	return pc
}

func escapeTagForPath(tag string) string {
	parts := strings.Split(tag, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// BuildCompareURL builds a provider-specific compare URL for GitHub or GitLab.
// Returns an empty string if required inputs are missing or the provider is unsupported.
func BuildCompareURL(provider, baseURL, fullPath, fromTag, toTag string) string {
	prov := strings.ToLower(strings.TrimSpace(provider))
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	repoPath := strings.Trim(strings.TrimSpace(fullPath), "/")
	repoPath = strings.TrimSuffix(repoPath, ".git")
	repoPath = strings.Trim(repoPath, "/")
	from := strings.TrimSpace(fromTag)
	to := strings.TrimSpace(toTag)

	if repoPath == "" || from == "" || to == "" || from == to {
		return ""
	}

	if prov == "" && base != "" {
		lowerBase := strings.ToLower(base)
		switch {
		case strings.Contains(lowerBase, "gitlab"):
			prov = "gitlab"
		case strings.Contains(lowerBase, "github"):
			prov = "github"
		}
	}

	if base == "" {
		switch prov {
		case "github":
			base = "https://github.com"
		case "gitlab":
			base = "https://gitlab.com"
		default:
			return ""
		}
	} else if !strings.Contains(base, "://") {
		base = "https://" + base
	}

	escapedFrom := escapeTagForPath(from)
	escapedTo := escapeTagForPath(to)

	switch prov {
	case "github":
		return fmt.Sprintf("%s/%s/compare/%s...%s", base, repoPath, escapedFrom, escapedTo)
	case "gitlab":
		return fmt.Sprintf("%s/%s/-/compare/%s...%s", base, repoPath, escapedFrom, escapedTo)
	default:
		return ""
	}
}

func resolveSafeChangelogPath(repoPath string, allowSymlinkInsideRepo bool) (string, error) {
	trimmed := strings.TrimSpace(repoPath)
	if trimmed == "" {
		return "", errors.New("repoPath darf nicht leer sein")
	}

	absRepo, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("repoPath konnte nicht aufgelöst werden: %w", err)
	}

	repoInfo, err := os.Stat(absRepo)
	if err != nil {
		return "", fmt.Errorf("repoPath nicht erreichbar: %w", err)
	}
	if !repoInfo.IsDir() {
		return "", fmt.Errorf("repoPath ist kein Verzeichnis: %s", absRepo)
	}

	realRepo, err := filepath.EvalSymlinks(absRepo)
	if err != nil {
		return "", fmt.Errorf("repoPath Symlink-Prüfung fehlgeschlagen: %w", err)
	}

	targetPath := filepath.Join(realRepo, "CHANGELOG.md")
	rel, err := filepath.Rel(realRepo, targetPath)
	if err != nil || rel != "CHANGELOG.md" {
		return "", errors.New("ungültiger CHANGELOG.md Zielpfad außerhalb von repoPath")
	}

	fi, err := os.Lstat(targetPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return targetPath, nil
		}
		return "", err
	}

	if fi.IsDir() {
		return "", errors.New("CHANGELOG.md ist ein Verzeichnis")
	}

	if fi.Mode()&os.ModeSymlink != 0 {
		if !allowSymlinkInsideRepo {
			return "", errors.New("CHANGELOG.md darf kein Symlink sein")
		}
		realTarget, evalErr := filepath.EvalSymlinks(targetPath)
		if evalErr != nil {
			return "", evalErr
		}
		targetRel, relErr := filepath.Rel(realRepo, realTarget)
		if relErr != nil || targetRel == ".." || strings.HasPrefix(targetRel, ".."+string(filepath.Separator)) || filepath.IsAbs(targetRel) {
			return "", errors.New("CHANGELOG.md Symlink verweist außerhalb von repoPath")
		}
		if tInfo, sErr := os.Stat(realTarget); sErr != nil || tInfo.IsDir() {
			return "", errors.New("CHANGELOG.md Ziel ist keine reguläre Datei")
		}
	}

	return targetPath, nil
}

func tagHeadingVariants(tag string) []string {
	t := strings.TrimSpace(tag)
	if t == "" {
		return nil
	}
	variants := []string{regexp.QuoteMeta(t)}
	if len(t) > 1 && (t[0] == 'v' || t[0] == 'V') && t[1] >= '0' && t[1] <= '9' {
		variants = append(variants, regexp.QuoteMeta(t[1:]))
	} else if t[0] >= '0' && t[0] <= '9' {
		variants = append(variants, regexp.QuoteMeta("v"+t))
	}
	return variants
}

func hasTagHeading(content, tagName string) bool {
	variants := tagHeadingVariants(tagName)
	if len(variants) == 0 {
		return false
	}
	pattern := `(?i)(?:^|[\s\[\(—–-])(?:` + strings.Join(variants, "|") + `)(?:$|[\s\]\)\(,—–:])`
	re, err := regexp.Compile(pattern)
	if err != nil {
		return false
	}

	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	for _, line := range strings.Split(normalized, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "##") {
			continue
		}
		headingText := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
		if re.MatchString(headingText) {
			return true
		}
	}
	return false
}

func mergeChangelogContent(existing, section string) string {
	normExisting := strings.ReplaceAll(existing, "\r\n", "\n")
	normSection := strings.TrimSpace(strings.ReplaceAll(section, "\r\n", "\n"))

	if strings.TrimSpace(normExisting) == "" {
		return "# Changelog\n\n" + normSection + "\n"
	}

	lines := strings.Split(normExisting, "\n")

	// Find the first level-2 release heading (## ...).
	firstH2 := -1
	for i, line := range lines {
		if strings.HasPrefix(strings.TrimSpace(line), "## ") {
			firstH2 = i
			break
		}
	}

	if firstH2 == 0 {
		// No intro header before the first release section.
		rest := strings.TrimLeft(normExisting, "\n")
		if !strings.HasSuffix(rest, "\n") {
			rest += "\n"
		}
		return normSection + "\n\n" + rest
	}

	if firstH2 > 0 {
		header := strings.TrimRight(strings.Join(lines[:firstH2], "\n"), "\n \t")
		rest := strings.TrimLeft(strings.Join(lines[firstH2:], "\n"), "\n")
		if !strings.HasSuffix(rest, "\n") {
			rest += "\n"
		}
		if header == "" {
			return normSection + "\n\n" + rest
		}
		return header + "\n\n" + normSection + "\n\n" + rest
	}

	// No existing ## section yet: preserve H1 header & intro if present.
	firstNonEmpty := -1
	for i, line := range lines {
		if strings.TrimSpace(line) != "" {
			firstNonEmpty = i
			break
		}
	}
	if firstNonEmpty >= 0 && strings.HasPrefix(strings.TrimSpace(lines[firstNonEmpty]), "# ") {
		header := strings.TrimRight(normExisting, "\n \t")
		return header + "\n\n" + normSection + "\n"
	}

	rest := strings.TrimLeft(normExisting, "\n")
	if !strings.HasSuffix(rest, "\n") {
		rest += "\n"
	}
	return normSection + "\n\n" + rest
}

// PrependChangelogFile safely creates or prepends CHANGELOG.md inside repoPath.
// It never writes outside repoPath, preserves any top-level "# Changelog" intro header,
// stays idempotent if a heading for tagName is already present, and writes atomically
// via a unique temp file and os.Rename.
func PrependChangelogFile(repoPath, tagName, sectionMarkdown string) (ChangelogFileResult, error) {
	section := strings.TrimSpace(sectionMarkdown)
	if section == "" {
		return ChangelogFileResult{}, errors.New("sectionMarkdown darf nicht leer sein")
	}

	targetPath, err := resolveSafeChangelogPath(repoPath, false)
	if err != nil {
		return ChangelogFileResult{}, err
	}

	var (
		existingBytes []byte
		existed       bool
		filePerm      os.FileMode = 0o644
	)
	if info, statErr := os.Lstat(targetPath); statErr == nil {
		existed = true
		filePerm = info.Mode().Perm()
		if filePerm == 0 {
			filePerm = 0o644
		}
		existingBytes, err = os.ReadFile(targetPath)
		if err != nil {
			return ChangelogFileResult{}, fmt.Errorf("CHANGELOG.md konnte nicht gelesen werden: %w", err)
		}
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return ChangelogFileResult{}, statErr
	}

	if existed && hasTagHeading(string(existingBytes), tagName) {
		return ChangelogFileResult{
			Path:           targetPath,
			Created:        false,
			Updated:        false,
			AlreadyPresent: true,
			BytesWritten:   0,
		}, nil
	}

	var finalContent string
	if !existed {
		finalContent = "# Changelog\n\nAlle nennenswerten Änderungen an diesem Projekt werden in dieser Datei dokumentiert.\n\n" + section + "\n"
	} else {
		finalContent = mergeChangelogContent(string(existingBytes), section)
	}

	data := []byte(finalContent)
	if err := config.WriteFileAtomic(targetPath, data, filePerm); err != nil {
		return ChangelogFileResult{}, fmt.Errorf("CHANGELOG.md konnte nicht atomar aktualisiert werden: %w", err)
	}

	return ChangelogFileResult{
		Path:           targetPath,
		Created:        !existed,
		Updated:        existed,
		AlreadyPresent: false,
		BytesWritten:   len(data),
	}, nil
}

// ReadExistingChangelog safely reads CHANGELOG.md inside repoPath up to maxBytes (default 16384).
func ReadExistingChangelog(repoPath string, maxBytes int) (content string, exists bool) {
	if maxBytes <= 0 {
		maxBytes = DefaultChangelogMaxBytes
	}

	targetPath, err := resolveSafeChangelogPath(repoPath, true)
	if err != nil {
		return "", false
	}

	f, err := os.Open(targetPath)
	if err != nil {
		return "", false
	}
	defer f.Close()

	buf, err := io.ReadAll(io.LimitReader(f, int64(maxBytes)+1))
	if err != nil {
		return "", false
	}

	if len(buf) > maxBytes {
		return gitops.TruncateUTF8(string(buf), maxBytes), true
	}
	return string(buf), true
}
