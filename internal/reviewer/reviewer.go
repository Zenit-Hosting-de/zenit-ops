package reviewer

import (
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	maxDiffBytes       = 16 * 1024
	largeFileLineLimit = 400
	lockfileLineLimit  = 200
	minifiedLineLength = 2000
	maxSnippetBytes    = 140
)

// Finding represents a single security, protection, debug, or quality finding from a diff scan.
type Finding struct {
	Severity string `json:"severity"` // "critical", "warning", "info"
	Category string `json:"category"` // "secret", "debug", "large_file", "protection", "quality"
	Repo     string `json:"repo"`
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Message  string `json:"message"`
	Snippet  string `json:"snippet,omitempty"`
}

// Report aggregates static pre-commit diff analysis across one or more repositories in a workspace.
type Report struct {
	WorkspaceID     string    `json:"workspaceId"`
	LayerID         string    `json:"layerId,omitempty"`
	Scope           string    `json:"scope,omitempty"`
	ScannedRepos    int       `json:"scannedRepos"`
	ChangedFiles    int       `json:"changedFiles"`
	Additions       int       `json:"additions"`
	Deletions       int       `json:"deletions"`
	CriticalCount   int       `json:"criticalCount"`
	WarningCount    int       `json:"warningCount"`
	InfoCount       int       `json:"infoCount"`
	SafeToCommit    bool      `json:"safeToCommit"`
	SuggestedCommit string    `json:"suggestedCommit"`
	Findings        []Finding `json:"findings"`
	ScannedAt       time.Time `json:"scannedAt"`
}

// ScanOptions configures workspace diff scanning (optional layer filter and git diff scope).
// Scope supports "", "working" (default: staged + unstaged + untracked), "staged" (index only),
// and "range:<refA>..<refB>" (or "<refA>...<refB>").
type ScanOptions struct {
	LayerFilter string `json:"layerFilter,omitempty"`
	Scope       string `json:"scope,omitempty"`
}

var (
	reHunkHeader  = regexp.MustCompile(`^@@ -\d+(?:,\d+)? \+(\d+)(?:,\d+)? @@`)
	reDiffGit     = regexp.MustCompile(`^diff --git a/(.+?) b/(.+)$`)
	reZenitIgnore = regexp.MustCompile(`(?i)(?://|#|/\*)\s*zenit-ignore\b`)
)

// AnalyzeDiff scans a unified git diff for a single repository.
// It inspects ONLY added lines (+..., skipping +++) and diff file headers (+++ b/...)
// for secret leaks, protected path modifications, debug leftovers, and large/binary/minified files.
func AnalyzeDiff(repoName, unifiedDiff string) (findings []Finding, changedFiles, additions, deletions int, touchedPaths []string) {
	findings = []Finding{}
	touchedPaths = []string{}

	if strings.TrimSpace(unifiedDiff) == "" {
		return findings, 0, 0, 0, touchedPaths
	}

	seenFiles := make(map[string]bool)
	protectedReported := make(map[string]bool)
	largeReported := make(map[string]bool)

	currentFile := ""
	currentLine := 0
	fileAdditions := 0

	registerFile := func(path string) {
		p := normalizeDiffPath(path)
		if p == "" || p == "/dev/null" {
			return
		}
		if !seenFiles[p] {
			seenFiles[p] = true
			touchedPaths = append(touchedPaths, p)
			changedFiles++
		}
		if isProtectedPath(p) && !protectedReported[p] {
			protectedReported[p] = true
			findings = append(findings, Finding{
				Severity: "critical",
				Category: "protection",
				Repo:     repoName,
				File:     p,
				Message:  fmt.Sprintf("Geschützter Pfad im Diff verändert: %s", p),
			})
		}
		if isMinifiedBundle(p) && !largeReported[p] {
			largeReported[p] = true
			findings = append(findings, Finding{
				Severity: "info",
				Category: "large_file",
				Repo:     repoName,
				File:     p,
				Message:  fmt.Sprintf("Minifizierte oder gebündelte Datei im Diff: %s", p),
			})
		}
	}

	flushFile := func() {
		if currentFile == "" || largeReported[currentFile] {
			return
		}
		if fileAdditions > largeFileLineLimit {
			largeReported[currentFile] = true
			findings = append(findings, Finding{
				Severity: "info",
				Category: "large_file",
				Repo:     repoName,
				File:     currentFile,
				Message:  fmt.Sprintf("Großer Diff in einer Datei (%d hinzugefügte Zeilen, Schwellwert %d)", fileAdditions, largeFileLineLimit),
			})
		} else if isLockfile(currentFile) && fileAdditions > lockfileLineLimit {
			largeReported[currentFile] = true
			findings = append(findings, Finding{
				Severity: "info",
				Category: "large_file",
				Repo:     repoName,
				File:     currentFile,
				Message:  fmt.Sprintf("Lockfile-Rauschen im Diff (%d hinzugefügte Zeilen)", fileAdditions),
			})
		}
	}

	lines := strings.Split(unifiedDiff, "\n")
	for _, rawLine := range lines {
		line := strings.TrimSuffix(rawLine, "\r")

		// Start of a new file diff section
		if strings.HasPrefix(line, "diff --git ") {
			flushFile()
			currentFile = ""
			currentLine = 0
			fileAdditions = 0
			if m := reDiffGit.FindStringSubmatch(line); len(m) == 3 {
				currentFile = normalizeDiffPath(m[2])
				registerFile(currentFile)
			}
			continue
		}

		// File header for destination file (supports synthetic diffs without "diff --git")
		if strings.HasPrefix(line, "+++ ") {
			target := strings.TrimSpace(strings.TrimPrefix(line, "+++ "))
			if target == "/dev/null" {
				// Deleted file; keep currentFile from diff --git if present
				continue
			}
			p := normalizeDiffPath(strings.TrimPrefix(target, "b/"))
			if p != "" {
				if currentFile != "" && currentFile != p {
					flushFile()
					fileAdditions = 0
					currentLine = 0
				}
				currentFile = p
				registerFile(currentFile)
			}
			continue
		}

		// Skip old file header
		if strings.HasPrefix(line, "--- ") {
			continue
		}

		// Binary file indicators
		if (strings.HasPrefix(line, "Binary files ") && strings.HasSuffix(line, " differ")) || line == "GIT binary patch" {
			if currentFile != "" && !largeReported[currentFile] {
				largeReported[currentFile] = true
				findings = append(findings, Finding{
					Severity: "info",
					Category: "large_file",
					Repo:     repoName,
					File:     currentFile,
					Message:  fmt.Sprintf("Binärdatei im Diff erkannt: %s", currentFile),
				})
			}
			continue
		}

		// Unified diff hunk header
		if strings.HasPrefix(line, "@@ ") {
			if m := reHunkHeader.FindStringSubmatch(line); len(m) == 2 {
				if n, err := strconv.Atoi(m[1]); err == nil {
					currentLine = n
				}
			}
			continue
		}

		// Context line
		if strings.HasPrefix(line, " ") {
			if currentLine > 0 {
				currentLine++
			}
			continue
		}

		// Deleted line (counted, but NOT scanned for secrets/debug leftovers)
		if strings.HasPrefix(line, "-") {
			deletions++
			continue
		}

		// Added line (skip +++ already handled above)
		if strings.HasPrefix(line, "+") {
			additions++
			fileAdditions++
			content := line[1:]
			lineNum := currentLine
			if currentLine > 0 {
				currentLine++
			}

			// Detect minified content by extremely long single lines in JS/CSS bundles
			if len(content) > minifiedLineLength && isWebAsset(currentFile) && !largeReported[currentFile] {
				largeReported[currentFile] = true
				findings = append(findings, Finding{
					Severity: "info",
					Category: "large_file",
					Repo:     repoName,
					File:     currentFile,
					Line:     lineNum,
					Message:  fmt.Sprintf("Sehr lange Zeile (%d Zeichen) deutet auf minifiziertes Bundle hin", len(content)),
				})
			}

			if !hasInlineIgnore(content) {
				findings = append(findings, detectSecretFindings(repoName, currentFile, lineNum, content)...)
				findings = append(findings, detectDebugFindings(repoName, currentFile, lineNum, content)...)
			}
		}
	}

	flushFile()
	return findings, changedFiles, additions, deletions, touchedPaths
}

// SuggestCommitMessage generates a Conventional Commit message based on touched file paths
// and diff line counts (e.g. "feat(frontend): update 4 files (+120/-18)").
func SuggestCommitMessage(touchedPaths []string, additions, deletions int) string {
	cleaned := make([]string, 0, len(touchedPaths))
	seen := make(map[string]bool, len(touchedPaths))
	for _, raw := range touchedPaths {
		p := normalizeDiffPath(raw)
		if p == "" || seen[p] {
			continue
		}
		seen[p] = true
		cleaned = append(cleaned, p)
	}
	if len(cleaned) == 0 {
		return "chore: no pending changes"
	}

	typeCounts := make(map[string]int)
	scopeCounts := make(map[string]int)
	scopedFiles := 0

	for _, p := range cleaned {
		kind := classifyFileKind(p)
		typeCounts[kind]++
		if sc := extractScope(p); sc != "" {
			scopeCounts[sc]++
			scopedFiles++
		}
	}

	total := len(cleaned)
	commitType := "feat"
	switch {
	case typeCounts["test"] == total:
		commitType = "test"
	case typeCounts["docs"] == total:
		commitType = "docs"
	case typeCounts["ci"] == total:
		commitType = "ci"
	case typeCounts["style"] == total:
		commitType = "style"
	case typeCounts["chore"] == total:
		commitType = "chore"
	default:
		commitType = "feat"
	}

	// Pick dominant scope when meaningful (skip scope for pure ci/docs unless all share one subdir)
	scope := ""
	if commitType != "ci" && scopedFiles > 0 {
		bestScope := ""
		bestCount := 0
		tied := false
		keys := make([]string, 0, len(scopeCounts))
		for k := range scopeCounts {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			c := scopeCounts[k]
			if c > bestCount {
				bestScope = k
				bestCount = c
				tied = false
			} else if c == bestCount {
				tied = true
			}
		}
		if !tied && bestCount*2 >= total {
			if commitType == "docs" && bestScope == "docs" {
				scope = ""
			} else {
				scope = bestScope
			}
		}
	}

	var subject string
	if total == 1 {
		base := filepath.Base(cleaned[0])
		subject = fmt.Sprintf("update %s (+%d/-%d)", base, additions, deletions)
	} else {
		subject = fmt.Sprintf("update %d files (+%d/-%d)", total, additions, deletions)
	}

	if scope != "" {
		return fmt.Sprintf("%s(%s): %s", commitType, scope, subject)
	}
	return fmt.Sprintf("%s: %s", commitType, subject)
}

// BuildAIReviewPrompt constructs a focused German Senior Code-Review prompt combining
// static findings and the unified diff to ask an agent for deep review.
func BuildAIReviewPrompt(rep Report, diffText string) string {
	var sb strings.Builder
	sb.WriteString("Senior Pre-Commit Code-Review\n\n")
	sb.WriteString("Übersicht:\n")
	fmt.Fprintf(&sb, "- Workspace: %s\n", fallbackString(rep.WorkspaceID, "unbekannt"))
	if strings.TrimSpace(rep.LayerID) != "" {
		fmt.Fprintf(&sb, "- Layer-Filter: %s\n", rep.LayerID)
	}
	fmt.Fprintf(&sb, "- Gescannte Repositories: %d\n", rep.ScannedRepos)
	fmt.Fprintf(&sb, "- Geänderte Dateien: %d (+%d / -%d Zeilen)\n", rep.ChangedFiles, rep.Additions, rep.Deletions)
	safeLabel := "Ja"
	if !rep.SafeToCommit {
		safeLabel = "Nein (kritische Findings vorhanden)"
	}
	fmt.Fprintf(&sb, "- Statischer Pre-Commit-Check: %d Critical, %d Warning, %d Info — Commit-Freigabe: %s\n",
		rep.CriticalCount, rep.WarningCount, rep.InfoCount, safeLabel)
	if strings.TrimSpace(rep.SuggestedCommit) != "" {
		fmt.Fprintf(&sb, "- Vorgeschlagene Commit-Nachricht: %s\n", rep.SuggestedCommit)
	}

	sb.WriteString("\nStatische Befunde:\n")
	if len(rep.Findings) == 0 {
		sb.WriteString("- Keine automatischen Findings erkannt.\n")
	} else {
		limit := len(rep.Findings)
		if limit > 50 {
			limit = 50
		}
		for i := 0; i < limit; i++ {
			f := rep.Findings[i]
			loc := f.File
			if f.Repo != "" {
				loc = f.Repo + "/" + loc
			}
			if f.Line > 0 {
				loc = fmt.Sprintf("%s:%d", loc, f.Line)
			}
			fmt.Fprintf(&sb, "- [%s][%s] %s — %s", strings.ToUpper(f.Severity), f.Category, loc, f.Message)
			if strings.TrimSpace(f.Snippet) != "" {
				fmt.Fprintf(&sb, " (`%s`)", f.Snippet)
			}
			sb.WriteString("\n")
		}
		if len(rep.Findings) > limit {
			fmt.Fprintf(&sb, "- ... und %d weitere Findings.\n", len(rep.Findings)-limit)
		}
	}

	diffBlock := truncateHeadUTF8(strings.TrimSpace(redactUnifiedDiff(diffText)), maxDiffBytes)
	if diffBlock == "" {
		diffBlock = "(kein Diff vorhanden)"
	}

	sb.WriteString("\nUnified Diff:\n```diff\n")
	sb.WriteString(diffBlock)
	sb.WriteString("\n```\n\n")

	sb.WriteString(`Aufgabe (als erfahrener Senior Engineer auf Deutsch):
Prüfe den obigen Diff und die statischen Befunde gründlich vor dem Commit auf:
1. Logikfehler & Edge Cases (fehlerhafte Bedingungen, Nil-/Null-Zugriffe, Off-by-one, unbehandelte Fehlerpfade).
2. Race Conditions & Concurrency (ungeschützter geteilter Zustand, fehlende Locks/Atomics, Goroutine-Leaks, fehlende Context-Cancellation).
3. Sicherheit (Secret-Leaks, Command-/SQL-Injection, Path-Traversal, Auth-/Berechtigungslücken, unzulässige Änderungen an .env, .git/ oder Private Keys).
4. API-Contract-Kompatibilität (Breaking Changes in JSON-Feldern, HTTP-Routen, Typen zwischen Backend und Frontend).
5. Fehlende Tests & Wartbarkeit (ungetestete kritische Pfade, fehlende Regressionstests, Debug-Reste).

Strukturiere dein Review klar in:
- **Blocker** (müssen vor dem Commit behoben werden — mit Datei & Zeile)
- **Verbesserungsvorschläge** (konkrete, umsetzbare Optimierungen)
- **Fazit** (Freigabe oder Nachbesserung erforderlich)`)

	return sb.String()
}

func hasInlineIgnore(content string) bool {
	return reZenitIgnore.MatchString(content)
}

func isProtectedPath(path string) bool {
	p := normalizeDiffPath(path)
	if p == "" {
		return false
	}
	if config.IsProtectedPath(p) {
		return true
	}
	lower := strings.ToLower(p)
	parts := strings.Split(lower, "/")
	for _, seg := range parts {
		if seg == ".git" || seg == ".ssh" || seg == ".zenit-ops" {
			return true
		}
	}
	base := parts[len(parts)-1]
	switch base {
	case ".env", ".access_token", "credentials.json", ".netrc", ".htpasswd", "id_rsa", "id_ed25519", "id_ecdsa", "id_dsa":
		return true
	}
	if strings.HasPrefix(base, ".env.") {
		// Allow non-secret template files such as .env.example / .env.sample / .env.template
		switch base {
		case ".env.example", ".env.sample", ".env.template", ".env.dist":
			return false
		default:
			return true
		}
	}
	if strings.HasSuffix(base, ".p12") ||
		strings.HasSuffix(base, ".pfx") ||
		strings.HasSuffix(base, ".jks") ||
		strings.HasSuffix(base, ".pem") ||
		strings.HasSuffix(base, ".key") {
		return true
	}
	return false
}

func isMinifiedBundle(path string) bool {
	lower := strings.ToLower(filepath.Base(path))
	return strings.HasSuffix(lower, ".min.js") ||
		strings.HasSuffix(lower, ".min.css") ||
		strings.HasSuffix(lower, ".bundle.js") ||
		strings.HasSuffix(lower, ".bundle.css")
}

func isLockfile(path string) bool {
	switch strings.ToLower(filepath.Base(path)) {
	case "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "cargo.lock", "poetry.lock", "composer.lock", "go.sum":
		return true
	default:
		return false
	}
}

func isWebAsset(path string) bool {
	lower := strings.ToLower(path)
	return strings.HasSuffix(lower, ".js") || strings.HasSuffix(lower, ".mjs") || strings.HasSuffix(lower, ".css")
}

func classifyFileKind(path string) string {
	lower := strings.ToLower(path)
	base := filepath.Base(lower)

	if strings.HasPrefix(lower, ".github/workflows/") ||
		strings.HasPrefix(lower, ".circleci/") ||
		base == ".gitlab-ci.yml" ||
		base == "jenkinsfile" {
		return "ci"
	}

	if strings.HasSuffix(base, "_test.go") ||
		strings.HasSuffix(base, ".spec.ts") ||
		strings.HasSuffix(base, ".test.ts") ||
		strings.HasSuffix(base, ".spec.js") ||
		strings.HasSuffix(base, ".test.js") ||
		strings.HasSuffix(base, "_test.py") ||
		strings.HasPrefix(base, "test_") ||
		strings.Contains("/"+lower, "/tests/") ||
		strings.Contains("/"+lower, "/__tests__/") {
		return "test"
	}

	if strings.HasSuffix(base, ".md") ||
		strings.HasSuffix(base, ".mdx") ||
		strings.HasSuffix(base, ".rst") ||
		strings.HasSuffix(base, ".txt") ||
		strings.HasPrefix(lower, "docs/") {
		return "docs"
	}

	if strings.HasSuffix(base, ".css") ||
		strings.HasSuffix(base, ".scss") ||
		strings.HasSuffix(base, ".sass") ||
		strings.HasSuffix(base, ".less") {
		return "style"
	}

	if isLockfile(lower) ||
		base == "go.mod" ||
		base == "package.json" ||
		base == "tsconfig.json" ||
		base == "angular.json" ||
		base == "makefile" ||
		base == "dockerfile" ||
		base == "docker-compose.yml" ||
		base == "docker-compose.yaml" ||
		base == "compose.yml" ||
		base == "compose.yaml" ||
		base == ".gitignore" ||
		base == ".editorconfig" {
		return "chore"
	}

	return "feat"
}

func extractScope(path string) string {
	p := strings.ToLower(normalizeDiffPath(path))
	parts := strings.Split(p, "/")
	if len(parts) < 2 {
		return ""
	}
	var candidate string
	switch parts[0] {
	case "internal", "pkg", "cmd", "src", "apps", "packages", "services":
		if len(parts) >= 3 {
			candidate = parts[1]
		} else {
			candidate = parts[0]
		}
	case ".github":
		return ""
	default:
		candidate = parts[0]
	}
	return sanitizeScope(candidate)
}

func sanitizeScope(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			sb.WriteRune(r)
		} else if r == '_' {
			sb.WriteByte('-')
		}
	}
	return strings.Trim(sb.String(), "-")
}

func normalizeDiffPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.Trim(p, `"`)
	p = filepath.ToSlash(p)
	p = strings.TrimPrefix(p, "./")
	if p == "." {
		return ""
	}
	return p
}

func clipSnippet(s string) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxSnippetBytes {
		return s
	}
	end := maxSnippetBytes - 3
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end] + "..."
}

func truncateHeadUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	const suffix = "\n... [Diff gekürzt auf 16KB]"
	keep := maxBytes - len(suffix)
	if keep <= 0 {
		keep = maxBytes
	}
	end := keep
	for end > 0 && !utf8.RuneStart(s[end]) {
		end--
	}
	return s[:end] + suffix
}

func fallbackString(val, fallback string) string {
	if strings.TrimSpace(val) != "" {
		return strings.TrimSpace(val)
	}
	return fallback
}
