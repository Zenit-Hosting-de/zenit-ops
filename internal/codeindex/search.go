package codeindex

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	maxScanFileSize        = 512 * 1024 // 512 KB
	maxIgnoreFileSize      = 512 * 1024 // 512 KB
	defaultSearchLimit     = 100
	maxSearchLimit         = 300
	maxContextLines        = 10
	defaultTodoLimit       = 200
	maxTodoLimit           = 500
	defaultPreviewMaxLines = 400
	maxPreviewMaxLines     = 2000
	maxPreviewBytes        = 64 * 1024       // 64 KB
	maxPaginationScanBytes = 4 * 1024 * 1024 // 4 MB scan cap when paginating with StartLine > 1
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

// SearchOptions configures code search across repositories.
type SearchOptions struct {
	Query         string `json:"query"`
	Limit         int    `json:"limit,omitempty"`
	Regex         bool   `json:"regex,omitempty"`
	CaseSensitive bool   `json:"caseSensitive,omitempty"`
	PathGlob      string `json:"pathGlob,omitempty"`
	ContextLines  int    `json:"contextLines,omitempty"`
}

// SearchMatch represents a single matching line across a workspace's repositories.
type SearchMatch struct {
	LayerID   string   `json:"layerId"`
	LayerName string   `json:"layerName"`
	RepoPath  string   `json:"repoPath"`
	File      string   `json:"file"`
	Line      int      `json:"line"`
	Text      string   `json:"text"`
	Before    []string `json:"before,omitempty"`
	After     []string `json:"after,omitempty"`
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

// PreviewOptions configures bounded file preview pagination.
type PreviewOptions struct {
	StartLine int `json:"startLine,omitempty"` // 1-indexed first line to return (default 1)
	MaxLines  int `json:"maxLines,omitempty"`  // maximum lines to return (default 400, max 2000)
}

// FilePreview contains a bounded text excerpt of a single repository file.
type FilePreview struct {
	LayerID    string `json:"layerId"`
	File       string `json:"file"`
	Content    string `json:"content"`
	Lines      int    `json:"lines"`
	StartLine  int    `json:"startLine,omitempty"`
	TotalLines int    `json:"totalLines,omitempty"`
	Truncated  bool   `json:"truncated"`
}

var skipDirs = map[string]bool{
	".git":         true,
	".zenit-graph": true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"target":       true,
	"vendor":       true,
	".angular":     true,
	".next":        true,
	".nuxt":        true,
	"__pycache__":  true,
	".venv":        true,
	".cache":       true,
	"coverage":     true,
}

var skipFileNames = map[string]bool{
	"package-lock.json": true,
	"pnpm-lock.yaml":    true,
	"yarn.lock":         true,
	"cargo.lock":        true,
}

func isSkippedGeneratedFile(nameLower string) bool {
	if skipFileNames[nameLower] {
		return true
	}
	if strings.HasSuffix(nameLower, ".min.js") ||
		strings.HasSuffix(nameLower, ".min.css") ||
		strings.HasSuffix(nameLower, ".map") {
		return true
	}
	return false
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
// Protected paths (.git/, .env, secrets), generated/dependency folders, lockfiles, minified/map files,
// .gitignore/.agentignore entries, binary files, and files >512 KB are skipped.
func SearchRepos(ctx context.Context, targets []RepoTarget, query string, limit int) ([]SearchMatch, error) {
	return SearchReposWithOptions(ctx, targets, SearchOptions{
		Query: query,
		Limit: limit,
	})
}

// SearchReposWithOptions searches across target repositories with optional regex, case-sensitivity,
// path glob filtering, and surrounding context lines.
func SearchReposWithOptions(ctx context.Context, targets []RepoTarget, opts SearchOptions) ([]SearchMatch, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	matches := []SearchMatch{}
	query := strings.TrimSpace(opts.Query)
	if query == "" {
		return matches, nil
	}

	limit := opts.Limit
	if limit <= 0 {
		limit = defaultSearchLimit
	}
	if limit > maxSearchLimit {
		limit = maxSearchLimit
	}

	ctxLines := opts.ContextLines
	if ctxLines < 0 {
		ctxLines = 0
	}
	if ctxLines > maxContextLines {
		ctxLines = maxContextLines
	}

	var queryRe *regexp.Regexp
	if opts.Regex {
		pat := query
		if !opts.CaseSensitive && !strings.HasPrefix(pat, "(?i)") {
			pat = "(?i)" + pat
		}
		var err error
		queryRe, err = regexp.Compile(pat)
		if err != nil {
			return matches, fmt.Errorf("invalid search regex %q: %w", opts.Query, err)
		}
	}

	var pathMatcher *globMatcher
	if pg := strings.TrimSpace(opts.PathGlob); pg != "" {
		pathMatcher = compileGlobMatcher(pg)
	}

	lowerQuery := strings.ToLower(query)
	queryBytes := []byte(query)

	matchLine := func(line string) bool {
		if queryRe != nil {
			return queryRe.MatchString(line)
		}
		if opts.CaseSensitive {
			return strings.Contains(line, query)
		}
		return strings.Contains(strings.ToLower(line), lowerQuery)
	}

	for _, target := range targets {
		if err := ctx.Err(); err != nil {
			return matches, err
		}
		if len(matches) >= limit {
			break
		}

		err := walkRepoTextFiles(ctx, target.RepoPath, pathMatcher, func(relSlash string, data []byte) error {
			// Fast whole-file pre-check before splitting lines when not using regex.
			if queryRe == nil {
				if opts.CaseSensitive {
					if !bytes.Contains(data, queryBytes) {
						return nil
					}
				} else if isASCII(lowerQuery) && !bytesContainsFoldASCII(data, lowerQuery) {
					return nil
				}
			}

			if ctxLines == 0 {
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
					if matchLine(line) {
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
			}

			// When ContextLines > 0, split file lines once so Before/After slices can be populated.
			lines := splitLinesNoCR(data)
			for i, line := range lines {
				if !matchLine(line) {
					continue
				}
				startBefore := i - ctxLines
				if startBefore < 0 {
					startBefore = 0
				}
				var before []string
				if startBefore < i {
					before = make([]string, 0, i-startBefore)
					for j := startBefore; j < i; j++ {
						before = append(before, trimSnippet(lines[j], maxSnippetRunes))
					}
				}
				endAfter := i + 1 + ctxLines
				if endAfter > len(lines) {
					endAfter = len(lines)
				}
				var after []string
				if i+1 < endAfter {
					after = make([]string, 0, endAfter-(i+1))
					for j := i + 1; j < endAfter; j++ {
						after = append(after, trimSnippet(lines[j], maxSnippetRunes))
					}
				}
				matches = append(matches, SearchMatch{
					LayerID:   target.LayerID,
					LayerName: target.LayerName,
					RepoPath:  target.RepoPath,
					File:      relSlash,
					Line:      i + 1,
					Text:      trimSnippet(line, maxSnippetRunes),
					Before:    before,
					After:     after,
				})
				if len(matches) >= limit {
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
				return matches, err
			}
		}
	}

	return matches, ctx.Err()
}

func splitLinesNoCR(data []byte) []string {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// ScanTodos recursively scans all target repositories for TODO, FIXME, HACK, and BUG comment markers.
// Protected paths (.git/, .env, secrets), generated/dependency folders, binary files, and files >512 KB are skipped.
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

		err := walkRepoTextFiles(ctx, target.RepoPath, nil, func(relSlash string, data []byte) error {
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
// Path traversal attempts and protected paths (.git/, .env, secrets) are strictly rejected.
func PreviewFile(repoPath, layerID, relPath string, maxLines int) (FilePreview, error) {
	return PreviewFileWithOptions(repoPath, layerID, relPath, PreviewOptions{
		StartLine: 1,
		MaxLines:  maxLines,
	})
}

// PreviewFileWithOptions safely resolves relPath strictly inside repoPath and returns a bounded,
// line-paginated text preview starting at opts.StartLine (1-indexed).
func PreviewFileWithOptions(repoPath, layerID, relPath string, opts PreviewOptions) (FilePreview, error) {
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
	if config.IsProtectedPath(normalizedSlash) {
		return FilePreview{}, config.ErrProtectedPath
	}

	cleanRel := filepath.Clean(filepath.FromSlash(normalizedSlash))
	if cleanRel == "." || cleanRel == ".." || strings.HasPrefix(cleanRel, ".."+string(filepath.Separator)) {
		return FilePreview{}, ErrPathTraversal
	}
	cleanSlash := filepath.ToSlash(cleanRel)
	if config.IsProtectedPath(cleanSlash) {
		return FilePreview{}, config.ErrProtectedPath
	}

	absRepo, err := filepath.Abs(repoPath)
	if err != nil {
		return FilePreview{}, fmt.Errorf("resolve repository path: %w", err)
	}
	if config.IsProtectedPath(absRepo) {
		return FilePreview{}, config.ErrProtectedPath
	}
	evalRepo, err := filepath.EvalSymlinks(absRepo)
	if err != nil {
		return FilePreview{}, fmt.Errorf("repository path not accessible: %w", err)
	}
	if config.IsProtectedPath(evalRepo) {
		return FilePreview{}, config.ErrProtectedPath
	}

	root, err := os.OpenRoot(evalRepo)
	if err != nil {
		return FilePreview{}, fmt.Errorf("repository path not accessible: %w", err)
	}
	defer root.Close()

	joined := filepath.Join(evalRepo, cleanRel)
	relLex, err := filepath.Rel(evalRepo, joined)
	if err != nil || relLex == ".." || strings.HasPrefix(relLex, ".."+string(filepath.Separator)) {
		return FilePreview{}, ErrPathTraversal
	}

	if _, err := root.Lstat(cleanRel); err != nil {
		if isRootEscapeError(err) {
			return FilePreview{}, ErrPathTraversal
		}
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
	if config.IsProtectedPath(realSlash) {
		return FilePreview{}, config.ErrProtectedPath
	}
	if relReal == "." {
		return FilePreview{}, errors.New("path refers to a directory, not a file")
	}

	linfo, err := root.Lstat(relReal)
	if err != nil {
		if isRootEscapeError(err) {
			return FilePreview{}, ErrPathTraversal
		}
		return FilePreview{}, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 {
		return FilePreview{}, ErrPathTraversal
	}
	if linfo.IsDir() {
		return FilePreview{}, errors.New("path refers to a directory, not a file")
	}
	if !linfo.Mode().IsRegular() {
		return FilePreview{}, errors.New("path is not a regular file")
	}

	startLine := opts.StartLine
	if startLine <= 0 {
		startLine = 1
	}
	maxLines := opts.MaxLines
	if maxLines <= 0 {
		maxLines = defaultPreviewMaxLines
	}
	if maxLines > maxPreviewMaxLines {
		maxLines = maxPreviewMaxLines
	}

	f, err := root.Open(relReal)
	if err != nil {
		if isRootEscapeError(err) {
			return FilePreview{}, ErrPathTraversal
		}
		return FilePreview{}, err
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return FilePreview{}, err
	}
	if info.IsDir() {
		return FilePreview{}, errors.New("path refers to a directory, not a file")
	}
	if !info.Mode().IsRegular() {
		return FilePreview{}, errors.New("path is not a regular file")
	}

	// Fast path for StartLine == 1 preserves exact 64 KiB cap semantics for huge single-line files.
	if startLine == 1 {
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
				StartLine: 1,
				Truncated: false,
			}, nil
		}

		text := strings.ReplaceAll(string(buf), "\r\n", "\n")
		if !truncated && strings.HasSuffix(text, "\n") {
			text = strings.TrimSuffix(text, "\n")
		}

		lines := strings.Split(text, "\n")
		totalLines := 0
		if !truncated {
			totalLines = len(lines)
		}
		if len(lines) > maxLines {
			lines = lines[:maxLines]
			truncated = true
		}

		return FilePreview{
			LayerID:    layerID,
			File:       cleanSlash,
			Content:    strings.Join(lines, "\n"),
			Lines:      len(lines),
			StartLine:  1,
			TotalLines: totalLines,
			Truncated:  truncated,
		}, nil
	}

	// Paginated streaming path for StartLine > 1.
	sniffBuf := make([]byte, binarySniffBytes)
	sniffN, sniffErr := io.ReadFull(f, sniffBuf)
	if sniffErr != nil && !errors.Is(sniffErr, io.EOF) && !errors.Is(sniffErr, io.ErrUnexpectedEOF) {
		return FilePreview{}, sniffErr
	}
	if sniffN == 0 {
		return FilePreview{
			LayerID:   layerID,
			File:      cleanSlash,
			Content:   "",
			Lines:     0,
			StartLine: startLine,
			Truncated: false,
		}, nil
	}
	if isBinaryContent(sniffBuf[:sniffN]) {
		return FilePreview{}, ErrBinaryFile
	}

	combined := io.MultiReader(bytes.NewReader(sniffBuf[:sniffN]), io.LimitReader(f, maxPaginationScanBytes-int64(sniffN)))
	reader := bufio.NewReaderSize(combined, 32*1024)

	var collected []string
	collectedBytes := 0
	lineNum := 0
	truncated := false

	for {
		rawLine, readErr := reader.ReadBytes('\n')
		if len(rawLine) == 0 && errors.Is(readErr, io.EOF) {
			break
		}
		lineNum++
		if lineNum >= startLine {
			if len(collected) >= maxLines {
				truncated = true
				break
			}
			clean := strings.TrimSuffix(strings.TrimSuffix(string(rawLine), "\n"), "\r")
			addBytes := len(clean)
			if len(collected) > 0 {
				addBytes++ // newline separator
			}
			if collectedBytes+addBytes > maxPreviewBytes {
				remaining := maxPreviewBytes - collectedBytes
				if len(collected) > 0 {
					remaining--
				}
				if remaining > 0 {
					collected = append(collected, string(trimValidUTF8([]byte(clean[:remaining]))))
				}
				truncated = true
				break
			}
			collected = append(collected, clean)
			collectedBytes += addBytes
		}
		if readErr != nil {
			if !errors.Is(readErr, io.EOF) {
				return FilePreview{}, readErr
			}
			break
		}
	}

	return FilePreview{
		LayerID:   layerID,
		File:      cleanSlash,
		Content:   strings.Join(collected, "\n"),
		Lines:     len(collected),
		StartLine: startLine,
		Truncated: truncated,
	}, nil
}

// --- .gitignore / .agentignore & PathGlob Matching ---

type ignoreRule struct {
	baseDir  string // slash-separated relative dir containing the ignore file ("" for root)
	negated  bool
	dirOnly  bool
	anchored bool
	re       *regexp.Regexp
}

type ignoreMatcher struct {
	rules []ignoreRule
}

func loadIgnoreMatcher(root *os.Root) *ignoreMatcher {
	m := &ignoreMatcher{}
	m.loadFileFromRoot(root, ".gitignore", "")
	m.loadFileFromRoot(root, ".agentignore", "")
	return m
}

func (m *ignoreMatcher) loadFile(filePath, baseDir string) {
	if strings.TrimSpace(filePath) == "" {
		return
	}
	root, err := os.OpenRoot(filepath.Dir(filePath))
	if err != nil {
		return
	}
	defer root.Close()
	m.loadFileFromRoot(root, filepath.Base(filePath), baseDir)
}

func (m *ignoreMatcher) loadFileFromRoot(root *os.Root, relPath, baseDir string) {
	raw, err := readRegularFileFromRoot(root, relPath, maxIgnoreFileSize)
	if err != nil || len(raw) == 0 {
		return
	}
	for _, rawLine := range strings.Split(string(raw), "\n") {
		line := strings.TrimRight(rawLine, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		negated := false
		if strings.HasPrefix(trimmed, "!") {
			negated = true
			trimmed = strings.TrimSpace(trimmed[1:])
			if trimmed == "" {
				continue
			}
		}
		dirOnly := false
		if strings.HasSuffix(trimmed, "/") {
			dirOnly = true
			trimmed = strings.TrimSuffix(trimmed, "/")
			if trimmed == "" {
				continue
			}
		}
		anchored := false
		if strings.HasPrefix(trimmed, "/") {
			anchored = true
			trimmed = strings.TrimPrefix(trimmed, "/")
		} else if strings.Contains(trimmed, "/") {
			anchored = true
		}
		trimmed = strings.TrimPrefix(trimmed, "./")
		if trimmed == "" {
			continue
		}
		re := compileGlobRegex(trimmed)
		if re == nil {
			continue
		}
		m.rules = append(m.rules, ignoreRule{
			baseDir:  baseDir,
			negated:  negated,
			dirOnly:  dirOnly,
			anchored: anchored,
			re:       re,
		})
	}
}

func (m *ignoreMatcher) match(relSlash string, isDir bool) bool {
	if m == nil || len(m.rules) == 0 {
		return false
	}
	ignored := false
	base := path.Base(relSlash)
	for _, r := range m.rules {
		if r.dirOnly && !isDir {
			// Also match files inside an ignored directory if the directory itself wasn't pruned.
			if r.baseDir != "" && !strings.HasPrefix(relSlash, r.baseDir+"/") {
				continue
			}
			relFromBase := relSlash
			if r.baseDir != "" {
				relFromBase = strings.TrimPrefix(relSlash, r.baseDir+"/")
			}
			matchedAncestor := false
			parts := strings.Split(relFromBase, "/")
			for i := 0; i < len(parts)-1; i++ {
				cand := parts[i]
				if r.anchored {
					cand = strings.Join(parts[:i+1], "/")
				}
				if r.re.MatchString(cand) {
					matchedAncestor = true
					break
				}
			}
			if matchedAncestor {
				ignored = !r.negated
			}
			continue
		}

		relFromBase := relSlash
		if r.baseDir != "" {
			if !strings.HasPrefix(relSlash, r.baseDir+"/") {
				continue
			}
			relFromBase = strings.TrimPrefix(relSlash, r.baseDir+"/")
		}

		var target string
		if r.anchored {
			target = relFromBase
		} else {
			target = base
		}
		if r.re.MatchString(target) {
			ignored = !r.negated
		}
	}
	return ignored
}

type globMatcher struct {
	hasSlash bool
	re       *regexp.Regexp
}

func compileGlobMatcher(pattern string) *globMatcher {
	p := strings.TrimSpace(strings.ReplaceAll(pattern, "\\", "/"))
	p = strings.TrimPrefix(p, "./")
	p = strings.TrimPrefix(p, "/")
	if p == "" {
		return nil
	}
	re := compileGlobRegex(p)
	if re == nil {
		return nil
	}
	return &globMatcher{
		hasSlash: strings.Contains(p, "/"),
		re:       re,
	}
}

func (g *globMatcher) Match(relSlash string) bool {
	if g == nil || g.re == nil {
		return true
	}
	if g.hasSlash {
		return g.re.MatchString(relSlash)
	}
	return g.re.MatchString(path.Base(relSlash)) || g.re.MatchString(relSlash)
}

// compileGlobRegex converts a gitignore/file glob supporting *, ?, and ** into an anchored regexp.
func compileGlobRegex(glob string) *regexp.Regexp {
	var b strings.Builder
	b.WriteString("^")
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch c {
		case '*':
			if i+1 < len(glob) && glob[i+1] == '*' {
				if i+2 < len(glob) && glob[i+2] == '/' {
					b.WriteString("(?:.*/)?")
					i += 2
				} else {
					b.WriteString(".*")
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '.', '+', '(', ')', '|', '^', '$', '{', '}', '\\', '[', ']':
			b.WriteByte('\\')
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return nil
	}
	return re
}

func walkRepoTextFiles(ctx context.Context, repoPath string, pathFilter *globMatcher, fn func(relSlash string, data []byte) error) error {
	repoPath = strings.TrimSpace(repoPath)
	if repoPath == "" {
		return nil
	}
	absRoot, err := filepath.Abs(repoPath)
	if err != nil {
		return nil
	}
	if config.IsProtectedPath(absRoot) {
		return config.ErrProtectedPath
	}
	evalRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		return nil
	}
	if config.IsProtectedPath(evalRoot) {
		return config.ErrProtectedPath
	}
	root, err := os.OpenRoot(evalRoot)
	if err != nil {
		return nil
	}
	defer root.Close()

	ignore := loadIgnoreMatcher(root)

	return filepath.WalkDir(evalRoot, func(p string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			return nil
		}
		if p == evalRoot {
			return nil
		}

		// Never follow symlinks during indexing to prevent loops or root escapes.
		if d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		rel, err := filepath.Rel(evalRoot, p)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		nameLower := strings.ToLower(d.Name())

		// Never read or descend into protected system/secret paths.
		if config.IsProtectedPath(relSlash) || config.IsProtectedPath(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			if skipDirs[nameLower] {
				return filepath.SkipDir
			}
			if ignore.match(relSlash, true) {
				return filepath.SkipDir
			}
			// Load nested .gitignore if present inside this directory.
			ignore.loadFileFromRoot(root, filepath.Join(rel, ".gitignore"), relSlash)
			return nil
		}

		if isSkippedGeneratedFile(nameLower) {
			return nil
		}
		if ignore.match(relSlash, false) {
			return nil
		}
		if pathFilter != nil && !pathFilter.Match(relSlash) {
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

		data, err := readRegularFileFromRoot(root, rel, maxScanFileSize)
		if err != nil || len(data) == 0 {
			return nil
		}
		if isBinaryContent(data) {
			return nil
		}

		return fn(relSlash, data)
	})
}

func readRegularFileFromRoot(root *os.Root, relPath string, maxBytes int64) ([]byte, error) {
	if root == nil || strings.TrimSpace(relPath) == "" || maxBytes <= 0 {
		return nil, errors.New("invalid bounded root read arguments")
	}
	linfo, err := root.Lstat(relPath)
	if err != nil {
		return nil, err
	}
	if linfo.Mode()&os.ModeSymlink != 0 || !linfo.Mode().IsRegular() {
		return nil, errors.New("path is not a regular file")
	}
	if linfo.Size() == 0 || linfo.Size() > maxBytes {
		return nil, nil
	}

	f, err := root.Open(relPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, errors.New("path is not a regular file")
	}
	if fi.Size() == 0 || fi.Size() > maxBytes {
		return nil, nil
	}

	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || int64(len(data)) > maxBytes {
		return nil, err
	}
	return data, nil
}

func isRootEscapeError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "escapes from parent")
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
