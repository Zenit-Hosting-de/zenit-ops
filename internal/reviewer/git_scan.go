package reviewer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

const (
	maxUntrackedFileBytes = 512 * 1024      // 512 KiB size guard for untracked files
	binarySniffBytes      = 8 * 1024        // inspect first 8 KiB for NUL bytes
	maxGitStdoutBytes     = 4 * 1024 * 1024 // 4 MiB stdout cap for git commands
	maxGitStderrBytes     = 128 * 1024      // 128 KiB stderr cap for git commands
)

var reGitRange = regexp.MustCompile(`^[A-Za-z0-9._/@~^+-]+(?:\.\.\.?)[A-Za-z0-9._/@~^+-]+$`)

type repoTarget struct {
	id   string
	name string
	path string
}

// limitedBuffer captures up to limit bytes and discards any excess without returning an error.
type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	rem := b.limit - b.buf.Len()
	if rem > 0 {
		if len(p) <= rem {
			_, _ = b.buf.Write(p)
		} else {
			_, _ = b.buf.Write(p[:rem])
			b.truncated = true
		}
	} else if len(p) > 0 {
		b.truncated = true
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *limitedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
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

	if strings.TrimSpace(ws.Path) != "" {
		if _, err := validateRepoRoot(ws.Path); errors.Is(err, config.ErrProtectedPath) {
			return Report{}, "", fmt.Errorf("workspace root %q: %w", ws.Path, config.ErrProtectedPath)
		}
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
		resolvedPath, err := validateRepoRoot(t.path)
		if err != nil {
			if errors.Is(err, config.ErrProtectedPath) {
				return Report{}, "", fmt.Errorf("repo root %q: %w", t.path, config.ErrProtectedPath)
			}
			continue
		}
		if seenRepoPaths[resolvedPath] {
			continue
		}
		seenRepoPaths[resolvedPath] = true

		st := gitops.Status(ctx, resolvedPath)
		if !st.IsGitRepo {
			continue
		}
		rep.ScannedRepos++

		diffText, _ := collectRepoDiffByScope(ctx, resolvedPath, scopeMode, rangeSpec)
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
			redactedDiff := redactUnifiedDiff(diffText)
			repoDiffBuf.WriteString(redactedDiff)
			if !strings.HasSuffix(redactedDiff, "\n") {
				repoDiffBuf.WriteString("\n")
			}
		}

		// Untracked files belong only to the "working" scope.
		if scopeMode == "working" {
			uFindings, uChanged, uAdds, uPaths, uDiff := ScanUntrackedFiles(ctx, t.name, resolvedPath)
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

// validateRepoRoot checks repoPath against config.IsProtectedPath in raw, absolute,
// and symlink-resolved forms (including dangling symlink targets) before scanning or running git.
func validateRepoRoot(repoPath string) (string, error) {
	trimmed := strings.TrimSpace(repoPath)
	if trimmed == "" {
		return "", os.ErrNotExist
	}
	if config.IsProtectedPath(trimmed) {
		return "", config.ErrProtectedPath
	}
	absPath, err := filepath.Abs(trimmed)
	if err != nil {
		return "", err
	}
	if config.IsProtectedPath(absPath) {
		return "", config.ErrProtectedPath
	}
	resolved, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		if target, rlErr := os.Readlink(absPath); rlErr == nil {
			if !filepath.IsAbs(target) {
				target = filepath.Join(filepath.Dir(absPath), target)
			}
			if config.IsProtectedPath(target) {
				return "", config.ErrProtectedPath
			}
		}
		return "", err
	}
	if config.IsProtectedPath(resolved) {
		return "", config.ErrProtectedPath
	}
	return resolved, nil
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
	if strings.HasPrefix(p, "~/") || p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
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
// rejects protected roots and skips protected/secret files before reading,
// enforces os.OpenRoot + EvalSymlinks containment and bounded reads (512 KiB),
// applies binary (NUL byte in first 8 KiB) guards, and scans text contents against
// all secret and debug rules while redacting lines embedded in the synthetic diff.
func ScanUntrackedFiles(ctx context.Context, repoName, repoPath string) (findings []Finding, changedFiles, additions int, touchedPaths []string, syntheticDiff string) {
	findings = []Finding{}
	touchedPaths = []string{}

	if strings.TrimSpace(repoPath) == "" {
		return findings, 0, 0, touchedPaths, ""
	}
	if ctx == nil {
		ctx = context.Background()
	}

	resolvedRoot, err := validateRepoRoot(repoPath)
	if err != nil {
		return findings, 0, 0, touchedPaths, ""
	}

	rawList, err := runGit(ctx, resolvedRoot, "-c", "core.quotepath=false", "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil || rawList == "" {
		return findings, 0, 0, touchedPaths, ""
	}

	root, err := os.OpenRoot(resolvedRoot)
	if err != nil {
		return findings, 0, 0, touchedPaths, ""
	}
	defer root.Close()

	rawPaths := strings.Split(rawList, "\x00")
	relPaths := make([]string, 0, len(rawPaths))
	seen := make(map[string]bool, len(rawPaths))
	for _, raw := range rawPaths {
		p := normalizeDiffPath(raw)
		if p == "" || !filepath.IsLocal(filepath.FromSlash(p)) || seen[p] {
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

		// Skip protected/secret files (e.g. .env, .pem, .key, id_rsa) BEFORE stat/read/diff embedding.
		if isProtectedPath(p) {
			findings = append(findings, Finding{
				Severity: "critical",
				Category: "protection",
				Repo:     repoName,
				File:     p,
				Message:  fmt.Sprintf("Geschützter Pfad (untracked) im Repository erkannt: %s", p),
			})
			continue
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

		rawBytes, fileSize, oversized, readErr := readUntrackedFileBounded(root, resolvedRoot, p)
		if errors.Is(readErr, config.ErrProtectedPath) {
			findings = append(findings, Finding{
				Severity: "critical",
				Category: "protection",
				Repo:     repoName,
				File:     p,
				Message:  fmt.Sprintf("Geschützter Pfad (untracked) im Repository erkannt: %s", p),
			})
			continue
		}
		if readErr != nil {
			continue
		}
		if oversized {
			if !largeReported {
				findings = append(findings, Finding{
					Severity: "info",
					Category: "large_file",
					Repo:     repoName,
					File:     p,
					Message:  fmt.Sprintf("Große untracked Datei (%d Bytes > %d Bytes) — Inhaltsscan übersprungen", fileSize, maxUntrackedFileBytes),
				})
			}
			continue
		}
		if rawBytes == nil {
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

		// Include concise synthetic unified diff for non-protected files with secret-bearing lines redacted.
		if diffBuf.Len() < maxDiffBytes {
			fmt.Fprintf(&diffBuf, "diff --git a/%s b/%s\n--- /dev/null\n+++ b/%s\n@@ -0,0 +1,%d @@\n", p, p, p, fileAdds)
			allowUnquoted := !isSourceCodeFile(p)
			inPrivateKey := false
			for _, rawLine := range lines {
				if diffBuf.Len() >= maxDiffBytes {
					break
				}
				cleanLine := strings.TrimSuffix(rawLine, "\r")
				redactedLine, nextInKey := redactLineWithKeyState(cleanLine, inPrivateKey, allowUnquoted)
				inPrivateKey = nextInKey
				diffBuf.WriteByte('+')
				diffBuf.WriteString(redactedLine)
				diffBuf.WriteByte('\n')
			}
		}
	}

	return findings, changedFiles, additions, touchedPaths, diffBuf.String()
}

// readUntrackedFileBounded verifies symlink/containment invariants via os.Root.Lstat,
// filepath.EvalSymlinks, and os.SameFile, and reads at most maxUntrackedFileBytes bytes.
func readUntrackedFileBounded(root *os.Root, resolvedRepo, relPath string) (data []byte, size int64, oversized bool, err error) {
	nativeRel := filepath.FromSlash(relPath)
	if nativeRel == "" || !filepath.IsLocal(nativeRel) {
		return nil, 0, false, nil
	}

	linfo, err := root.Lstat(nativeRel)
	if err != nil {
		return nil, 0, false, err
	}
	if !linfo.Mode().IsRegular() {
		return nil, 0, false, nil
	}

	joined := filepath.Join(resolvedRepo, nativeRel)
	evalTarget, err := filepath.EvalSymlinks(joined)
	if err != nil {
		return nil, 0, false, err
	}
	relReal, err := filepath.Rel(resolvedRepo, evalTarget)
	if err != nil || !filepath.IsLocal(relReal) || relReal == "." {
		return nil, 0, false, nil
	}
	if isProtectedPath(filepath.ToSlash(relReal)) || config.IsProtectedPath(evalTarget) {
		return nil, 0, false, config.ErrProtectedPath
	}

	if linfo.Size() > maxUntrackedFileBytes {
		return nil, linfo.Size(), true, nil
	}

	f, err := root.Open(nativeRel)
	if err != nil {
		return nil, 0, false, err
	}
	defer f.Close()

	finfo, err := f.Stat()
	if err != nil {
		return nil, 0, false, err
	}
	if !finfo.Mode().IsRegular() || !os.SameFile(linfo, finfo) {
		return nil, 0, false, nil
	}
	if finfo.Size() > maxUntrackedFileBytes {
		return nil, finfo.Size(), true, nil
	}

	rawBytes, err := io.ReadAll(io.LimitReader(f, maxUntrackedFileBytes+1))
	if err != nil {
		return nil, 0, false, err
	}
	if int64(len(rawBytes)) > maxUntrackedFileBytes {
		return nil, int64(len(rawBytes)), true, nil
	}
	return rawBytes, int64(len(rawBytes)), false, nil
}

func runGit(ctx context.Context, repoPath string, args ...string) (string, error) {
	if _, err := validateRepoRoot(repoPath); errors.Is(err, config.ErrProtectedPath) {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}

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
	out := &limitedBuffer{limit: maxGitStdoutBytes}
	stderr := &limitedBuffer{limit: maxGitStderrBytes}
	cmd.Stdout = out
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		errText := strings.TrimSpace(stderr.String())
		if stderr.Truncated() {
			errText += " ...[truncated]"
		}
		return "", fmt.Errorf("git %s: %w (%s)", strings.Join(args, " "), err, errText)
	}
	return out.String(), nil
}
