package gitops

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const chgMaxUntrackedDiffBytes = 64 * 1024

// FileDiff returns the unified diff for a single file (staged or unstaged).
// For untracked files when staged is false, it synthesizes a unified diff preview capped at 64KB.
func FileDiff(ctx context.Context, repoPath, filePath string, staged bool) (string, error) {
	cleanRel, absPath, err := chgSafeAbsPath(repoPath, filePath)
	if err != nil {
		return "", err
	}

	if staged {
		out, err := runGit(ctx, repoPath, "diff", "--cached", "--", cleanRel)
		if err != nil {
			return "", err
		}
		return out, nil
	}

	out, err := runGit(ctx, repoPath, "diff", "--", cleanRel)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(out) != "" {
		return out, nil
	}

	// If tracked, empty diff means no unstaged changes.
	if chgIsTracked(ctx, repoPath, cleanRel) {
		return "", nil
	}

	// Untracked file inside repoPath: synthesize a unified diff preview.
	return chgSynthesizeUntrackedDiff(repoPath, cleanRel, absPath)
}

// --- Unexported helpers (all strictly prefixed with `chg`) ---

func chgSynthesizeUntrackedDiff(repoRoot, cleanRel, absPath string) (string, error) {
	info, err := os.Lstat(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", nil
	}

	absRoot, err := filepath.Abs(filepath.Clean(repoRoot))
	if err != nil {
		return "", fmt.Errorf("resolve repository root: %w", err)
	}
	relPath := filepath.FromSlash(cleanRel)
	f, err := os.OpenInRoot(absRoot, relPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	defer f.Close()

	if fi, err := f.Stat(); err != nil {
		return "", err
	} else if !fi.Mode().IsRegular() {
		return "", nil
	}

	data, err := io.ReadAll(io.LimitReader(f, chgMaxUntrackedDiffBytes+1))
	if err != nil {
		return "", err
	}

	var sb strings.Builder
	sb.WriteString("diff --git a/")
	sb.WriteString(cleanRel)
	sb.WriteString(" b/")
	sb.WriteString(cleanRel)
	sb.WriteString("\nnew file mode 100644\n")

	if bytes.IndexByte(data, 0) >= 0 {
		sb.WriteString("Binary files /dev/null and b/")
		sb.WriteString(cleanRel)
		sb.WriteString(" differ\n")
		return sb.String(), nil
	}

	truncated := false
	text := string(data)
	if len(data) > chgMaxUntrackedDiffBytes {
		text = TruncateUTF8(text, chgMaxUntrackedDiffBytes)
		truncated = true
	}

	sb.WriteString("--- /dev/null\n+++ b/")
	sb.WriteString(cleanRel)
	sb.WriteString("\n")

	if len(text) == 0 {
		return sb.String(), nil
	}

	hasTrailingNewline := strings.HasSuffix(text, "\n")
	trimmed := strings.TrimSuffix(text, "\n")
	lines := strings.Split(trimmed, "\n")

	sb.WriteString(fmt.Sprintf("@@ -0,0 +1,%d @@\n", len(lines)))
	for _, line := range lines {
		sb.WriteByte('+')
		sb.WriteString(line)
		sb.WriteByte('\n')
	}
	if !hasTrailingNewline && !truncated {
		sb.WriteString("\\ No newline at end of file\n")
	}
	if truncated {
		sb.WriteString("... (preview truncated at 64KB)\n")
	}
	return sb.String(), nil
}
