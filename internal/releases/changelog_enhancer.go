package releases

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

// DefaultChangelogMaxBytes is the default read cap for ReadExistingChangelog.
const DefaultChangelogMaxBytes = 16384

const maxChangelogFileBytes = 8 << 20 // 8 MiB

// BumpSuggestion holds SemVer version candidates and the recommended bump with a German explanation.
type BumpSuggestion struct {
	LatestTag   string `json:"latestTag"`
	Recommended string `json:"recommended"`
	Patch       string `json:"patch"`
	Minor       string `json:"minor"`
	Major       string `json:"major"`
	Prerelease  string `json:"prerelease"`
	Reason      string `json:"reason"`
}

// ChangelogFileResult summarizes the outcome of creating or updating CHANGELOG.md.
type ChangelogFileResult struct {
	Path           string `json:"path"`
	Created        bool   `json:"created"`
	Updated        bool   `json:"updated"`
	AlreadyPresent bool   `json:"alreadyPresent"`
	BytesWritten   int    `json:"bytesWritten"`
}

// EnhancedChangelog contains a categorized Markdown changelog, optional compare link, and change counts.
type EnhancedChangelog struct {
	PrevTag       string `json:"prevTag"`
	NextTag       string `json:"nextTag"`
	CompareURL    string `json:"compareUrl,omitempty"`
	Markdown      string `json:"markdown"`
	BreakingCount int    `json:"breakingCount"`
	FeatureCount  int    `json:"featureCount"`
	FixCount      int    `json:"fixCount"`
	SecurityCount int    `json:"securityCount"`
}

var (
	semverTagRe          = regexp.MustCompile(`^([vV])?(\d+)\.(\d+)\.(\d+)(?:-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)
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

func parseSemVer(tag string) (prefix string, major, minor, patch int, ok bool) {
	m := semverTagRe.FindStringSubmatch(strings.TrimSpace(tag))
	if len(m) != 5 {
		return "", 0, 0, 0, false
	}
	maj, err1 := strconv.Atoi(m[2])
	min, err2 := strconv.Atoi(m[3])
	pat, err3 := strconv.Atoi(m[4])
	if err1 != nil || err2 != nil || err3 != nil {
		return "", 0, 0, 0, false
	}
	return strings.ToLower(m[1]), maj, min, pat, true
}

// ComputeBumpSuggestion parses SemVer (with or without leading "v"), computes patch/minor/major/prerelease
// candidates, and picks the recommended next version with a clear German explanation.
func ComputeBumpSuggestion(latestTag string, commits []gitops.CommitInfo) BumpSuggestion {
	tag := strings.TrimSpace(latestTag)
	if tag == "" {
		return BumpSuggestion{
			LatestTag:   "",
			Recommended: "v0.1.0",
			Patch:       "v0.0.1",
			Minor:       "v0.1.0",
			Major:       "v1.0.0",
			Prerelease:  "v0.1.0-rc.1",
			Reason:      "Kein vorheriges Tag vorhanden — initiales Release v0.1.0 empfohlen.",
		}
	}

	prefix, maj, min, pat, ok := parseSemVer(tag)
	if !ok {
		return BumpSuggestion{
			LatestTag:   tag,
			Recommended: tag + "-next",
			Patch:       tag + "-patch",
			Minor:       tag + "-minor",
			Major:       tag + "-major",
			Prerelease:  tag + "-rc.1",
			Reason:      fmt.Sprintf("Tag %q entspricht keinem SemVer-Format — Fallback-Vorschlag verwendet.", tag),
		}
	}

	patchVer := fmt.Sprintf("%s%d.%d.%d", prefix, maj, min, pat+1)
	minorVer := fmt.Sprintf("%s%d.%d.%d", prefix, maj, min+1, 0)
	majorVer := fmt.Sprintf("%s%d.%d.%d", prefix, maj+1, 0, 0)
	prereleaseVer := minorVer + "-rc.1"

	var breakingCount, featCount, fixCount, secCount int
	for _, c := range commits {
		pc := parseCommit(c)
		if pc.breaking {
			breakingCount++
		}
		if pc.typ == "feat" || pc.typ == "feature" {
			featCount++
		}
		if pc.typ == "fix" || pc.typ == "bugfix" || pc.typ == "hotfix" {
			fixCount++
		}
		if pc.security {
			secCount++
		}
	}

	out := BumpSuggestion{
		LatestTag:  tag,
		Patch:      patchVer,
		Minor:      minorVer,
		Major:      majorVer,
		Prerelease: prereleaseVer,
	}

	switch {
	case breakingCount > 0:
		out.Recommended = majorVer
		if breakingCount == 1 {
			out.Reason = fmt.Sprintf("Major-Bump empfohlen (1 Breaking Change seit %s erkannt).", tag)
		} else {
			out.Reason = fmt.Sprintf("Major-Bump empfohlen (%d Breaking Changes seit %s erkannt).", breakingCount, tag)
		}
	case featCount > 0:
		out.Recommended = minorVer
		if featCount == 1 {
			out.Reason = fmt.Sprintf("Minor-Bump empfohlen (1 neues Feature seit %s erkannt).", tag)
		} else {
			out.Reason = fmt.Sprintf("Minor-Bump empfohlen (%d neue Features seit %s erkannt).", featCount, tag)
		}
	default:
		out.Recommended = patchVer
		switch {
		case len(commits) == 0:
			out.Reason = fmt.Sprintf("Patch-Bump als Standard (keine neuen Commits seit %s).", tag)
		case secCount > 0 && fixCount > 0:
			out.Reason = fmt.Sprintf("Patch-Bump empfohlen (Sicherheits- und Fehlerbehebungen seit %s ohne Breaking Changes).", tag)
		case secCount > 0:
			out.Reason = fmt.Sprintf("Patch-Bump empfohlen (Sicherheitsänderungen seit %s ohne Breaking Changes).", tag)
		case fixCount > 0:
			out.Reason = fmt.Sprintf("Patch-Bump empfohlen (Fehlerbehebungen seit %s ohne neue Features oder Breaking Changes).", tag)
		default:
			out.Reason = fmt.Sprintf("Patch-Bump empfohlen (Wartungs-, Doku- oder Refactoring-Änderungen seit %s).", tag)
		}
	}

	return out
}

func escapeTagForPath(tag string) string {
	parts := strings.Split(tag, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

func containsWhitespace(s string) bool {
	for _, r := range s {
		if unicode.IsSpace(r) {
			return true
		}
	}
	return false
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
	if strings.Contains(repoPath, "..") || strings.ContainsAny(repoPath, "?#\\") || containsWhitespace(repoPath) {
		return ""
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
	} else {
		if strings.HasPrefix(base, "//") || containsWhitespace(base) {
			return ""
		}
		if !strings.Contains(base, "://") {
			// Reject explicit non-http(s) schemes without "://" such as data:, javascript:, or file:.
			if rawParsed, err := url.Parse(base); err == nil && rawParsed.Scheme != "" {
				return ""
			}
			base = "https://" + base
		}
	}

	parsedBase, err := url.Parse(base)
	if err != nil {
		return ""
	}
	scheme := strings.ToLower(parsedBase.Scheme)
	if (scheme != "http" && scheme != "https") || parsedBase.Host == "" || parsedBase.Hostname() == "" {
		return ""
	}
	if parsedBase.User != nil || parsedBase.RawQuery != "" || parsedBase.Fragment != "" {
		return ""
	}
	base = strings.TrimRight(parsedBase.String(), "/")

	if prov == "" {
		lowerHost := strings.ToLower(parsedBase.Hostname())
		switch {
		case strings.Contains(lowerHost, "gitlab"):
			prov = "gitlab"
		case strings.Contains(lowerHost, "github"):
			prov = "github"
		}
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

// BuildEnhancedChangelog categorizes Conventional Commits, builds an optional compare link,
// and returns accurate category counts alongside formatted German Markdown.
func BuildEnhancedChangelog(repoName, latestTag, nextVersion, provider, baseURL, fullPath string, commits []gitops.CommitInfo) EnhancedChangelog {
	name := strings.TrimSpace(repoName)
	prev := strings.TrimSpace(latestTag)
	next := strings.TrimSpace(nextVersion)

	var breaking, features, fixes, security, refactors, docs, other []gitops.CommitInfo
	for _, c := range commits {
		pc := parseCommit(c)
		switch {
		case pc.breaking:
			breaking = append(breaking, c)
		case pc.security:
			security = append(security, c)
		case pc.typ == "feat" || pc.typ == "feature":
			features = append(features, c)
		case pc.typ == "fix" || pc.typ == "bugfix" || pc.typ == "hotfix":
			fixes = append(fixes, c)
		case pc.typ == "refactor" || pc.typ == "perf":
			refactors = append(refactors, c)
		case pc.typ == "docs" || pc.typ == "doc":
			docs = append(docs, c)
		default:
			other = append(other, c)
		}
	}

	compareURL := BuildCompareURL(provider, baseURL, fullPath, prev, next)

	headingVer := next
	if headingVer == "" {
		headingVer = "Unreleased"
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "## %s (%s)\n\n", headingVer, time.Now().Format("2006-01-02"))

	prefix := ""
	if name != "" {
		prefix = name + " — "
	}
	if prev != "" {
		fmt.Fprintf(&sb, "_%sÄnderungen seit `%s` (%d Commits)_\n\n", prefix, prev, len(commits))
	} else {
		fmt.Fprintf(&sb, "_%sInitiales Release (%d Commits)_\n\n", prefix, len(commits))
	}

	writeGroup := func(title string, list []gitops.CommitInfo) {
		if len(list) == 0 {
			return
		}
		fmt.Fprintf(&sb, "### %s\n", title)
		for _, c := range list {
			subj := strings.TrimSpace(c.Subject)
			short := strings.TrimSpace(c.Short)
			author := strings.TrimSpace(c.Author)
			switch {
			case short != "" && author != "":
				fmt.Fprintf(&sb, "- %s (`%s`, %s)\n", subj, short, author)
			case short != "":
				fmt.Fprintf(&sb, "- %s (`%s`)\n", subj, short)
			case author != "":
				fmt.Fprintf(&sb, "- %s (%s)\n", subj, author)
			default:
				fmt.Fprintf(&sb, "- %s\n", subj)
			}
		}
		sb.WriteString("\n")
	}

	writeGroup("Breaking Changes", breaking)
	writeGroup("Neue Features", features)
	writeGroup("Fehlerbehebungen", fixes)
	writeGroup("Sicherheit", security)
	writeGroup("Refactoring & Performance", refactors)
	writeGroup("Dokumentation", docs)
	writeGroup("Sonstige Änderungen", other)

	if len(commits) == 0 {
		sb.WriteString("_Keine neuen Commits seit dem letzten Tag gefunden._\n\n")
	}

	if compareURL != "" {
		fmt.Fprintf(&sb, "**Vollständiger Vergleich:** [%s...%s](%s)\n", prev, next, compareURL)
	}

	return EnhancedChangelog{
		PrevTag:       prev,
		NextTag:       next,
		CompareURL:    compareURL,
		Markdown:      strings.TrimRight(sb.String(), "\n") + "\n",
		BreakingCount: len(breaking),
		FeatureCount:  len(features),
		FixCount:      len(fixes),
		SecurityCount: len(security),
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
	if config.IsProtectedPath(trimmed) || config.IsProtectedPath(absRepo) {
		return "", fmt.Errorf("%w: %s", config.ErrProtectedPath, absRepo)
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
	if config.IsProtectedPath(realRepo) {
		return "", fmt.Errorf("%w: %s", config.ErrProtectedPath, realRepo)
	}

	targetPath := filepath.Join(realRepo, "CHANGELOG.md")
	rel, err := filepath.Rel(realRepo, targetPath)
	if err != nil || rel != "CHANGELOG.md" {
		return "", errors.New("ungültiger CHANGELOG.md Zielpfad außerhalb von repoPath")
	}
	if config.IsProtectedPath(targetPath) {
		return "", fmt.Errorf("%w: %s", config.ErrProtectedPath, targetPath)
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
		if config.IsProtectedPath(realTarget) {
			return "", fmt.Errorf("%w: %s", config.ErrProtectedPath, realTarget)
		}
		targetRel, relErr := filepath.Rel(realRepo, realTarget)
		if relErr != nil || targetRel == ".." || strings.HasPrefix(targetRel, ".."+string(filepath.Separator)) || filepath.IsAbs(targetRel) {
			return "", errors.New("CHANGELOG.md Symlink verweist außerhalb von repoPath")
		}
		if tInfo, sErr := os.Stat(realTarget); sErr != nil || tInfo.IsDir() || !tInfo.Mode().IsRegular() {
			return "", errors.New("CHANGELOG.md Ziel ist keine reguläre Datei")
		}
		return realTarget, nil
	}

	if !fi.Mode().IsRegular() {
		return "", errors.New("CHANGELOG.md ist keine reguläre Datei")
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
// via fsutil.WriteFileAtomic.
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
		if info.Mode()&os.ModeSymlink != 0 {
			return ChangelogFileResult{}, errors.New("CHANGELOG.md darf kein Symlink sein")
		}
		if info.IsDir() || !info.Mode().IsRegular() {
			return ChangelogFileResult{}, errors.New("CHANGELOG.md ist keine reguläre Datei")
		}
		if info.Size() > maxChangelogFileBytes {
			return ChangelogFileResult{}, fmt.Errorf("CHANGELOG.md überschreitet maximale Größe von %d Bytes", maxChangelogFileBytes)
		}
		existed = true
		filePerm = info.Mode().Perm()
		if filePerm == 0 {
			filePerm = 0o644
		}
		f, openErr := os.Open(targetPath)
		if openErr != nil {
			return ChangelogFileResult{}, fmt.Errorf("CHANGELOG.md konnte nicht gelesen werden: %w", openErr)
		}
		fInfo, fStatErr := f.Stat()
		if fStatErr != nil {
			_ = f.Close()
			return ChangelogFileResult{}, fmt.Errorf("CHANGELOG.md konnte nicht geprüft werden: %w", fStatErr)
		}
		if !os.SameFile(info, fInfo) || !fInfo.Mode().IsRegular() {
			_ = f.Close()
			return ChangelogFileResult{}, errors.New("CHANGELOG.md wurde während des Zugriffs verändert")
		}
		if fInfo.Size() > maxChangelogFileBytes {
			_ = f.Close()
			return ChangelogFileResult{}, fmt.Errorf("CHANGELOG.md überschreitet maximale Größe von %d Bytes", maxChangelogFileBytes)
		}
		existingBytes, err = io.ReadAll(io.LimitReader(f, maxChangelogFileBytes+1))
		_ = f.Close()
		if err != nil {
			return ChangelogFileResult{}, fmt.Errorf("CHANGELOG.md konnte nicht gelesen werden: %w", err)
		}
		if int64(len(existingBytes)) > maxChangelogFileBytes {
			return ChangelogFileResult{}, fmt.Errorf("CHANGELOG.md überschreitet maximale Größe von %d Bytes", maxChangelogFileBytes)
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
	if err := fsutil.WriteFileAtomic(targetPath, data, filePerm); err != nil {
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
