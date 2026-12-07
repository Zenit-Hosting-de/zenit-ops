package reviewer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

const (
	maxDiffBytes          = 16 * 1024
	maxUntrackedFileBytes = 512 * 1024 // 512 KiB size guard for untracked files
	binarySniffBytes      = 8 * 1024   // inspect first 8 KiB for NUL bytes
	largeFileLineLimit    = 400
	lockfileLineLimit     = 200
	minifiedLineLength    = 2000
	maxSnippetBytes       = 140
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
	reHunkHeader  = regexp.MustCompile(`^@@ -\d+(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)
	reDiffGit     = regexp.MustCompile(`^diff --git a/(.+?) b/(.+)$`)
	reGitRange    = regexp.MustCompile(`^[A-Za-z0-9._/@~^+-]+(?:\.\.\.?)[A-Za-z0-9._/@~^+-]+$`)
	reZenitIgnore = regexp.MustCompile(`(?i)(?://|#|/\*)\s*zenit-ignore\b`)

	// High-confidence secret detection patterns
	rePrivateKey     = regexp.MustCompile(`(?i)-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)
	reAWSAccessKey   = regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)
	reGitHubToken    = regexp.MustCompile(`\b(?:ghp_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|gh[ousr]_[A-Za-z0-9]{20,})\b`)
	reGitLabToken    = regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}\b`)
	reAnthropicKey   = regexp.MustCompile(`\bsk-ant-(?:api\d{2}-)?[A-Za-z0-9_-]{20,}\b`)
	reOpenAIKey      = regexp.MustCompile(`\bsk-(?:proj-|svcacct-|admin-)?[A-Za-z0-9_-]{20,}\b`)
	reStripeKey      = regexp.MustCompile(`\b[sr]k_live_[A-Za-z0-9]{16,}\b`)
	reGCPAPIKey      = regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)
	reSlackToken     = regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9-]{10,}\b`)
	reJWTToken       = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}\b`)
	reDBURIWithCreds = regexp.MustCompile(`(?i)\b(?:postgres(?:ql)?|mysql|mariadb|mongodb(?:\+srv)?|redis|rediss)://([^:/@\s]+):([^@\s/"'` + "`" + `]+)@([^\s/"'` + "`" + `]+)`)
	reGenericSecret  = regexp.MustCompile(`(?i)\b([a-z0-9_.-]*(?:api[_-]?key|secret(?:[_-]?key)?|password|passwd|access[_-]?token|auth[_-]?token|private[_-]?token|bearer[_-]?token|client[_-]?secret|token)[a-z0-9_.-]*)\s*(?::=|=|:)\s*(?:["'` + "`" + `]([^"'` + "`" + `\r\n]{10,})["'` + "`" + `]|([A-Za-z0-9_+./=-]{16,}))`)
	reEnvFallback    = regexp.MustCompile(`(?i)\b([a-z0-9_.-]*(?:api[_-]?key|secret(?:[_-]?key)?|password|passwd|access[_-]?token|auth[_-]?token|private[_-]?token|bearer[_-]?token|client[_-]?secret|token)[a-z0-9_.-]*)\s*(?::=|=|:)[^\r\n]*(?:os\.getenv|os\.lookupenv|process\.env|import\.meta\.env|os\.environ|getenv\(|env\.get\()[^\r\n]*?(?:\|\||\?\?|\bor\b)\s*["'` + "`" + `]([^"'` + "`" + `\r\n]{10,})["'` + "`" + `]`)
	reEnvKeyFallback = regexp.MustCompile(`(?i)(?:process\.env\.|import\.meta\.env\.|(?:os\.getenv|os\.lookupenv|getenv|env\.get)\s*\(\s*["'` + "`" + `]|os\.environ(?:\.get)?\s*[\[(]\s*["'` + "`" + `])([a-z0-9_.-]*(?:api[_-]?key|secret(?:[_-]?key)?|password|passwd|access[_-]?token|auth[_-]?token|private[_-]?token|bearer[_-]?token|client[_-]?secret|token)[a-z0-9_.-]*)[^\r\n]*?(?:\|\||\?\?|\bor\b)\s*["'` + "`" + `]([^"'` + "`" + `\r\n]{10,})["'` + "`" + `]`)

	// Debug leftover patterns
	reConsoleLog = regexp.MustCompile(`\bconsole\.log\s*\(`)
	reDebugger   = regexp.MustCompile(`\bdebugger\s*;`)
	reFmtDebug   = regexp.MustCompile(`(?i)\bfmt\.Print(?:ln|f)?\s*\(\s*["'\x60]debug\b`)
	rePdbTrace   = regexp.MustCompile(`\bpdb\.set_trace\s*\(`)
	reTodoRemove = regexp.MustCompile(`(?i)TODO\s*\(\s*remove\s*\)`)
)

var nonSecretKeySuffixes = []string{
	"path", "file", "dir", "url", "uri", "header", "param", "field",
	"label", "title", "message", "msg", "error", "err", "hint",
	"placeholder", "regex", "pattern", "prefix", "suffix", "type",
	"name", "count", "len", "length", "timeout", "ttl", "expiry",
	"duration", "format", "env", "var", "keyname",
	"service", "provider", "factory", "handler", "manager", "store",
	"repository", "repo", "validator", "generator", "resolver",
	"middleware", "scheme", "claim", "cookie", "issuer", "audience",
	"endpoint", "route", "section",
}

var placeholderTokens = []string{
	"example", "dummy", "placeholder", "changeme", "change_me", "change-me",
	"your_", "your-", "fake", "mock", "sample", "test", "xxx", "***",
	"redacted", "todo", "replace", "insert", "localhost", "127.0.0.1",
}

var envLookupMarkers = []string{
	"os.getenv", "os.lookupenv", "process.env", "import.meta.env",
	"os.environ", "getenv(", "env.get(",
}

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
	// Remaining old/new lines of the current hunk: inside a hunk, "+++ x" / "--- x" are content, not headers.
	oldRem, newRem := 0, 0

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

		inHunk := false
		if oldRem > 0 || newRem > 0 {
			inHunk = true
			switch {
			case strings.HasPrefix(line, "+"):
				newRem--
			case strings.HasPrefix(line, "-"):
				oldRem--
			case strings.HasPrefix(line, " ") || line == "":
				oldRem--
				newRem--
			case strings.HasPrefix(line, "\\"):
			default:
				inHunk = false
				oldRem, newRem = 0, 0
			}
		}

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
		if !inHunk && strings.HasPrefix(line, "+++ ") {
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
		if !inHunk && strings.HasPrefix(line, "--- ") {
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
			if m := reHunkHeader.FindStringSubmatch(line); len(m) == 4 {
				if n, err := strconv.Atoi(m[2]); err == nil {
					currentLine = n
				}
				oldRem, newRem = hunkCount(m[1]), hunkCount(m[3])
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

type repoTarget struct {
	id   string
	name string
	path string
}

// ScanWorkspace collects staged and unstaged git diffs across the workspace root or its layers
// (filtered by layerFilter if non-empty), runs AnalyzeDiff on each repository, aggregates counts,
// sets SafeToCommit = (CriticalCount == 0), and returns the Report plus combined diff truncated to 16KB.
func ScanWorkspace(ctx context.Context, ws config.Workspace, layerFilter string) (Report, string, error) {
	return ScanWorkspaceWithOptions(ctx, ws, ScanOptions{
		LayerFilter: layerFilter,
		Scope:       "working",
	})
}

// ScanWorkspaceWithOptions scans a workspace using configurable git scope:
//   - "" or "working" (default): staged + unstaged changes + untracked files
//   - "staged": staged index changes only (`git diff --cached`)
//   - "range:<refA>..<refB>" (or "<refA>...<refB>"): commit range diff (`git diff <range>`)
func ScanWorkspaceWithOptions(ctx context.Context, ws config.Workspace, opts ScanOptions) (Report, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	scopeMode, rangeSpec, err := parseScanScope(opts.Scope)
	if err != nil {
		return Report{}, "", err
	}

	targets, err := resolveRepoTargets(ws, opts.LayerFilter)
	if err != nil {
		return Report{}, "", err
	}

	rep := Report{
		WorkspaceID: ws.ID,
		LayerID:     strings.TrimSpace(opts.LayerFilter),
		Scope:       scopeMode,
		Findings:    []Finding{},
		ScannedAt:   time.Now().UTC(),
	}
	if rangeSpec != "" {
		rep.Scope = "range:" + rangeSpec
	}

	var allTouched []string
	var combinedDiff strings.Builder
	seenRepoPaths := make(map[string]bool)

	for _, t := range targets {
		cleanPath := filepath.Clean(t.path)
		if seenRepoPaths[cleanPath] {
			continue
		}
		seenRepoPaths[cleanPath] = true

		st := gitops.Status(ctx, cleanPath)
		if !st.IsGitRepo {
			continue
		}
		rep.ScannedRepos++

		diffText, err := collectRepoDiffByScope(ctx, cleanPath, scopeMode, rangeSpec)
		if err != nil {
			// Fail closed: an unreadable diff must not yield an empty, "safe" report.
			return Report{}, "", fmt.Errorf("diff for repository %s: %w", t.name, err)
		}
		hasDiff := strings.TrimSpace(diffText) != ""

		var repoDiffBuf strings.Builder
		seenInRepo := make(map[string]bool)
		if hasDiff {
			findings, changed, adds, dels, paths := AnalyzeDiff(t.name, diffText)
			rep.Findings = append(rep.Findings, findings...)
			rep.ChangedFiles += changed
			rep.Additions += adds
			rep.Deletions += dels
			for _, p := range paths {
				seenInRepo[p] = true
			}
			allTouched = append(allTouched, paths...)
			repoDiffBuf.WriteString(diffText)
			if !strings.HasSuffix(diffText, "\n") {
				repoDiffBuf.WriteString("\n")
			}
		}

		// Untracked files belong only to the "working" scope.
		if scopeMode == "working" {
			uFindings, uChanged, uAdds, uPaths, uDiff := ScanUntrackedFiles(ctx, t.name, cleanPath)
			if uChanged > 0 || len(uFindings) > 0 {
				rep.Findings = append(rep.Findings, uFindings...)
				for _, p := range uPaths {
					if !seenInRepo[p] {
						seenInRepo[p] = true
						rep.ChangedFiles++
						allTouched = append(allTouched, p)
					}
				}
				rep.Additions += uAdds
				if strings.TrimSpace(uDiff) != "" {
					repoDiffBuf.WriteString(uDiff)
					if !strings.HasSuffix(uDiff, "\n") {
						repoDiffBuf.WriteString("\n")
					}
				}
			}
		}

		if repoDiffBuf.Len() == 0 {
			continue
		}

		if len(targets) > 1 {
			if combinedDiff.Len() > 0 {
				combinedDiff.WriteString("\n")
			}
			fmt.Fprintf(&combinedDiff, "=== Repository: %s ===\n", t.name)
		}
		combinedDiff.WriteString(repoDiffBuf.String())
	}

	for _, f := range rep.Findings {
		switch f.Severity {
		case "critical":
			rep.CriticalCount++
		case "warning":
			rep.WarningCount++
		default:
			rep.InfoCount++
		}
	}

	rep.SafeToCommit = rep.CriticalCount == 0
	rep.SuggestedCommit = SuggestCommitMessage(allTouched, rep.Additions, rep.Deletions)

	truncatedDiff := truncateHeadUTF8(strings.TrimSpace(combinedDiff.String()), maxDiffBytes)
	return rep, truncatedDiff, nil
}

func parseScanScope(raw string) (mode string, rangeSpec string, err error) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.EqualFold(s, "working") {
		return "working", "", nil
	}
	if strings.EqualFold(s, "staged") {
		return "staged", "", nil
	}
	if strings.HasPrefix(strings.ToLower(s), "range:") {
		spec := strings.TrimSpace(s[len("range:"):])
		if spec == "" || strings.HasPrefix(spec, "-") || !reGitRange.MatchString(spec) {
			return "", "", fmt.Errorf("invalid git diff range scope %q", raw)
		}
		return "range", spec, nil
	}
	return "", "", fmt.Errorf("unsupported review scope %q (expected working, staged, or range:<refA>..<refB>)", raw)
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
			entry := fmt.Sprintf("- [%s][%s] %s — %s", strings.ToUpper(f.Severity), f.Category, loc, f.Message)
			if strings.TrimSpace(f.Snippet) != "" {
				entry += fmt.Sprintf(" (`%s`)", f.Snippet)
			}
			// File names (e.g. untracked paths) may contain newlines; keep each finding on one prompt line.
			sb.WriteString(strings.NewReplacer("\r", " ", "\n", " ").Replace(entry))
			sb.WriteString("\n")
		}
		if len(rep.Findings) > limit {
			fmt.Fprintf(&sb, "- ... und %d weitere Findings.\n", len(rep.Findings)-limit)
		}
	}

	diffBlock := truncateHeadUTF8(strings.TrimSpace(diffText), maxDiffBytes)
	if diffBlock == "" {
		diffBlock = "(kein Diff vorhanden)"
	}

	fence := CodeFence(diffBlock)
	sb.WriteString("\nUnified Diff:\n" + fence + "diff\n")
	sb.WriteString(diffBlock)
	sb.WriteString("\n" + fence + "\n\n")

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

// hunkCount parses an optional unified-diff hunk length (omitted means 1).
func hunkCount(s string) int {
	if s == "" {
		return 1
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

func hasInlineIgnore(content string) bool {
	return reZenitIgnore.MatchString(content)
}

func detectSecretFindings(repoName, file string, lineNum int, content string) []Finding {
	var out []Finding
	matchedTokens := make(map[string]bool)
	recordMatched := func(tok string) {
		if tok != "" {
			matchedTokens[tok] = true
		}
	}
	alreadyCovered := func(val string) bool {
		if matchedTokens[val] {
			return true
		}
		for tok := range matchedTokens {
			if tok != "" && strings.Contains(val, tok) {
				return true
			}
		}
		return false
	}

	// 1. High-confidence literal secret detectors (never exempted by env lookup markers,
	//    and all matching patterns on the same line are reported without early return).
	for _, m := range rePrivateKey.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Privater Schlüssel (Private Key) im Diff erkannt",
			Snippet:  redactLine(content, m, "-----BEGIN ***REDACTED*** PRIVATE KEY-----"),
		})
	}

	for _, m := range reAWSAccessKey.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "AWS Access Key ID im Diff erkannt",
			Snippet:  redactLine(content, m, "AKIA***REDACTED***"),
		})
	}

	for _, m := range reGitHubToken.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		prefix := "gh_***REDACTED***"
		switch {
		case strings.HasPrefix(m, "github_pat_"):
			prefix = "github_pat_***REDACTED***"
		case strings.HasPrefix(m, "ghp_"):
			prefix = "ghp_***REDACTED***"
		}
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "GitHub Access Token im Diff erkannt",
			Snippet:  redactLine(content, m, prefix),
		})
	}

	for _, m := range reGitLabToken.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "GitLab Personal Access Token im Diff erkannt",
			Snippet:  redactLine(content, m, "glpat-***REDACTED***"),
		})
	}

	for _, m := range reAnthropicKey.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Anthropic API Key im Diff erkannt",
			Snippet:  redactLine(content, m, "sk-ant-***REDACTED***"),
		})
	}

	for _, m := range reOpenAIKey.FindAllString(content, -1) {
		if strings.HasPrefix(m, "sk-ant-") || matchedTokens[m] {
			continue
		}
		recordMatched(m)
		prefix := "sk-***REDACTED***"
		if strings.HasPrefix(m, "sk-proj-") {
			prefix = "sk-proj-***REDACTED***"
		}
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "OpenAI API Key im Diff erkannt",
			Snippet:  redactLine(content, m, prefix),
		})
	}

	for _, m := range reStripeKey.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		prefix := m[:8] + "***REDACTED***"
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Stripe Live API Key im Diff erkannt",
			Snippet:  redactLine(content, m, prefix),
		})
	}

	for _, m := range reGCPAPIKey.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Google Cloud (GCP) API Key im Diff erkannt",
			Snippet:  redactLine(content, m, "AIza***REDACTED***"),
		})
	}

	for _, m := range reSlackToken.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		prefix := m[:5] + "***REDACTED***"
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Slack Token im Diff erkannt",
			Snippet:  redactLine(content, m, prefix),
		})
	}

	for _, m := range reJWTToken.FindAllString(content, -1) {
		if matchedTokens[m] {
			continue
		}
		recordMatched(m)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Hardcodiertes JWT-Token im Diff erkannt",
			Snippet:  redactLine(content, m, "eyJ***REDACTED***"),
		})
	}

	for _, m := range reDBURIWithCreds.FindAllStringSubmatch(content, -1) {
		if len(m) < 4 {
			continue
		}
		fullURI, pass := m[0], m[2]
		if !isLikelyDBPassword(pass) || matchedTokens[fullURI] {
			continue
		}
		recordMatched(fullURI)
		recordMatched(pass)
		out = append(out, Finding{
			Severity: "critical",
			Category: "secret",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Datenbank-URI mit eingebetteten Zugangsdaten im Diff erkannt",
			Snippet:  redactLine(content, pass, "***REDACTED***"),
		})
	}

	// 2. Generic secret assignments (skip heuristic generic checks in test files;
	//    high-confidence key formats like sk-, ghp_, AKIA, BEGIN PRIVATE KEY are already caught above).
	if isTestFile(file) {
		return out
	}

	// Do NOT blanket-exempt lines containing env lookup markers;
	// instead skip only values that are themselves env lookups, and also catch hardcoded fallbacks.
	for _, idx := range reGenericSecret.FindAllStringSubmatchIndex(content, -1) {
		if len(idx) != 8 || idx[2] < 0 || idx[3] < 0 {
			continue
		}
		rawKey := content[idx[2]:idx[3]]
		keyName := strings.ToLower(rawKey)
		isQuoted := idx[4] >= 0 && idx[5] > idx[4]
		var val string
		if isQuoted {
			val = content[idx[4]:idx[5]]
		} else if idx[6] >= 0 && idx[7] > idx[6] {
			// In programming language source files, unquoted RHS tokens are code expressions
			// (DI lookups, method calls, type/variable references), never hardcoded string literals.
			if isSourceCodeFile(file) {
				continue
			}
			if !hasValidUnquotedTerminator(content, idx[7]) {
				continue
			}
			val = content[idx[6]:idx[7]]
			if isLikelyUnquotedCodeValue(val) {
				continue
			}
		} else {
			continue
		}
		if isEnvLookupValue(val) || alreadyCovered(val) {
			continue
		}
		if isLikelyRealSecret(keyName, val) {
			recordMatched(val)
			out = append(out, Finding{
				Severity: "critical",
				Category: "secret",
				Repo:     repoName,
				File:     file,
				Line:     lineNum,
				Message:  fmt.Sprintf("Möglicherweise hartcodiertes Secret (%s) im Diff erkannt", rawKey),
				Snippet:  redactLine(content, val, "***REDACTED***"),
			})
		}
	}

	for _, reFB := range []*regexp.Regexp{reEnvFallback, reEnvKeyFallback} {
		for _, m := range reFB.FindAllStringSubmatch(content, -1) {
			if len(m) != 3 {
				continue
			}
			keyName := strings.ToLower(m[1])
			val := m[2]
			if isEnvLookupValue(val) || alreadyCovered(val) {
				continue
			}
			if isLikelyRealSecret(keyName, val) {
				recordMatched(val)
				out = append(out, Finding{
					Severity: "critical",
					Category: "secret",
					Repo:     repoName,
					File:     file,
					Line:     lineNum,
					Message:  fmt.Sprintf("Hartcodiertes Fallback-Secret (%s) neben Env-Lookup im Diff erkannt", m[1]),
					Snippet:  redactLine(content, val, "***REDACTED***"),
				})
			}
		}
	}

	return out
}

func isEnvLookupValue(val string) bool {
	lv := strings.ToLower(strings.TrimSpace(val))
	for _, marker := range envLookupMarkers {
		if strings.Contains(lv, marker) {
			return true
		}
	}
	return false
}

func isTestFile(path string) bool {
	if path == "" {
		return false
	}
	lower := strings.ToLower(filepath.ToSlash(path))
	base := filepath.Base(lower)
	return strings.HasSuffix(base, "_test.go") ||
		strings.HasSuffix(base, "tests.cs") ||
		strings.HasSuffix(base, "test.cs") ||
		strings.HasSuffix(base, ".spec.ts") ||
		strings.HasSuffix(base, ".spec.tsx") ||
		strings.HasSuffix(base, ".test.ts") ||
		strings.HasSuffix(base, ".test.tsx") ||
		strings.HasSuffix(base, ".spec.js") ||
		strings.HasSuffix(base, ".spec.jsx") ||
		strings.HasSuffix(base, ".test.js") ||
		strings.HasSuffix(base, ".test.jsx") ||
		strings.HasSuffix(base, "_test.py") ||
		strings.HasPrefix(base, "test_") ||
		strings.HasSuffix(base, "test.java") ||
		strings.HasSuffix(base, "tests.java") ||
		strings.HasSuffix(base, "_test.rs") ||
		strings.Contains("/"+lower, "/tests/") ||
		strings.Contains("/"+lower, "/test/") ||
		strings.Contains("/"+lower, "/__tests__/") ||
		strings.Contains("/"+lower, "/fixtures/") ||
		strings.Contains("/"+lower, "/testdata/")
}

func isSourceCodeFile(path string) bool {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".go", ".cs", ".csx", ".fs", ".vb",
		".ts", ".tsx", ".mts", ".cts",
		".js", ".jsx", ".mjs", ".cjs",
		".py", ".pyi",
		".java", ".kt", ".kts", ".scala", ".groovy",
		".rs", ".rb", ".php",
		".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".hpp",
		".swift", ".m", ".mm", ".dart", ".lua", ".zig", ".ex", ".exs",
		".json", ".jsonc", ".toml":
		return true
	default:
		return false
	}
}

func hasValidUnquotedTerminator(content string, endIdx int) bool {
	if endIdx >= len(content) {
		return true
	}
	switch content[endIdx] {
	case ' ', '\t', '\r', '\n', ';', ',', '#', '}', ']':
		return true
	default:
		return false
	}
}

func isLikelyUnquotedCodeValue(val string) bool {
	v := strings.TrimSpace(val)
	if v == "" {
		return true
	}
	// Reject dotted identifier chains such as "scope.ServiceProvider.GetRequiredService"
	if strings.Contains(v, ".") {
		parts := strings.Split(v, ".")
		allIdent := true
		for _, p := range parts {
			if !isIdentifierToken(p) {
				allIdent = false
				break
			}
		}
		if allIdent {
			return true
		}
	}
	// Unquoted generic secret values in config/env files must contain at least one digit;
	// pure alphabetic/underscore/hyphen tokens are typically type names, enums, or variable references.
	for _, r := range v {
		if r >= '0' && r <= '9' {
			return false
		}
	}
	return true
}

func isIdentifierToken(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		isLetter := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || r == '_'
		isDigit := r >= '0' && r <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}

func isLikelyDBPassword(pass string) bool {
	p := strings.TrimSpace(pass)
	if len(p) < 4 {
		return false
	}
	if strings.Contains(p, "${") || strings.Contains(p, "{{") || (strings.HasPrefix(p, "<") && strings.HasSuffix(p, ">")) {
		return false
	}
	lp := strings.ToLower(p)
	for _, ph := range placeholderTokens {
		if strings.Contains(lp, ph) {
			return false
		}
	}
	switch lp {
	case "pass", "password", "passwd", "secret", "postgres", "root", "admin", "user":
		return false
	}
	return true
}

func isLikelyRealSecret(lowerKey, value string) bool {
	v := strings.TrimSpace(value)
	if len(v) < 10 {
		return false
	}
	// Ignore paths, URLs, templates, and natural-language sentences with whitespace
	if strings.ContainsAny(v, " \t") {
		return false
	}
	if strings.HasPrefix(v, "/") || strings.HasPrefix(v, "./") || strings.HasPrefix(v, "../") {
		return false
	}
	lv := strings.ToLower(v)
	if strings.HasPrefix(lv, "http://") || strings.HasPrefix(lv, "https://") || strings.HasPrefix(lv, "ws://") || strings.HasPrefix(lv, "wss://") {
		return false
	}
	if strings.Contains(v, "${") || strings.Contains(v, "{{") || (strings.HasPrefix(v, "<") && strings.HasSuffix(v, ">")) {
		return false
	}
	for _, suf := range nonSecretKeySuffixes {
		if strings.HasSuffix(lowerKey, suf) && lowerKey != suf {
			return false
		}
	}
	for _, ph := range placeholderTokens {
		if strings.Contains(lv, ph) {
			return false
		}
	}
	// Reject low-diversity strings like "aaaaaaaaaaaa" or "000000000000"
	uniq := make(map[rune]bool)
	for _, r := range v {
		uniq[r] = true
	}
	if len(uniq) < 4 {
		return false
	}
	return true
}

func redactLine(line, secret, replacement string) string {
	masked := strings.TrimSpace(line)
	if secret != "" {
		masked = strings.ReplaceAll(masked, secret, replacement)
	}
	// Defense in depth: mask any other known token patterns on the same line
	masked = rePrivateKey.ReplaceAllString(masked, "-----BEGIN ***REDACTED*** PRIVATE KEY-----")
	masked = reAWSAccessKey.ReplaceAllString(masked, "AKIA***REDACTED***")
	masked = reGitHubToken.ReplaceAllString(masked, "gh_***REDACTED***")
	masked = reGitLabToken.ReplaceAllString(masked, "glpat-***REDACTED***")
	masked = reAnthropicKey.ReplaceAllString(masked, "sk-ant-***REDACTED***")
	masked = reOpenAIKey.ReplaceAllString(masked, "sk-***REDACTED***")
	masked = reStripeKey.ReplaceAllString(masked, "sk_live_***REDACTED***")
	masked = reGCPAPIKey.ReplaceAllString(masked, "AIza***REDACTED***")
	masked = reSlackToken.ReplaceAllString(masked, "xox-***REDACTED***")
	masked = reJWTToken.ReplaceAllString(masked, "eyJ***REDACTED***")
	masked = reDBURIWithCreds.ReplaceAllStringFunc(masked, func(u string) string {
		if m := reDBURIWithCreds.FindStringSubmatch(u); len(m) >= 4 {
			return strings.Replace(u, ":"+m[2]+"@", ":***REDACTED***@", 1)
		}
		return "***REDACTED***"
	})
	return clipSnippet(masked)
}

func detectDebugFindings(repoName, file string, lineNum int, content string) []Finding {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return nil
	}
	var out []Finding
	if reConsoleLog.MatchString(content) {
		out = append(out, Finding{
			Severity: "warning",
			Category: "debug",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Debug-Rest erkannt: console.log(...)",
			Snippet:  clipSnippet(trimmed),
		})
	}
	if reDebugger.MatchString(content) {
		out = append(out, Finding{
			Severity: "warning",
			Category: "debug",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Debug-Rest erkannt: debugger;",
			Snippet:  clipSnippet(trimmed),
		})
	}
	if reFmtDebug.MatchString(content) {
		out = append(out, Finding{
			Severity: "warning",
			Category: "debug",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Debug-Rest erkannt: fmt.Println(\"DEBUG...\")",
			Snippet:  clipSnippet(trimmed),
		})
	}
	if rePdbTrace.MatchString(content) {
		out = append(out, Finding{
			Severity: "warning",
			Category: "debug",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Debug-Rest erkannt: pdb.set_trace()",
			Snippet:  clipSnippet(trimmed),
		})
	}
	if reTodoRemove.MatchString(content) {
		out = append(out, Finding{
			Severity: "warning",
			Category: "debug",
			Repo:     repoName,
			File:     file,
			Line:     lineNum,
			Message:  "Temporärer Marker erkannt: TODO(remove)",
			Snippet:  clipSnippet(trimmed),
		})
	}
	return out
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

func resolveRepoTargets(ws config.Workspace, layerFilter string) ([]repoTarget, error) {
	filter := strings.TrimSpace(layerFilter)
	if len(ws.Layers) == 0 {
		if filter != "" && filter != "root" {
			return nil, fmt.Errorf("layer %q not found", filter)
		}
		name := fallbackString(ws.Name, filepath.Base(ws.Path))
		if name == "" || name == "." || name == "/" {
			name = "root"
		}
		return []repoTarget{
			{
				id:   "root",
				name: name,
				path: ws.Path,
			},
		}, nil
	}

	targets := make([]repoTarget, 0, len(ws.Layers))
	for _, l := range ws.Layers {
		if filter != "" && l.ID != filter {
			continue
		}
		targets = append(targets, repoTarget{
			id:   l.ID,
			name: fallbackString(l.Name, l.ID),
			path: resolveLayerPath(ws.Path, l.Path),
		})
	}
	if filter != "" && len(targets) == 0 {
		return nil, fmt.Errorf("layer %q not found", filter)
	}
	return targets, nil
}

func resolveLayerPath(wsPath, layerPath string) string {
	p := strings.TrimSpace(layerPath)
	if p == "" {
		return wsPath
	}
	p = config.ExpandHome(p)
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Clean(filepath.Join(wsPath, p))
}

func collectRepoDiffByScope(ctx context.Context, repoPath, scopeMode, rangeSpec string) (string, error) {
	switch scopeMode {
	case "staged":
		return runGit(ctx, repoPath, "diff", "--cached")
	case "range":
		return runGit(ctx, repoPath, "diff", rangeSpec, "--")
	default:
		return collectRepoDiff(ctx, repoPath)
	}
}

func collectRepoDiff(ctx context.Context, repoPath string) (string, error) {
	// `git diff HEAD` includes both staged and unstaged changes against HEAD.
	if out, err := runGit(ctx, repoPath, "diff", "HEAD"); err == nil {
		return out, nil
	}

	// Fallback for repositories without any commits yet (unborn HEAD):
	// collect staged (`--cached`) and unstaged (`git diff`) changes.
	var combined strings.Builder
	staged, errStaged := runGit(ctx, repoPath, "diff", "--cached")
	unstaged, errUnstaged := runGit(ctx, repoPath, "diff")
	if errStaged != nil && errUnstaged != nil {
		return "", errUnstaged
	}
	if strings.TrimSpace(staged) != "" {
		combined.WriteString(staged)
		if !strings.HasSuffix(staged, "\n") {
			combined.WriteString("\n")
		}
	}
	if strings.TrimSpace(unstaged) != "" {
		combined.WriteString(unstaged)
	}
	return combined.String(), nil
}

// ScanUntrackedFiles discovers untracked non-ignored files in repoPath via
// `git -c core.quotepath=false ls-files --others --exclude-standard -z`,
// checks paths against protected/secret file rules, applies size (512 KiB) and
// binary (NUL byte in first 8 KiB) guards, and scans text contents against all
// secret and debug rules so newly created .env files, keys, or secrets block SafeToCommit.
func ScanUntrackedFiles(ctx context.Context, repoName, repoPath string) (findings []Finding, changedFiles, additions int, touchedPaths []string, syntheticDiff string) {
	findings = []Finding{}
	touchedPaths = []string{}

	if strings.TrimSpace(repoPath) == "" {
		return findings, 0, 0, touchedPaths, ""
	}
	if ctx == nil {
		ctx = context.Background()
	}

	rawList, err := runGit(ctx, repoPath, "-c", "core.quotepath=false", "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil || rawList == "" {
		return findings, 0, 0, touchedPaths, ""
	}

	rawPaths := strings.Split(rawList, "\x00")
	relPaths := make([]string, 0, len(rawPaths))
	seen := make(map[string]bool, len(rawPaths))
	for _, raw := range rawPaths {
		p := normalizeDiffPath(raw)
		if p == "" || strings.HasPrefix(p, "../") || p == ".." || seen[p] {
			continue
		}
		seen[p] = true
		relPaths = append(relPaths, p)
	}
	sort.Strings(relPaths)

	var diffBuf strings.Builder
	for _, p := range relPaths {
		changedFiles++
		touchedPaths = append(touchedPaths, p)

		protected := isProtectedPath(p)
		if protected {
			findings = append(findings, Finding{
				Severity: "critical",
				Category: "protection",
				Repo:     repoName,
				File:     p,
				Message:  fmt.Sprintf("Geschützter Pfad (untracked) im Repository erkannt: %s", p),
			})
		}

		largeReported := false
		if isMinifiedBundle(p) {
			largeReported = true
			findings = append(findings, Finding{
				Severity: "info",
				Category: "large_file",
				Repo:     repoName,
				File:     p,
				Message:  fmt.Sprintf("Minifizierte oder gebündelte Datei (untracked): %s", p),
			})
		}

		fullPath := filepath.Join(repoPath, filepath.FromSlash(p))
		info, statErr := os.Lstat(fullPath)
		if statErr != nil || !info.Mode().IsRegular() {
			continue
		}
		if info.Size() > maxUntrackedFileBytes {
			if !largeReported {
				findings = append(findings, Finding{
					Severity: "info",
					Category: "large_file",
					Repo:     repoName,
					File:     p,
					Message:  fmt.Sprintf("Große untracked Datei (%d Bytes > %d Bytes) — Inhaltsscan übersprungen", info.Size(), maxUntrackedFileBytes),
				})
			}
			continue
		}

		rawBytes, readErr := os.ReadFile(fullPath)
		if readErr != nil {
			continue
		}
		if len(rawBytes) > maxUntrackedFileBytes {
			continue
		}

		// Binary guard: skip text scanning if first 8 KiB contain a NUL byte.
		sniffLen := len(rawBytes)
		if sniffLen > binarySniffBytes {
			sniffLen = binarySniffBytes
		}
		if bytes.IndexByte(rawBytes[:sniffLen], 0) >= 0 {
			if !largeReported {
				findings = append(findings, Finding{
					Severity: "info",
					Category: "large_file",
					Repo:     repoName,
					File:     p,
					Message:  fmt.Sprintf("Binärdatei (untracked) erkannt: %s", p),
				})
			}
			continue
		}

		text := string(rawBytes)
		lines := strings.Split(text, "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}

		fileAdds := len(lines)
		additions += fileAdds

		for i, rawLine := range lines {
			lineNum := i + 1
			line := strings.TrimSuffix(rawLine, "\r")

			if len(line) > minifiedLineLength && isWebAsset(p) && !largeReported {
				largeReported = true
				findings = append(findings, Finding{
					Severity: "info",
					Category: "large_file",
					Repo:     repoName,
					File:     p,
					Line:     lineNum,
					Message:  fmt.Sprintf("Sehr lange Zeile (%d Zeichen) deutet auf minifiziertes Bundle hin", len(line)),
				})
			}

			if !hasInlineIgnore(line) {
				findings = append(findings, detectSecretFindings(repoName, p, lineNum, line)...)
				findings = append(findings, detectDebugFindings(repoName, p, lineNum, line)...)
			}
		}

		if !largeReported {
			if fileAdds > largeFileLineLimit {
				findings = append(findings, Finding{
					Severity: "info",
					Category: "large_file",
					Repo:     repoName,
					File:     p,
					Message:  fmt.Sprintf("Große neue Datei (%d Zeilen, Schwellwert %d)", fileAdds, largeFileLineLimit),
				})
			} else if isLockfile(p) && fileAdds > lockfileLineLimit {
				findings = append(findings, Finding{
					Severity: "info",
					Category: "large_file",
					Repo:     repoName,
					File:     p,
					Message:  fmt.Sprintf("Lockfile-Rauschen (untracked, %d Zeilen)", fileAdds),
				})
			}
		}

		// Include concise synthetic unified diff only for non-protected files (avoid leaking raw secrets from .env/keys into prompts).
		if !protected && diffBuf.Len() < maxDiffBytes {
			fmt.Fprintf(&diffBuf, "diff --git a/%s b/%s\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", p, p, p, fileAdds)
			for _, rawLine := range lines {
				if diffBuf.Len() >= maxDiffBytes {
					break
				}
				diffBuf.WriteByte('+')
				diffBuf.WriteString(strings.TrimSuffix(rawLine, "\r"))
				diffBuf.WriteByte('\n')
			}
		}
	}

	return findings, changedFiles, additions, touchedPaths, diffBuf.String()
}

// CodeFence returns a backtick fence longer than any backtick run in content, so untrusted content
// (diffs, comments) cannot close the fence and smuggle instructions into a prompt.
func CodeFence(content string) string {
	fence := "```"
	for strings.Contains(content, fence) {
		fence += "`"
	}
	return fence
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
		"LANGUAGE=C",
	)
	out := cappedBuffer{max: maxGitOutputBytes}
	var stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if out.over {
			return "", fmt.Errorf("git %s: %w (%d bytes)", strings.Join(args, " "), errGitOutputTooLarge, maxGitOutputBytes)
		}
		return "", fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out.buf.String(), nil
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

// maxGitOutputBytes bounds buffered git stdout so a huge diff in a hostile repo cannot exhaust memory.
var maxGitOutputBytes = 64 << 20

var errGitOutputTooLarge = errors.New("git output exceeds size limit")

// cappedBuffer must not embed bytes.Buffer: its ReadFrom would let io.Copy bypass Write.
type cappedBuffer struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.max {
		b.over = true
		return 0, errGitOutputTooLarge
	}
	return b.buf.Write(p)
}
