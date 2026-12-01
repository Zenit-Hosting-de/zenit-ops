package codeindex

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	maxScanFileSize        = 512 * 1024 // 512 KB
	defaultSearchLimit     = 100
	maxSearchLimit         = 300
	defaultTodoLimit       = 200
	maxTodoLimit           = 500
	defaultPreviewMaxLines = 400
	maxPreviewMaxLines     = 2000
	maxPreviewBytes        = 64 * 1024 // 64 KB
	maxSnippetRunes        = 300
	binarySniffBytes       = 8192
)

var (
	// ErrPathTraversal is returned when a preview path attempts to escape the repository root.
	ErrPathTraversal = errors.New("invalid file path: path traversal outside repository is not allowed")
	// ErrBinaryFile is returned when a file preview targets a binary file.
	ErrBinaryFile = errors.New("file appears to be binary and cannot be previewed")

	errLimitReached = errors.New("result limit reached")
)

// RepoTarget identifies a repository (or architectural layer) to index/search.
type RepoTarget struct {
	LayerID   string
	LayerName string
	RepoPath  string
}

// SearchMatch represents a single matching line across a workspace's repositories.
type SearchMatch struct {
	LayerID   string `json:"layerId"`
	LayerName string `json:"layerName"`
	RepoPath  string `json:"repoPath"`
	File      string `json:"file"`
	Line      int    `json:"line"`
	Text      string `json:"text"`
}

// TodoItem represents an actionable code comment marker (TODO, FIXME, HACK, BUG).
type TodoItem struct {
	LayerID   string `json:"layerId"`
	LayerName string `json:"layerName"`
	File      string `json:"file"`
	Line      int    `json:"line"`
	Kind      string `json:"kind"`
	Text      string `json:"text"`
}

// FilePreview contains a bounded text excerpt of a single repository file.
type FilePreview struct {
	LayerID   string `json:"layerId"`
	File      string `json:"file"`
	Content   string `json:"content"`
	Lines     int    `json:"lines"`
	Truncated bool   `json:"truncated"`
}

var skipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"target":       true,
	"vendor":       true,
	".claude":      true,
	".angular":     true,
	".next":        true,
	".nuxt":        true,
	"__pycache__":  true,
	".venv":        true,
	".cache":       true,
	"coverage":     true,
}

var binaryExts = map[string]bool{
	".png":    true,
	".jpg":    true,
	".jpeg":   true,
	".gif":    true,
	".webp":   true,
	".bmp":    true,
	".ico":    true,
	".pdf":    true,
	".zip":    true,
	".tar":    true,
	".gz":     true,
	".tgz":    true,
	".bz2":    true,
	".xz":     true,
	".7z":     true,
	".rar":    true,
	".woff":   true,
	".woff2":  true,
	".ttf":    true,
	".eot":    true,
	".otf":    true,
	".mp3":    true,
	".mp4":    true,
	".mov":    true,
	".avi":    true,
	".mkv":    true,
	".wav":    true,
	".flac":   true,
	".exe":    true,
	".dll":    true,
	".so":     true,
	".dylib":  true,
	".a":      true,
	".o":      true,
	".obj":    true,
	".class":  true,
	".jar":    true,
	".war":    true,
	".pyc":    true,
	".pyo":    true,
	".wasm":   true,
	".sqlite": true,
	".db":     true,
	".bin":    true,
	".dat":    true,
}

// todoUpperPattern matches uppercase TODO/FIXME/HACK/BUG markers in comments (with optional scope/colon/dash).
var todoUpperPattern = regexp.MustCompile(`(?:(?://|#|/\*+|<!--|--)|^\s*\*)\s*\b(TODO|FIXME|HACK|BUG)\b(?:\s*\([^)]*\))?(?:\s*[:\-]\s*|\s+|$)(.*)`)

// todoLowerColonPattern matches lowercase todo:/fixme:/hack:/bug: or todo(owner): markers in comments.
var todoLowerColonPattern = regexp.MustCompile(`(?i)(?:(?://|#|/\*+|<!--|--)|^\s*\*)\s*\b(TODO|FIXME|HACK|BUG)\b(?:\s*\([^)]*\)\s*:?|\s*:)\s*(.*)`)

// SearchRepos performs a fast, pure-Go case-insensitive substring search across all target repositories.
// Protected Claude files (.claude/, CLAUDE.md), generated/dependency folders, binary files, and files >512 KB are skipped.
func SearchRepos(ctx context.Context, targets []RepoTarget, query string, limit int) ([]SearchMatch, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	matches := []SearchMatch{}
	query = strings.TrimSpace(query)
	if query == "" {
		return matches, nil
	}
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	if limit > maxSearchLimit {
		limit = maxSearchLimit
	}

	lowerQuery := strings.ToLower(query)

	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return matches, err
		}
		if len(matches) >= limit {
			break
		}

		err := walkRepoTextFiles(ctx, target.RepoPath, func(relSlash string, data []byte) error {
			// Fast whole-file pre-check before splitting lines when query is ASCII.
			if isASCII(lowerQuery) && !bytesContainsFoldASCII(data, lowerQuery) {
				return nil
			}
			lineNum := 0
			for len(data) > 0 {
				lineNum++
				var rawLine []byte
				if idx := bytes.IndexByte(data, '\n'); idx >= 0 {
					rawLine = data[:idx]
					data = data[idx+1:]
				} else {
					rawLine = data
					data = nil
				}
				rawLine = bytes.TrimSuffix(rawLine, []byte{'\r'})
				line := string(rawLine)
				if strings.Contains(strings.ToLower(line), lowerQuery) {
					matches = append(matches, SearchMatch{
						LayerID:   target.LayerID,
						LayerName: target.LayerName,
						RepoPath:  target.RepoPath,
						File:      relSlash,
						Line:      lineNum,
						Text:      trimSnippet(line, maxSnippetRunes),
					})
					if len(matches) >= limit {
						return errLimitReached
					}
				}
			}
			return nil
		})
		if err != nil {
			if errors.Is(err, errLimitReached) {
				break
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return matches, err
			}
		}
	}

	return matches, ctx.Err()
}

// ScanTodos recursively scans all target repositories for TODO, FIXME, HACK, and BUG comment markers.
// Protected Claude files (.claude/, CLAUDE.md), generated/dependency folders, binary files, and files >512 KB are skipped.
func ScanTodos(ctx context.Context, targets []RepoTarget, limit int) ([]TodoItem, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	todos := []TodoItem{}
	if limit <= 0 {
		limit = defaultTodoLimit
	}
	if limit > maxTodoLimit {
		limit = maxTodoLimit
	}

	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return todos, err
		}
		if len(todos) >= limit {
			break
		}

		err := walkRepoTextFiles(ctx, target.RepoPath, func(relSlash string, data []byte) error {
			lineNum := 0
			for len(data) > 0 {
				lineNum++
				var rawLine []byte
				if idx := bytes.IndexByte(data, '\n'); idx >= 0 {
					rawLine = data[:idx]
					data = data[idx+1:]
				} else {
					rawLine = data
					data = nil
				}
				rawLine = bytes.TrimSuffix(rawLine, []byte{'\r'})
				line := string(rawLine)

				kind, text, ok := matchTodoLine(line)
				if !ok {
					continue
				}
				todos = append(todos, TodoItem{
					LayerID:   target.LayerID,
					LayerName: target.LayerName,
					File:      relSlash,
					Line:      lineNum,
					Kind:      kind,
					Text:      trimSnippet(text, maxSnippetRunes),
				})
				if len(todos) >= limit {
					return errLimitReached
				}
			}
			return nil
		})
		if err != nil {
			if errors.Is(err, errLimitReached) {
				break
			}
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return todos, err
			}
		}
	}

	return todos, ctx.Err()
}

// PreviewFile safely resolves relPath strictly inside repoPath and returns a bounded text preview.
// Path traversal attempts and protected Claude paths (.claude/, CLAUDE.md) are strictly rejected.
func PreviewFile(repoPath, layerID, relPath string, maxLines int) (FilePreview, error) {
	repoPath = strings.TrimSpace(repoPath)
	relPath = strings.TrimSpace(relPath)
	if repoPath == "" {
		return FilePreview{}, errors.New("repository path is required")
	}
	if relPath == "" {
		return FilePreview{}, errors.New("file path is required")
	}
	if strings.ContainsRune(relPath, 0) {
		return FilePreview{}, ErrPathTraversal
	}

	// Normalize separators and reject absolute paths or traversal segments early.
	normalizedSlash := strings.ReplaceAll(relPath, "\\", "/")
	if filepath.IsAbs(relPath) || strings.HasPrefix(normalizedSlash, "/") {
		return FilePreview{}, ErrPathTraversal
	}
	for _, seg := range strings.Split(normalizedSlash, "/") {
		if seg == ".." {
			return FilePreview{}, ErrPathTraversal
		}
	}
	if config.IsProtectedClaudePath(normalizedSlash) {
		return FilePreview{}, config.ErrProtectedPath
	}

	cleanRel := filepath.Clean(filepath.FromSlash(normalizedSlash))
	if cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return FilePreview{}, ErrPathTraversal
	}
	cleanSlash := filepath.ToSlash(cleanRel)
	if config.IsProtectedClaudePath(cleanSlash) {
		return FilePreview{}, config.ErrProtectedPath
	}

	absRepo, err := filepath.Abs(repoPath)
	if err != nil {
		return FilePreview{}, fmt.Errorf("resolve repository path: %w", err)
	}
	evalRepo, err := filepath.EvalSymlinks(absRepo)
	if err != nil {
		return FilePreview{}, fmt.Errorf("repository path not accessible: %w", err)
	}

	joined := filepath.Join(absRepo, cleanRel)
	relLex, err := filepath.Rel(absRepo, joined)
	if err != nil || relLex == ".." || strings.HasPrefix(relLex, ".."+string(filepath.Separator)) {
		return FilePreview{}, ErrPathTraversal
	}

	if _, err := os.Lstat(joined); err != nil {
		return FilePreview{}, err
	}

	evalTarget, err := filepath.EvalSymlinks(joined)
	if err != nil {
		return FilePreview{}, err
	}
	relReal, err := filepath.Rel(evalRepo, evalTarget)
	if err != nil || relReal == ".." || strings.HasPrefix(relReal, ".."+string(filepath.Separator)) {
		return FilePreview{}, ErrPathTraversal
	}
	realSlash := filepath.ToSlash(relReal)
	if config.IsProtectedClaudePath(realSlash) {
		return FilePreview{}, config.ErrProtectedPath
	}

	info, err := os.Stat(evalTarget)
	if err != nil {
		return FilePreview{}, err
	}
	if info.IsDir() {
		return FilePreview{}, errors.New("path refers to a directory, not a file")
	}
	if !info.Mode().IsRegular() {
		return FilePreview{}, errors.New("path is not a regular file")
	}

	if maxLines <= 0 {
		maxLines = defaultPreviewMaxLines
	}
	if maxLines > maxPreviewMaxLines {
		maxLines = maxPreviewMaxLines
	}

	f, err := os.Open(evalTarget)
	if err != nil {
		return FilePreview{}, err
	}
	defer f.Close()

	buf, err := io.ReadAll(io.LimitReader(f, maxPreviewBytes+1))
	if err != nil {
		return FilePreview{}, err
	}

	truncated := false
	if len(buf) > maxPreviewBytes {
		truncated = true
		buf = trimValidUTF8(buf[:maxPreviewBytes])
	}

	if isBinaryContent(buf) {
		return FilePreview{}, ErrBinaryFile
	}

	if len(buf) == 0 {
		return FilePreview{
			LayerID:   layerID,
			File:      cleanSlash,
			Content:   "",
			Lines:     0,
			Truncated: false,
		}, nil
	}

	text := strings.ReplaceAll(string(buf), "\r\n", "\n")
	if !truncated && strings.HasSuffix(text, "\n") {
		text = strings.TrimSuffix(text, "\n")
	}

	lines := strings.Split(text, "\n")
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		truncated = true
	}

	return FilePreview{
		LayerID:   layerID,
		File:      cleanSlash,
		Content:   strings.Join(lines, "\n"),
		Lines:     len(lines),
		Truncated: truncated,
	}, nil
}

func walkRepoTextFiles(ctx context.Context, repoPath string, fn func(relSlash string, data []byte) error) error {
	repoPath = strings.TrimSpace(repoPath)
	if repoPath == "" {
		return nil
	}
	absRoot, err := filepath.Abs(repoPath)
	if err != nil {
		return nil
	}
	info, err := os.Stat(absRoot)
	if err != nil || !info.IsDir() {
		return nil
	}

	return filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return nil
		}
		if path == absRoot {
			return nil
		}

		// Never follow symlinks during indexing to prevent loops or root escapes.
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		nameLower := strings.ToLower(d.Name())

		// Hard taboo: NEVER read or descend into .claude/ or CLAUDE.md.
		if config.IsProtectedClaudePath(relSlash) || config.IsProtectedClaudePath(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			if skipDirs[nameLower] {
				return filepath.SkipDir
			}
			return nil
		}

		if binaryExts[strings.ToLower(filepath.Ext(d.Name()))] {
			return nil
		}

		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		if fi.Size() == 0 || fi.Size() > maxScanFileSize {
			return nil
		}

		data, err := os.ReadFile(path)
		if err != nil || len(data) == 0 {
			return nil
		}
		if isBinaryContent(data) {
			return nil
		}

		return fn(relSlash, data)
	})
}

func matchTodoLine(line string) (kind string, text string, ok bool) {
	m := todoUpperPattern.FindStringSubmatch(line)
	if m == nil {
		m = todoLowerColonPattern.FindStringSubmatch(line)
	}
	if m == nil {
		return "", "", false
	}

	kind = strings.ToUpper(m[1])
	body := strings.TrimSpace(m[2])
	body = strings.TrimSpace(strings.TrimSuffix(body, "*/"))
	body = strings.TrimSpace(strings.TrimSuffix(body, "-->"))
	if body == "" {
		body = strings.TrimSpace(line)
	}
	return kind, body, true
}

func isBinaryContent(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	sample := data
	if len(sample) > binarySniffBytes {
		sample = sample[:binarySniffBytes]
	}
	if bytes.IndexByte(sample, 0) >= 0 {
		return true
	}
	controlCount := 0
	for _, b := range sample {
		if b < 0x20 && b != '\t' && b != '\n' && b != '\r' && b != '\f' && b != '\b' {
			controlCount++
		}
	}
	return controlCount*10 > len(sample)
}

func trimValidUTF8(b []byte) []byte {
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1]
	}
	return b
}

func trimSnippet(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxRunes {
		return s
	}
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "…"
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// bytesContainsFoldASCII performs a fast allocation-free ASCII case-insensitive substring check.
func bytesContainsFoldASCII(haystack []byte, lowerNeedle string) bool {
	nLen := len(lowerNeedle)
	if nLen == 0 {
		return true
	}
	if len(haystack) < nLen {
		return false
	}
	first := lowerNeedle[0]
	firstUpper := first
	if first >= 'a' && first <= 'z' {
		firstUpper = first - ('a' - 'A')
	}
	limit := len(haystack) - nLen
	for i := 0; i <= limit; i++ {
		b := haystack[i]
		if b != first && b != firstUpper {
			continue
		}
		matched := true
		for j := 1; j < nLen; j++ {
			hb := haystack[i+j]
			if hb >= 'A' && hb <= 'Z' {
				hb += 'a' - 'A'
			}
			if hb != lowerNeedle[j] {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}
