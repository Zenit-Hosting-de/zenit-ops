package worktree

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

// Diff returns changed files, diff stat, and a bounded unified diff against the
// worktree's base branch (<baseRef>...HEAD) plus uncommitted changes and untracked file previews.
func Diff(ctx context.Context, wtPath string, maxBytes int) (DiffSummary, error) {
	return DiffAgainst(ctx, wtPath, "", maxBytes)
}

// DiffAgainst returns changed files, diff stat, and a bounded unified diff comparing
// the worktree against baseRef (auto-detected from the main worktree branch when empty),
// including both committed branch changes (<baseRef>...HEAD), uncommitted working-tree
// modifications, and synthesized unified diff previews for untracked files.
func DiffAgainst(ctx context.Context, wtPath, baseRef string, maxBytes int) (DiffSummary, error) {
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

	wtStatus := gitops.WorkingStatus(ctx, canonWT)
	if !wtStatus.IsGitRepo {
		return summary, fmt.Errorf("Pfad ist kein gültiger Git-Worktree: %s", canonWT)
	}

	effectiveBase := strings.TrimSpace(baseRef)
	if effectiveBase != "" {
		validated, vErr := validateRef(effectiveBase)
		if vErr != nil {
			return summary, vErr
		}
		effectiveBase = validated
	} else {
		effectiveBase = detectWorktreeBaseBranch(ctx, canonWT, wtStatus.Branch)
	}

	if maxBytes <= 0 {
		maxBytes = DefaultMaxDiffBytes
	}

	summary.Path = canonWT
	summary.Branch = wtStatus.Branch

	seenFiles := make(map[string]struct{})
	addChangedFile := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		if _, exists := seenFiles[p]; exists {
			return
		}
		seenFiles[p] = struct{}{}
		summary.ChangedFiles = append(summary.ChangedFiles, p)
	}

	mergeBase := ""
	if effectiveBase != "" {
		if mbOut, _, mbErr := runGit(ctx, canonWT, "merge-base", effectiveBase, "HEAD"); mbErr == nil {
			mergeBase = strings.TrimSpace(mbOut)
		}
	}

	var statOut, diffOut string
	if mergeBase != "" {
		summary.BaseBranch = effectiveBase
		if cntOut, _, cntErr := runGit(ctx, canonWT, "rev-list", "--count", mergeBase+"..HEAD"); cntErr == nil {
			if n, convErr := strconv.Atoi(strings.TrimSpace(cntOut)); convErr == nil && n >= 0 {
				summary.CommitCount = n
			}
		}

		// Record committed branch files (<baseRef>...HEAD) plus net working-tree diff files.
		if committedOut, _, cErr := runGit(ctx, canonWT, "diff", "--name-only", mergeBase, "HEAD", "--"); cErr == nil {
			for _, f := range splitNonEmptyLines(committedOut) {
				addChangedFile(f)
			}
		}
		if netFilesOut, _, nErr := runGit(ctx, canonWT, "diff", "--name-only", mergeBase, "--"); nErr == nil {
			for _, f := range splitNonEmptyLines(netFilesOut) {
				addChangedFile(f)
			}
		}

		// Diffing mergeBase against working tree captures committed <baseRef>...HEAD
		// PLUS all staged and unstaged uncommitted modifications without duplicate hunks.
		statOut, _, _ = runGit(ctx, canonWT, "diff", "--stat", mergeBase, "--")
		diffOut, _, _ = runGit(ctx, canonWT, "diff", mergeBase, "--")
	} else {
		var statErr error
		statOut, _, statErr = runGit(ctx, canonWT, "diff", "--stat", "HEAD", "--")
		if statErr != nil {
			// Fallback for repositories without an initial commit (unborn HEAD).
			statOut, _, _ = runGit(ctx, canonWT, "diff", "--stat", "--")
		}

		var diffErr error
		diffOut, _, diffErr = runGit(ctx, canonWT, "diff", "HEAD", "--")
		if diffErr != nil {
			diffOut, _, _ = runGit(ctx, canonWT, "diff", "--")
		}
	}

	for _, f := range wtStatus.Files {
		addChangedFile(f.Path)
	}

	// Collect untracked files and append bounded unified diff previews.
	untrackedPaths := make([]string, 0, len(wtStatus.Untracked))
	seenUntracked := make(map[string]struct{}, len(wtStatus.Untracked))
	for _, uf := range wtStatus.Untracked {
		p := strings.TrimSpace(uf.Path)
		if p != "" {
			if _, ok := seenUntracked[p]; !ok {
				seenUntracked[p] = struct{}{}
				untrackedPaths = append(untrackedPaths, p)
				addChangedFile(p)
			}
		}
	}
	for _, f := range wtStatus.Files {
		if f.Status == "?" || f.Status == "??" {
			p := strings.TrimSpace(f.Path)
			if p != "" {
				if _, ok := seenUntracked[p]; !ok {
					seenUntracked[p] = struct{}{}
					untrackedPaths = append(untrackedPaths, p)
				}
			}
		}
	}

	var statBuf strings.Builder
	if trimmedStat := strings.TrimSpace(statOut); trimmedStat != "" {
		statBuf.WriteString(trimmedStat)
	}

	var diffBuf strings.Builder
	diffBuf.WriteString(diffOut)
	truncated := len(diffOut) > maxBytes

	for _, relPath := range untrackedPaths {
		if statBuf.Len() > 0 {
			statBuf.WriteByte('\n')
		}
		fmt.Fprintf(&statBuf, " %s | (untracked)", relPath)

		if diffBuf.Len() > maxBytes {
			truncated = true
			continue
		}
		preview, pErr := gitops.FileDiff(ctx, canonWT, relPath, false)
		if pErr != nil || strings.TrimSpace(preview) == "" {
			continue
		}
		if diffBuf.Len() > 0 && !strings.HasSuffix(diffBuf.String(), "\n") {
			diffBuf.WriteByte('\n')
		}
		diffBuf.WriteString(preview)
	}

	summary.Stat = strings.TrimSpace(statBuf.String())

	combinedDiff := diffBuf.String()
	if len(combinedDiff) > maxBytes {
		summary.Diff = truncateUTF8(combinedDiff, maxBytes)
		summary.Truncated = true
	} else {
		summary.Diff = combinedDiff
		summary.Truncated = truncated
	}

	return summary, nil
}

func detectWorktreeBaseBranch(ctx context.Context, canonWT, currentBranch string) string {
	stdout, _, err := runGit(ctx, canonWT, "worktree", "list", "--porcelain")
	if err != nil {
		return ""
	}
	entries := parseWorktreePorcelain(stdout)
	if len(entries) == 0 {
		return ""
	}
	mainWT := entries[0]
	mainCanon := canonicalPath(mainWT.Path)
	if mainCanon == canonWT {
		return ""
	}
	mainBranch := strings.TrimSpace(mainWT.Branch)
	if mainBranch == "" || mainBranch == strings.TrimSpace(currentBranch) {
		return ""
	}
	return mainBranch
}

func truncateUTF8(s string, maxBytes int) string {
	return gitops.TruncateUTF8(s, maxBytes)
}
