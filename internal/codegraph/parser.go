package codegraph

import (
	"bufio"
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"gopkg.in/yaml.v3"
)

const (
	maxScanFiles      = 10000
	maxFileBytes      = 512 * 1024 // 512 KB
	binarySniffSize   = 8192
	maxSymbolsFile    = 30
	maxSymbolDefsFile = 120
	maxCallsFile      = 160
	maxInjectsFile    = 40
	maxTypeRefsFile   = 40
)

var defaultSkipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"vendor":       true,
	".angular":     true,
	".zenit-graph": true,
	".next":        true,
	".nuxt":        true,
	"target":       true,
	"out":          true,
	"__pycache__":  true,
	".venv":        true,
	"venv":         true,
	".cache":       true,
	"coverage":     true,
	".idea":        true,
	".vscode":      true,
	".svn":         true,
	".hg":          true,
}

var skipFileNames = map[string]bool{
	"package-lock.json": true,
	"pnpm-lock.yaml":    true,
	"yarn.lock":         true,
	"go.sum":            true,
	"cargo.lock":        true,
	"poetry.lock":       true,
	"composer.lock":     true,
	"gemfile.lock":      true,
	"bun.lockb":         true,
	"bun.lock":          true,
}

var binaryExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true,
	".bmp": true, ".ico": true, ".svg": true, ".pdf": true, ".zip": true,
	".tar": true, ".gz": true, ".tgz": true, ".bz2": true, ".xz": true,
	".7z": true, ".rar": true, ".woff": true, ".woff2": true, ".ttf": true,
	".eot": true, ".otf": true, ".mp3": true, ".mp4": true, ".mov": true,
	".avi": true, ".mkv": true, ".wav": true, ".flac": true, ".exe": true,
	".dll": true, ".so": true, ".dylib": true, ".a": true, ".o": true,
	".wasm": true, ".pyc": true, ".class": true, ".jar": true, ".db": true,
	".sqlite": true, ".sqlite3": true, ".bin": true, ".dat": true,
}

type parsedRoute struct {
	Method  string `json:"method,omitempty"`
	Path    string `json:"path"`
	Handler string `json:"handler,omitempty"`
	Line    int    `json:"line,omitempty"`
}

type parsedFile struct {
	RelPath       string            `json:"relPath"`
	Language      string            `json:"language"`
	Kind          string            `json:"kind"` // file, doc, schema
	Subsystem     string            `json:"subsystem"`
	PackageName   string            `json:"packageName,omitempty"`
	PackageDir    string            `json:"packageDir,omitempty"`
	Symbols       []string          `json:"symbols,omitempty"`
	Imports       []string          `json:"imports,omitempty"`       // raw import paths or module specs
	ImportAliases map[string]string `json:"importAliases,omitempty"` // explicit import alias -> raw import path
	Routes        []parsedRoute     `json:"routes,omitempty"`
	APIURLs       []string          `json:"apiUrls,omitempty"`  // e.g. /api/workspaces
	DocLinks      []string          `json:"docLinks,omitempty"` // explicit markdown links
	Mentions      []string          `json:"mentions,omitempty"` // inferred path/table mentions
	// Graph Engine v2 additive fields
	ByteSize     int                          `json:"byteSize,omitempty"`
	Complexity   int                          `json:"complexity,omitempty"`
	SymbolDefs   []SymbolDef                  `json:"symbolDefs,omitempty"`
	Calls        []string                     `json:"calls,omitempty"`
	Injects      []string                     `json:"injects,omitempty"`
	TypeRefs     []string                     `json:"typeRefs,omitempty"`
	StructFields map[string]map[string]string `json:"structFields,omitempty"`
	IsTest       bool                         `json:"isTest,omitempty"`
}

type ignoreMatcher struct {
	patterns []ignorePattern
}

type ignorePattern struct {
	raw     string
	dirOnly bool
	hasSep  bool
}

func loadIgnoreMatcher(rootPath string) *ignoreMatcher {
	m := &ignoreMatcher{}
	for _, name := range []string{config.AgentIgnoreFileName, config.LegacyAgentsIgnoreFileName, ".zenitignore"} {
		full := filepath.Join(rootPath, name)
		raw, err := readRegularFile(full, maxFileBytes)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(bytes.NewReader(raw))
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
				continue
			}
			line = filepath.ToSlash(line)
			dirOnly := strings.HasSuffix(line, "/")
			line = strings.TrimPrefix(strings.TrimSuffix(line, "/"), "./")
			if line == "" {
				continue
			}
			m.patterns = append(m.patterns, ignorePattern{
				raw:     line,
				dirOnly: dirOnly,
				hasSep:  strings.Contains(line, "/"),
			})
		}
	}
	return m
}

func (m *ignoreMatcher) Match(relSlash string, isDir bool) bool {
	if m == nil || len(m.patterns) == 0 {
		return false
	}
	clean := strings.TrimPrefix(filepath.ToSlash(relSlash), "./")
	base := path.Base(clean)
	segments := strings.Split(clean, "/")

	for _, p := range m.patterns {
		if p.dirOnly && !isDir {
			// Also skip files inside an ignored directory prefix.
			if clean == p.raw || strings.HasPrefix(clean, p.raw+"/") {
				return true
			}
			for _, seg := range segments[:max(0, len(segments)-1)] {
				if ok, _ := path.Match(p.raw, seg); ok {
					return true
				}
			}
			continue
		}
		if p.hasSep {
			if clean == p.raw || strings.HasPrefix(clean, p.raw+"/") {
				return true
			}
			if ok, _ := path.Match(p.raw, clean); ok {
				return true
			}
		} else {
			if base == p.raw {
				return true
			}
			if ok, _ := path.Match(p.raw, base); ok {
				return true
			}
			for _, seg := range segments {
				if ok, _ := path.Match(p.raw, seg); ok {
					return true
				}
			}
		}
	}
	return false
}

// goModuleInfo maps a Go module path from a root or nested go.mod/go.work to its relative directory.
type goModuleInfo struct {
	ModPath string
	Dir     string // "." for repo root, or slash-separated relative dir like "backend" or "services/auth"
}

func readGoModulePath(rootPath string) string {
	return readGoModulePathFromFile(filepath.Join(rootPath, "go.mod"))
}

// readRegularFile reads p only when it resolves to a regular file of at most limit bytes: repo
// content can symlink fixed-name files (go.mod, tsconfig.json, ...) to /dev/zero or a FIFO.
func readRegularFile(p string, limit int64) ([]byte, error) {
	fi, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > limit {
		return nil, fs.ErrInvalid
	}
	return os.ReadFile(p)
}

func readGoModulePathFromFile(goModPath string) string {
	raw, err := readRegularFile(goModPath, maxFileBytes)
	if err != nil {
		return ""
	}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "module ") {
			mod := strings.TrimSpace(strings.TrimPrefix(line, "module "))
			if idx := strings.Index(mod, "//"); idx >= 0 {
				mod = strings.TrimSpace(mod[:idx])
			}
			return strings.Trim(mod, `"`)
		}
	}
	return ""
}

func parseGoWorkUseDirs(goWorkPath string) []string {
	raw, err := readRegularFile(goWorkPath, maxFileBytes)
	if err != nil {
		return nil
	}
	var dirs []string
	inUseBlock := false
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if idx := strings.Index(line, "//"); idx >= 0 {
			line = strings.TrimSpace(line[:idx])
		}
		if line == "" {
			continue
		}
		if inUseBlock {
			if strings.HasPrefix(line, ")") {
				inUseBlock = false
				continue
			}
			dir := strings.Trim(strings.TrimSpace(strings.TrimSuffix(line, ")")), `"`)
			if dir != "" {
				dirs = append(dirs, dir)
			}
			if strings.HasSuffix(line, ")") {
				inUseBlock = false
			}
			continue
		}
		if strings.HasPrefix(line, "use") {
			rest := strings.TrimSpace(strings.TrimPrefix(line, "use"))
			if rest == "(" {
				inUseBlock = true
				continue
			}
			if strings.HasPrefix(rest, "(") {
				inner := strings.TrimSpace(strings.TrimPrefix(rest, "("))
				if strings.HasSuffix(inner, ")") {
					inner = strings.TrimSpace(strings.TrimSuffix(inner, ")"))
					if inner != "" {
						dirs = append(dirs, strings.Trim(inner, `"`))
					}
				} else {
					inUseBlock = true
					if inner != "" {
						dirs = append(dirs, strings.Trim(inner, `"`))
					}
				}
				continue
			}
			if rest != "" {
				dirs = append(dirs, strings.Trim(rest, `"`))
			}
		}
	}
	return dirs
}

// discoverGoModules collects root go.mod, go.work use entries, and any nested go.mod files
// inside rootPath (respecting protected paths and ignore patterns).
func discoverGoModules(rootPath string) []goModuleInfo {
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || isProtectedCodegraphPath(cleanRoot) {
		return nil
	}

	seen := make(map[string]bool)
	var out []goModuleInfo
	addMod := func(modPath, relDir string) {
		modPath = strings.TrimSpace(modPath)
		if modPath == "" {
			return
		}
		relDir = strings.TrimPrefix(path.Clean(filepath.ToSlash(relDir)), "./")
		if relDir == "" {
			relDir = "."
		}
		key := modPath + "\x00" + relDir
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, goModuleInfo{ModPath: modPath, Dir: relDir})
	}

	// 1. Root go.mod
	if rootMod := readGoModulePathFromFile(filepath.Join(cleanRoot, "go.mod")); rootMod != "" {
		addMod(rootMod, ".")
	}

	// 2. Root go.work use directives
	for _, useDir := range parseGoWorkUseDirs(filepath.Join(cleanRoot, "go.work")) {
		fullDir := filepath.Clean(filepath.Join(cleanRoot, filepath.FromSlash(useDir)))
		rel, err := filepath.Rel(cleanRoot, fullDir)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		relSlash := filepath.ToSlash(rel)
		if config.IsProtectedPath(relSlash) || config.IsProtectedPath(fullDir) {
			continue
		}
		if mod := readGoModulePathFromFile(filepath.Join(fullDir, "go.mod")); mod != "" {
			addMod(mod, relSlash)
		}
	}

	// 3. Nested go.mod files inside repository tree
	ignores := loadIgnoreMatcher(cleanRoot)
	_ = filepath.WalkDir(cleanRoot, func(fullPath string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || fullPath == cleanRoot {
			return nil
		}
		rel, relErr := filepath.Rel(cleanRoot, fullPath)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		name := d.Name()
		lowerName := strings.ToLower(name)
		if config.IsProtectedPath(relSlash) || config.IsProtectedPath(name) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if defaultSkipDirs[name] || defaultSkipDirs[lowerName] || ignores.Match(relSlash, true) {
				return filepath.SkipDir
			}
			return nil
		}
		if name == "go.mod" && relSlash != "go.mod" {
			if mod := readGoModulePathFromFile(fullPath); mod != "" {
				addMod(mod, path.Dir(relSlash))
			}
		}
		return nil
	})

	sort.Slice(out, func(i, j int) bool {
		if len(out[i].ModPath) != len(out[j].ModPath) {
			return len(out[i].ModPath) > len(out[j].ModPath)
		}
		return out[i].Dir < out[j].Dir
	})
	return out
}

type scanCandidate struct {
	relPath         string
	absPath         string
	size            int64
	modTimeUnixNano int64
	lang            string
	kind            string
}

type scanWorkerResult struct {
	parsed       *parsedFile
	entry        cachedFileEntry
	hasEntry     bool
	cacheHit     bool
	mtimeUpdated bool
	skipped      bool
}

// scanRepositoryIncremental parses rootPath reusing the parse cache. With memCache == nil the
// cache is loaded from and persisted to <rootPath>/.zenit-graph/cache.json; otherwise memCache
// is used and the disk cache is never touched (benchmarks). The refreshed cache is returned.
func scanRepositoryIncremental(rootPath string, memCache *parseCache) (files []*parsedFile, goModule string, outCache *parseCache, stats BuildStats, err error) {
	start := time.Now()
	workers := max(2, min(runtime.GOMAXPROCS(0), 8))
	stats = BuildStats{
		WorkersUsed:   workers,
		EngineVersion: "v2.0",
	}

	info, statErr := os.Stat(rootPath)
	if statErr != nil {
		return nil, "", nil, stats, statErr
	}
	if !info.IsDir() {
		return nil, "", nil, stats, fs.ErrInvalid
	}

	ignores := loadIgnoreMatcher(rootPath)
	goModule = readGoModulePath(rootPath)
	oldCache := memCache
	if oldCache == nil {
		oldCache = loadParseCache(rootPath)
	}

	// Phase 1: Walk directory sequentially collecting candidate file metadata.
	// WalkDir does not descend into a root that is itself a symlink (e.g. a linked workspace).
	walkRoot := rootPath
	if resolved, evalErr := filepath.EvalSymlinks(rootPath); evalErr == nil {
		walkRoot = resolved
	}
	var candidates []scanCandidate
	walkErr := filepath.WalkDir(walkRoot, func(fullPath string, d fs.DirEntry, walkItemErr error) error {
		if walkItemErr != nil {
			return nil
		}
		if fullPath == walkRoot {
			return nil
		}
		rel, relErr := filepath.Rel(walkRoot, fullPath)
		if relErr != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		name := d.Name()
		lowerName := strings.ToLower(name)

		// Strictly skip protected system/secret paths
		if config.IsProtectedPath(relSlash) || config.IsProtectedPath(name) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			if defaultSkipDirs[name] || defaultSkipDirs[lowerName] {
				return filepath.SkipDir
			}
			if ignores.Match(relSlash, true) {
				return filepath.SkipDir
			}
			return nil
		}

		if len(candidates) >= maxScanFiles {
			return fs.SkipAll
		}

		if skipFileNames[lowerName] {
			return nil
		}
		if strings.HasSuffix(lowerName, ".min.js") ||
			strings.HasSuffix(lowerName, ".min.css") ||
			strings.HasSuffix(lowerName, ".map") {
			return nil
		}
		if ignores.Match(relSlash, false) {
			return nil
		}

		ext := strings.ToLower(filepath.Ext(name))
		if binaryExtensions[ext] {
			return nil
		}
		lang, kind, supported := detectLanguage(relSlash, ext)
		if !supported {
			return nil
		}

		fi, infoErr := d.Info()
		if infoErr != nil || !fi.Mode().IsRegular() || fi.Size() > maxFileBytes {
			return nil
		}

		candidates = append(candidates, scanCandidate{
			relPath:         relSlash,
			absPath:         fullPath,
			size:            fi.Size(),
			modTimeUnixNano: fi.ModTime().UnixNano(),
			lang:            lang,
			kind:            kind,
		})
		return nil
	})
	if walkErr != nil && walkErr != fs.SkipAll {
		stats.DurationMs = time.Since(start).Milliseconds()
		return nil, goModule, nil, stats, walkErr
	}

	// Phase 2: Bounded parallel worker pool writing to pre-allocated result slice by index (race-free).
	results := make([]scanWorkerResult, len(candidates))
	if len(candidates) > 0 {
		workerCount := min(workers, len(candidates))
		var nextIdx atomic.Int64
		var wg sync.WaitGroup
		wg.Add(workerCount)
		for w := 0; w < workerCount; w++ {
			go func() {
				defer wg.Done()
				for {
					idx := int(nextIdx.Add(1) - 1)
					if idx >= len(candidates) {
						return
					}
					results[idx] = parseCandidateWithCache(candidates[idx], oldCache)
				}
			}()
		}
		wg.Wait()
	}

	files = make([]*parsedFile, 0, len(candidates))
	newCache := newParseCache()
	cacheHits := 0
	cacheMisses := 0
	cacheDirty := false

	for i := range results {
		res := results[i]
		if res.skipped || res.parsed == nil {
			continue
		}
		files = append(files, res.parsed)
		if res.cacheHit {
			cacheHits++
			if res.mtimeUpdated {
				cacheDirty = true
			}
		} else {
			cacheMisses++
			cacheDirty = true
		}
		if res.hasEntry {
			newCache.Entries[res.entry.RelPath] = res.entry
		}
	}

	if len(newCache.Entries) != len(oldCache.Entries) {
		cacheDirty = true
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].RelPath < files[j].RelPath
	})

	// Best-effort persistence of incremental parse cache into .zenit-graph/cache.json.
	if memCache == nil && cacheDirty && len(newCache.Entries) > 0 {
		_ = saveParseCache(rootPath, newCache)
	}

	total := cacheHits + cacheMisses
	hitRate := 0
	if total > 0 {
		hitRate = (cacheHits * 100) / total
	}
	stats = BuildStats{
		DurationMs:    time.Since(start).Milliseconds(),
		Incremental:   cacheHits > 0,
		CacheHits:     cacheHits,
		CacheMisses:   cacheMisses,
		CacheHitRate:  hitRate,
		WorkersUsed:   workers,
		EngineVersion: "v2.0",
	}

	return files, goModule, newCache, stats, nil
}

func parseCandidateWithCache(c scanCandidate, oldCache *parseCache) scanWorkerResult {
	var oldEntry cachedFileEntry
	var found bool
	if oldCache != nil && oldCache.Entries != nil {
		oldEntry, found = oldCache.Entries[c.relPath]
	}

	// Fast-path: identical size + mtime -> instant cache hit without reading file bytes.
	if found && isCacheFastPathHit(oldEntry, c.size, c.modTimeUnixNano) {
		return scanWorkerResult{
			parsed:   oldEntry.Parsed,
			entry:    oldEntry,
			hasEntry: true,
			cacheHit: true,
		}
	}

	raw, err := os.ReadFile(c.absPath)
	if err != nil {
		return scanWorkerResult{skipped: true}
	}
	if isLikelyBinary(raw) {
		return scanWorkerResult{skipped: true}
	}

	// Secondary cache validation: mtime changed, compare SHA-256 content hash.
	hash, hashMatched := checkCacheContentHash(oldEntry, raw)
	if found && hashMatched {
		updated := cachedFileEntry{
			RelPath:         c.relPath,
			Size:            c.size,
			ModTimeUnixNano: c.modTimeUnixNano,
			SHA256:          hash,
			Parsed:          oldEntry.Parsed,
		}
		return scanWorkerResult{
			parsed:       oldEntry.Parsed,
			entry:        updated,
			hasEntry:     true,
			cacheHit:     true,
			mtimeUpdated: true,
		}
	}

	pf := parseSourceFile(c.absPath, c.relPath, c.lang, c.kind, raw)
	if pf == nil {
		return scanWorkerResult{skipped: true}
	}

	return scanWorkerResult{
		parsed: pf,
		entry: cachedFileEntry{
			RelPath:         c.relPath,
			Size:            c.size,
			ModTimeUnixNano: c.modTimeUnixNano,
			SHA256:          hash,
			Parsed:          pf,
		},
		hasEntry: true,
		cacheHit: false,
	}
}

func detectLanguage(relSlash, ext string) (lang, kind string, supported bool) {
	switch ext {
	case ".go":
		return "go", "file", true
	case ".ts", ".tsx":
		return "typescript", "file", true
	case ".js", ".jsx", ".mjs", ".cjs":
		return "javascript", "file", true
	case ".py":
		return "python", "file", true
	case ".rs":
		return "rust", "file", true
	case ".sql":
		return "sql", "schema", true
	case ".md", ".mdx":
		return "markdown", "doc", true
	case ".json":
		lower := strings.ToLower(relSlash)
		if strings.Contains(lower, "openapi") || strings.Contains(lower, "swagger") || strings.Contains(lower, "schema") {
			return "json", "schema", true
		}
		return "json", "file", true
	case ".yaml", ".yml":
		lower := strings.ToLower(relSlash)
		if strings.Contains(lower, "openapi") || strings.Contains(lower, "swagger") || strings.Contains(lower, "schema") {
			return "yaml", "schema", true
		}
		return "yaml", "file", true
	default:
		return "", "", false
	}
}

func isTestFile(relSlash string) bool {
	base := strings.ToLower(path.Base(relSlash))
	switch {
	case strings.HasSuffix(base, "_test.go"):
		return true
	case strings.HasSuffix(base, ".spec.ts"),
		strings.HasSuffix(base, ".spec.tsx"),
		strings.HasSuffix(base, ".spec.js"),
		strings.HasSuffix(base, ".spec.jsx"),
		strings.HasSuffix(base, ".test.ts"),
		strings.HasSuffix(base, ".test.tsx"),
		strings.HasSuffix(base, ".test.js"),
		strings.HasSuffix(base, ".test.jsx"):
		return true
	case strings.HasSuffix(base, "_test.py"),
		(strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py")):
		return true
	case strings.HasSuffix(base, "_test.rs"):
		return true
	default:
		return false
	}
}

func isLikelyBinary(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	truncated := len(data) > binarySniffSize
	sample := data
	if truncated {
		sample = sample[:binarySniffSize]
	}
	if bytes.IndexByte(sample, 0) >= 0 {
		return true
	}
	if truncated {
		// Trim up to 3 trailing bytes belonging to a UTF-8 rune split across the 8192-byte slice boundary
		// so valid source files with multi-byte characters (e.g. German umlauts/symbols) are not misclassified.
		trim := 0
		for trim < 3 && trim < len(sample) && !utf8.RuneStart(sample[len(sample)-1-trim]) {
			trim++
		}
		start := len(sample) - 1 - trim
		if start >= 0 && start < len(sample) && !utf8.FullRune(sample[start:]) {
			if r, sz := utf8.DecodeRune(data[start:]); r != utf8.RuneError || sz > 1 {
				sample = sample[:start]
			}
		}
	}
	return !utf8.Valid(sample)
}

func computeSubsystem(relSlash string) string {
	clean := strings.TrimPrefix(filepath.ToSlash(relSlash), "./")
	parts := strings.Split(clean, "/")
	if len(parts) <= 1 {
		return "root"
	}
	switch parts[0] {
	case "internal", "pkg", "cmd", "services", "apps", "packages", "modules", "crates", "libs":
		if len(parts) >= 3 {
			return parts[0] + "/" + parts[1]
		}
		return parts[0]
	case "frontend", "web", "client", "ui":
		if len(parts) >= 5 && parts[1] == "src" && parts[2] == "app" {
			return parts[0] + "/" + parts[3]
		}
		if len(parts) >= 4 && parts[1] == "src" {
			return parts[0] + "/" + parts[2]
		}
		if len(parts) >= 3 {
			return parts[0] + "/" + parts[1]
		}
		return parts[0]
	case "src":
		if len(parts) >= 4 && parts[1] == "app" {
			return "src/app/" + parts[2]
		}
		if len(parts) >= 3 {
			return "src/" + parts[1]
		}
		return "src"
	default:
		return parts[0]
	}
}

func parseSourceFile(fullPath, relSlash, lang, kind string, raw []byte) *parsedFile {
	pf := &parsedFile{
		RelPath:   relSlash,
		Language:  lang,
		Kind:      kind,
		Subsystem: computeSubsystem(relSlash),
		ByteSize:  len(raw),
		IsTest:    isTestFile(relSlash),
	}

	switch lang {
	case "go":
		parseGoFile(fullPath, relSlash, raw, pf)
	case "typescript", "javascript":
		parseTSJSFile(raw, pf)
	case "python":
		parsePythonFile(raw, pf)
	case "rust":
		parseRustFile(raw, pf)
	case "sql":
		parseSQLFile(raw, pf)
	case "markdown":
		parseMarkdownFile(raw, pf)
	case "json":
		if !parseJSONSchemaOrOpenAPI(raw, pf) {
			// Skip non-schema generic JSON files (e.g. small config data) unless openapi/schema
			if pf.Kind != "schema" {
				return nil
			}
		}
	case "yaml":
		if !parseYAMLSchemaOrOpenAPI(raw, pf) {
			if pf.Kind != "schema" {
				return nil
			}
		}
	}

	pf.Symbols = dedupeLimitStrings(pf.Symbols, maxSymbolsFile)
	pf.Imports = dedupeLimitStrings(pf.Imports, 100)
	pf.APIURLs = dedupeLimitStrings(pf.APIURLs, 50)
	pf.DocLinks = dedupeLimitStrings(pf.DocLinks, 100)
	pf.Mentions = dedupeLimitStrings(pf.Mentions, 100)
	pf.Calls = dedupeLimitStrings(pf.Calls, maxCallsFile)
	pf.Injects = dedupeLimitStrings(pf.Injects, maxInjectsFile)
	pf.TypeRefs = dedupeLimitStrings(pf.TypeRefs, maxTypeRefsFile)
	if len(pf.SymbolDefs) > maxSymbolDefsFile {
		pf.SymbolDefs = pf.SymbolDefs[:maxSymbolDefsFile]
	}
	return pf
}

// --- Go AST Parser ---

var goRouteMethods = map[string]string{
	"HandleFunc": "",
	"Handle":     "",
	"GET":        "GET",
	"Get":        "GET",
	"POST":       "POST",
	"Post":       "POST",
	"PUT":        "PUT",
	"Put":        "PUT",
	"PATCH":      "PATCH",
	"Patch":      "PATCH",
	"DELETE":     "DELETE",
	"Delete":     "DELETE",
	"OPTIONS":    "OPTIONS",
	"HEAD":       "HEAD",
	"Any":        "ANY",
}

var goBuiltinCalls = map[string]bool{
	"append": true, "cap": true, "clear": true, "close": true, "complex": true,
	"copy": true, "delete": true, "imag": true, "len": true, "make": true,
	"max": true, "min": true, "new": true, "panic": true, "print": true,
	"println": true, "real": true, "recover": true,
	// Built-in type conversions
	"any": true, "bool": true, "byte": true, "comparable": true,
	"complex64": true, "complex128": true, "error": true,
	"float32": true, "float64": true, "int": true, "int8": true,
	"int16": true, "int32": true, "int64": true, "rune": true,
	"string": true, "uint": true, "uint8": true, "uint16": true,
	"uint32": true, "uint64": true, "uintptr": true,
}

func parseGoFile(fullPath, relSlash string, raw []byte, pf *parsedFile) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, fullPath, raw, parser.SkipObjectResolution)
	if err != nil || file == nil {
		return
	}

	pf.PackageName = file.Name.Name
	dir := path.Dir(relSlash)
	if dir == "." {
		pf.PackageDir = "."
	} else {
		pf.PackageDir = dir
	}

	for _, imp := range file.Imports {
		if imp.Path == nil {
			continue
		}
		p := strings.Trim(imp.Path.Value, `"`)
		if p != "" {
			pf.Imports = append(pf.Imports, p)
			if imp.Name != nil && imp.Name.Name != "" && imp.Name.Name != "_" && imp.Name.Name != "." {
				if pf.ImportAliases == nil {
					pf.ImportAliases = make(map[string]string)
				}
				pf.ImportAliases[imp.Name.Name] = p
			}
		}
	}

	structFields := make(map[string]map[string]string)
	pkgVarTypes := make(map[string]string)

	fileComplexity := 0
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			switch d.Tok {
			case token.TYPE:
				for _, spec := range d.Specs {
					ts, ok := spec.(*ast.TypeSpec)
					if !ok || ts.Name == nil {
						continue
					}
					kind := "type"
					switch st := ts.Type.(type) {
					case *ast.StructType:
						kind = "struct"
						if fields := collectGoStructFieldTypes(st); len(fields) > 0 {
							structFields[ts.Name.Name] = fields
						}
					case *ast.InterfaceType:
						kind = "interface"
					}
					exported := ast.IsExported(ts.Name.Name)
					pf.SymbolDefs = append(pf.SymbolDefs, SymbolDef{
						Name:     ts.Name.Name,
						Kind:     kind,
						File:     relSlash,
						Line:     fset.Position(ts.Pos()).Line,
						Exported: exported,
					})
					if exported {
						pf.Symbols = append(pf.Symbols, ts.Name.Name)
					}
					collectGoFieldListTypeRefs(ts.TypeParams, &pf.TypeRefs)
					collectGoTypeRefs(ts.Type, &pf.TypeRefs)
				}
			case token.VAR:
				for _, spec := range d.Specs {
					vs, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					collectGoValueSpecVarTypes(vs, pkgVarTypes, structFields)
				}
			}
		case *ast.FuncDecl:
			if d.Name == nil {
				continue
			}
			exported := ast.IsExported(d.Name.Name)
			kind := "func"
			recvName := ""
			if d.Recv != nil && len(d.Recv.List) > 0 {
				kind = "method"
				recvName = extractReceiverTypeName(d.Recv.List[0].Type)
				collectGoFieldListTypeRefs(d.Recv, &pf.TypeRefs)
			}
			if d.Type != nil {
				collectGoFieldListTypeRefs(d.Type.TypeParams, &pf.TypeRefs)
				collectGoFieldListTypeRefs(d.Type.Params, &pf.TypeRefs)
				collectGoFieldListTypeRefs(d.Type.Results, &pf.TypeRefs)
			}

			comp := estimateGoFuncComplexity(d.Body)
			fileComplexity += comp

			pf.SymbolDefs = append(pf.SymbolDefs, SymbolDef{
				Name:       d.Name.Name,
				Kind:       kind,
				File:       relSlash,
				Line:       fset.Position(d.Pos()).Line,
				Receiver:   recvName,
				Exported:   exported,
				Complexity: comp,
			})

			if !exported && d.Name.Name != "main" {
				continue
			}
			if recvName != "" {
				pf.Symbols = append(pf.Symbols, recvName+"."+d.Name.Name)
			} else {
				pf.Symbols = append(pf.Symbols, d.Name.Name)
			}
		}
	}
	if len(structFields) > 0 {
		pf.StructFields = structFields
	}
	if fileComplexity == 0 && len(file.Decls) > 0 {
		fileComplexity = 1
	}
	pf.Complexity = fileComplexity

	// Inspect each declaration with scoped receiver/parameter/local variable type hints
	// so Go method calls (e.g. s.HandleFoo(), s.store.ListOrders()) and generic calls resolve accurately.
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Body == nil {
				continue
			}
			varTypes := make(map[string]string, len(pkgVarTypes)+8)
			for k, v := range pkgVarTypes {
				varTypes[k] = v
			}
			if d.Recv != nil {
				for _, field := range d.Recv.List {
					rType := extractReceiverTypeName(field.Type)
					if rType == "" {
						continue
					}
					for _, name := range field.Names {
						if name != nil && name.Name != "" && name.Name != "_" {
							varTypes[name.Name] = rType
						}
					}
				}
			}
			if d.Type != nil {
				collectGoFieldListVarTypes(d.Type.Params, varTypes)
				collectGoFieldListVarTypes(d.Type.Results, varTypes)
			}
			collectGoBodyVarTypes(d.Body, varTypes, structFields)
			inspectGoCallsAndRoutes(d.Body, fset, pf, varTypes, structFields)

		case *ast.GenDecl:
			if d.Tok == token.VAR || d.Tok == token.CONST {
				inspectGoCallsAndRoutes(d, fset, pf, pkgVarTypes, structFields)
			}
		}
	}
}

func inspectGoCallsAndRoutes(
	root ast.Node,
	fset *token.FileSet,
	pf *parsedFile,
	varTypes map[string]string,
	structFields map[string]map[string]string,
) {
	ast.Inspect(root, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}

		funExpr := unwrapGoGenericExpr(call.Fun, &pf.TypeRefs)

		// Record call target (typed Receiver.Method, pkg.Type.Method, qualified pkg.Func, or local Func).
		switch fn := funExpr.(type) {
		case *ast.SelectorExpr:
			if fn.Sel != nil {
				switch base := fn.X.(type) {
				case *ast.Ident:
					if varType, ok := varTypes[base.Name]; ok && varType != "" && varType != base.Name {
						pf.Calls = append(pf.Calls, varType+"."+fn.Sel.Name)
					}
					pf.Calls = append(pf.Calls, base.Name+"."+fn.Sel.Name)
				case *ast.SelectorExpr:
					if base.Sel != nil {
						if innerID, ok := base.X.(*ast.Ident); ok {
							if recvType, hasRecv := varTypes[innerID.Name]; hasRecv && recvType != "" {
								if fields := structFields[recvType]; fields != nil {
									if fieldType := fields[base.Sel.Name]; fieldType != "" {
										pf.Calls = append(pf.Calls, fieldType+"."+fn.Sel.Name)
									}
								}
								// Also emit Type.field.Method so callgraph.go can resolve cross-file struct fields in the same package.
								pf.Calls = append(pf.Calls, recvType+"."+base.Sel.Name+"."+fn.Sel.Name)
							}
						}
						pf.Calls = append(pf.Calls, base.Sel.Name+"."+fn.Sel.Name)
					}
				}
			}
		case *ast.Ident:
			if fn.Name != "" && !goBuiltinCalls[fn.Name] {
				pf.Calls = append(pf.Calls, fn.Name)
			}
		}

		// HTTP route extraction
		if len(call.Args) == 0 {
			return true
		}
		sel, ok := funExpr.(*ast.SelectorExpr)
		if !ok || sel.Sel == nil {
			return true
		}
		defaultMethod, isRouteCall := goRouteMethods[sel.Sel.Name]
		if !isRouteCall {
			return true
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		pattern := strings.Trim(lit.Value, "\"`")
		method, routePath := splitGoRoutePattern(defaultMethod, pattern)
		if routePath == "" || !strings.HasPrefix(routePath, "/") {
			return true
		}
		handler := ""
		if len(call.Args) >= 2 {
			handlerArg := call.Args[1]
			handler = exprShortName(handlerArg)
			// Emit route handler function/method reference as a call so route-registration files link to handler files.
			switch h := unwrapGoGenericExpr(handlerArg, &pf.TypeRefs).(type) {
			case *ast.SelectorExpr:
				if h.Sel != nil {
					if id, ok := h.X.(*ast.Ident); ok {
						if varType, hasType := varTypes[id.Name]; hasType && varType != "" && varType != id.Name {
							pf.Calls = append(pf.Calls, varType+"."+h.Sel.Name)
						}
						pf.Calls = append(pf.Calls, id.Name+"."+h.Sel.Name)
					}
				}
			case *ast.Ident:
				if h.Name != "" && !goBuiltinCalls[h.Name] {
					pf.Calls = append(pf.Calls, h.Name)
				}
			}
		}
		line := fset.Position(call.Pos()).Line
		pf.Routes = append(pf.Routes, parsedRoute{
			Method:  method,
			Path:    routePath,
			Handler: handler,
			Line:    line,
		})
		return true
	})
}

func unwrapGoGenericExpr(expr ast.Expr, typeRefs *[]string) ast.Expr {
	switch e := expr.(type) {
	case *ast.IndexExpr:
		if typeRefs != nil {
			collectGoTypeRefs(e.Index, typeRefs)
		}
		return unwrapGoGenericExpr(e.X, typeRefs)
	case *ast.IndexListExpr:
		if typeRefs != nil {
			for _, idx := range e.Indices {
				collectGoTypeRefs(idx, typeRefs)
			}
		}
		return unwrapGoGenericExpr(e.X, typeRefs)
	default:
		return expr
	}
}

func extractGoExprTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return extractGoExprTypeName(t.X)
	case *ast.IndexExpr:
		return extractGoExprTypeName(t.X)
	case *ast.IndexListExpr:
		return extractGoExprTypeName(t.X)
	case *ast.Ident:
		if t.Name == "" || goBuiltinCalls[t.Name] {
			return ""
		}
		return t.Name
	case *ast.SelectorExpr:
		if id, ok := t.X.(*ast.Ident); ok && t.Sel != nil && id.Name != "" && t.Sel.Name != "" {
			return id.Name + "." + t.Sel.Name
		}
		return ""
	default:
		return ""
	}
}

func collectGoStructFieldTypes(st *ast.StructType) map[string]string {
	if st == nil || st.Fields == nil {
		return nil
	}
	fields := make(map[string]string)
	for _, f := range st.Fields.List {
		if f == nil || f.Type == nil {
			continue
		}
		tName := extractGoExprTypeName(f.Type)
		if tName == "" {
			continue
		}
		if len(f.Names) == 0 {
			// Embedded struct/interface field: field name is the unqualified type name.
			embName := tName
			if dot := strings.LastIndexByte(embName, '.'); dot >= 0 {
				embName = embName[dot+1:]
			}
			if embName != "" {
				fields[embName] = tName
			}
			continue
		}
		for _, name := range f.Names {
			if name != nil && name.Name != "" && name.Name != "_" {
				fields[name.Name] = tName
			}
		}
	}
	return fields
}

func collectGoFieldListVarTypes(fl *ast.FieldList, varTypes map[string]string) {
	if fl == nil {
		return
	}
	for _, f := range fl.List {
		if f == nil || f.Type == nil {
			continue
		}
		tName := extractGoExprTypeName(f.Type)
		if tName == "" {
			continue
		}
		for _, name := range f.Names {
			if name != nil && name.Name != "" && name.Name != "_" {
				varTypes[name.Name] = tName
			}
		}
	}
}

func collectGoValueSpecVarTypes(vs *ast.ValueSpec, varTypes map[string]string, structFields map[string]map[string]string) {
	if vs == nil {
		return
	}
	explicitType := ""
	if vs.Type != nil {
		explicitType = extractGoExprTypeName(vs.Type)
	}
	for i, name := range vs.Names {
		if name == nil || name.Name == "" || name.Name == "_" {
			continue
		}
		if explicitType != "" {
			varTypes[name.Name] = explicitType
			continue
		}
		if i < len(vs.Values) {
			if inferred := inferGoInitExprType(vs.Values[i], varTypes, structFields); inferred != "" {
				varTypes[name.Name] = inferred
			}
		}
	}
}

func collectGoBodyVarTypes(body *ast.BlockStmt, varTypes map[string]string, structFields map[string]map[string]string) {
	if body == nil {
		return
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch stmt := n.(type) {
		case *ast.AssignStmt:
			for i, lhs := range stmt.Lhs {
				id, ok := lhs.(*ast.Ident)
				if !ok || id.Name == "" || id.Name == "_" {
					continue
				}
				// Handle single-RHS multi-value returns like `srv, err := NewServer()` or `srv, ok := x.(*Server)`.
				var rhs ast.Expr
				if i < len(stmt.Rhs) {
					rhs = stmt.Rhs[i]
				} else if i == 0 && len(stmt.Rhs) == 1 {
					rhs = stmt.Rhs[0]
				}
				if rhs == nil {
					continue
				}
				if inferred := inferGoInitExprType(rhs, varTypes, structFields); inferred != "" {
					if _, exists := varTypes[id.Name]; !exists {
						varTypes[id.Name] = inferred
					}
				}
			}
		case *ast.DeclStmt:
			if gd, ok := stmt.Decl.(*ast.GenDecl); ok && gd.Tok == token.VAR {
				for _, spec := range gd.Specs {
					if vs, ok := spec.(*ast.ValueSpec); ok {
						collectGoValueSpecVarTypes(vs, varTypes, structFields)
					}
				}
			}
		}
		return true
	})
}

func inferGoInitExprType(expr ast.Expr, varTypes map[string]string, structFields map[string]map[string]string) string {
	switch e := expr.(type) {
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return inferGoInitExprType(e.X, varTypes, structFields)
		}
	case *ast.CompositeLit:
		return extractGoExprTypeName(e.Type)
	case *ast.TypeAssertExpr:
		return extractGoExprTypeName(e.Type)
	case *ast.ParenExpr:
		return inferGoInitExprType(e.X, varTypes, structFields)
	case *ast.Ident:
		if t, ok := varTypes[e.Name]; ok {
			return t
		}
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok && e.Sel != nil {
			if recvType, ok := varTypes[id.Name]; ok && structFields != nil {
				if fields := structFields[recvType]; fields != nil {
					if ft := fields[e.Sel.Name]; ft != "" {
						return ft
					}
				}
			}
		}
	case *ast.CallExpr:
		funExpr := unwrapGoGenericExpr(e.Fun, nil)
		switch fn := funExpr.(type) {
		case *ast.Ident:
			if fn.Name == "new" && len(e.Args) == 1 {
				return extractGoExprTypeName(e.Args[0])
			}
			if ctorType := inferGoConstructorType(fn.Name); ctorType != "" {
				return ctorType
			}
		case *ast.SelectorExpr:
			if id, ok := fn.X.(*ast.Ident); ok && fn.Sel != nil {
				if ctorType := inferGoConstructorType(fn.Sel.Name); ctorType != "" {
					return id.Name + "." + ctorType
				}
			}
		}
	}
	return ""
}

func inferGoConstructorType(funcName string) string {
	if !strings.HasPrefix(funcName, "New") || len(funcName) <= 3 {
		return ""
	}
	rest := funcName[3:]
	if rest[0] >= 'A' && rest[0] <= 'Z' {
		return rest
	}
	return ""
}

func estimateGoFuncComplexity(body *ast.BlockStmt) int {
	if body == nil {
		return 1
	}
	comp := 1
	ast.Inspect(body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt:
			comp++
		case *ast.CaseClause:
			if len(x.List) > 0 {
				comp++
			}
		case *ast.CommClause:
			if x.Comm != nil {
				comp++
			}
		case *ast.BinaryExpr:
			if x.Op == token.LAND || x.Op == token.LOR {
				comp++
			}
		}
		return true
	})
	return comp
}

func collectGoFieldListTypeRefs(fl *ast.FieldList, out *[]string) {
	if fl == nil {
		return
	}
	for _, f := range fl.List {
		if f != nil && f.Type != nil {
			collectGoTypeRefs(f.Type, out)
		}
	}
}

func collectGoTypeRefs(expr ast.Expr, out *[]string) {
	if expr == nil {
		return
	}
	switch t := expr.(type) {
	case *ast.Ident:
		if ast.IsExported(t.Name) {
			*out = append(*out, t.Name)
		}
	case *ast.SelectorExpr:
		if id, ok := t.X.(*ast.Ident); ok && t.Sel != nil && ast.IsExported(t.Sel.Name) {
			*out = append(*out, id.Name+"."+t.Sel.Name)
		}
	case *ast.StarExpr:
		collectGoTypeRefs(t.X, out)
	case *ast.ArrayType:
		collectGoTypeRefs(t.Elt, out)
	case *ast.MapType:
		collectGoTypeRefs(t.Key, out)
		collectGoTypeRefs(t.Value, out)
	case *ast.ChanType:
		collectGoTypeRefs(t.Value, out)
	case *ast.Ellipsis:
		collectGoTypeRefs(t.Elt, out)
	case *ast.IndexExpr:
		collectGoTypeRefs(t.X, out)
		collectGoTypeRefs(t.Index, out)
	case *ast.IndexListExpr:
		collectGoTypeRefs(t.X, out)
		for _, idx := range t.Indices {
			collectGoTypeRefs(idx, out)
		}
	case *ast.FuncType:
		collectGoFieldListTypeRefs(t.Params, out)
		collectGoFieldListTypeRefs(t.Results, out)
	case *ast.StructType:
		collectGoFieldListTypeRefs(t.Fields, out)
	case *ast.InterfaceType:
		collectGoFieldListTypeRefs(t.Methods, out)
	}
}

func extractReceiverTypeName(expr ast.Expr) string {
	switch t := expr.(type) {
	case *ast.StarExpr:
		return extractReceiverTypeName(t.X)
	case *ast.Ident:
		return t.Name
	case *ast.IndexExpr:
		return extractReceiverTypeName(t.X)
	case *ast.IndexListExpr:
		return extractReceiverTypeName(t.X)
	default:
		return ""
	}
}

func exprShortName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok {
			return id.Name + "." + e.Sel.Name
		}
		return e.Sel.Name
	default:
		return ""
	}
}

func splitGoRoutePattern(defaultMethod, pattern string) (string, string) {
	p := strings.TrimSpace(pattern)
	if p == "" {
		return "", ""
	}
	parts := strings.Fields(p)
	if len(parts) >= 2 && isHTTPMethod(parts[0]) {
		return strings.ToUpper(parts[0]), parts[1]
	}
	if strings.HasPrefix(p, "/") {
		return defaultMethod, p
	}
	return "", ""
}

func isHTTPMethod(s string) bool {
	switch strings.ToUpper(s) {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS", "ANY":
		return true
	default:
		return false
	}
}

// --- TypeScript / JavaScript / Angular Parser ---

var (
	reTSImportFrom        = regexp.MustCompile(`(?m)^\s*(?:import|export)\s+(?:type\s+)?(?:[\s\S]*?\s+from\s+)?['"]([^'"]+)['"]`)
	reTSRequire           = regexp.MustCompile(`(?:require|import)\(\s*['"]([^'"]+)['"]\s*\)`)
	reTSExportDecl        = regexp.MustCompile(`(?m)^\s*export\s+(?:default\s+)?(?:declare\s+)?(?:abstract\s+)?(?:async\s+)?(?:class|interface|type|enum|function|const|let)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	reTSNgDecorator       = regexp.MustCompile(`@(Component|Injectable|Directive|Pipe|NgModule)\s*\(`)
	reTSClassAfterNg      = regexp.MustCompile(`(?s)@(?:Component|Injectable|Directive|Pipe|NgModule)\s*\(.*?\bclass\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	reTSNgRoute           = regexp.MustCompile(`path\s*:\s*['"]([^'"]+)['"]`)
	reTSAPIURL            = regexp.MustCompile("['\"`](/api/[A-Za-z0-9_./:${}-]+)['\"`]")
	reTSExtendedAPIURL    = regexp.MustCompile("['\"`](/(?:(?:api|v[0-9]+|auth|rpc|trpc|oauth|webhooks?)/[A-Za-z0-9_./:${}-]+|(?:graphql|ws|health|healthz|ready|readyz|metrics)(?:/[A-Za-z0-9_./:${}-]*)?))['\"`]")
	reTSHTTPClientHint    = regexp.MustCompile(`(?i)\b(?:fetch|axios|http|httpClient|api|apiClient|client|WebSocket|EventSource)\b|\.\s*(?:get|post|put|patch|delete|head|options)\s*(?:<[^>]*>)?\s*\(`)
	reTSBackendRouteCall  = regexp.MustCompile(`(?:^|[^\w$.])(?:this\.)?(app|router|server|fastify|hono|[A-Za-z_$][A-Za-z0-9_$]*Router)\.(get|post|put|patch|delete|options|head|all)\s*\(\s*['"` + "`" + `](/[^'"` + "`" + `]*)['"` + "`" + `]\s*,\s*([^)\n]*)`)
	reTSRouteChainStart   = regexp.MustCompile(`(?:app|router|server|fastify|hono|[A-Za-z_$][A-Za-z0-9_$]*Router)\.route\s*\(\s*['"` + "`" + `](/[^'"` + "`" + `]*)['"` + "`" + `]\s*\)`)
	reTSRouteChainMethod  = regexp.MustCompile(`\.(get|post|put|patch|delete|options|head|all)\s*\(\s*([^)\n]*)`)
	reTSFastifyRouteStart = regexp.MustCompile(`(?:fastify|app|server|instance)\s*\.\s*route\s*\(\s*\{`)
	reTSFastifyMethod     = regexp.MustCompile(`method\s*:\s*['"](GET|POST|PUT|PATCH|DELETE|OPTIONS|HEAD|ALL)['"]`)
	reTSFastifyURL        = regexp.MustCompile(`url\s*:\s*['"` + "`" + `](/[^'"` + "`" + `]*)['"` + "`" + `]`)
	reTSFastifyHandler    = regexp.MustCompile(`handler\s*:\s*([A-Za-z_$][A-Za-z0-9_$.]*)`)
	reTSNestController    = regexp.MustCompile(`@Controller\s*\(\s*(?:\{[^}]*\bpath\s*:\s*)?(?:['"]([^'"]*)['"])?`)
	reTSNestMethod        = regexp.MustCompile(`@(Get|Post|Put|Patch|Delete|Options|Head|All)\s*\(\s*(?:['"]([^'"]*)['"])?\s*\)`)
	reTSMethodNamePeek    = regexp.MustCompile(`^(?:(?:public|private|protected|async|override)\s+)*([A-Za-z_$][A-Za-z0-9_$]*)\s*(?:<[^>]*>)?\s*\(`)
	reTSLineClass         = regexp.MustCompile(`^\s*(export\s+)?(?:default\s+)?(?:declare\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	reTSLineInterface     = regexp.MustCompile(`^\s*(export\s+)?(?:declare\s+)?interface\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	reTSLineType          = regexp.MustCompile(`^\s*(export\s+)?(?:declare\s+)?(?:type|enum)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	reTSLineFunction      = regexp.MustCompile(`^\s*(export\s+)?(?:default\s+)?(?:declare\s+)?(?:async\s+)?function\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	reTSInjectFn          = regexp.MustCompile(`\binject\s*\(\s*([A-Z][A-Za-z0-9_]*)\s*(?:,|\))`)
	reTSConstructor       = regexp.MustCompile(`(?s)\bconstructor\s*\(([^)]*)\)`)
	reTSParamType         = regexp.MustCompile(`:\s*([A-Z][A-Za-z0-9_]*)`)
	reTSThisMemberCall    = regexp.MustCompile(`\bthis\.([A-Za-z_$][A-Za-z0-9_$]*)\.([A-Za-z_$][A-Za-z0-9_$]*)\s*\(`)
	reTSMemberCall        = regexp.MustCompile(`\b([A-Za-z_$][A-Za-z0-9_$]*)\.([A-Za-z_$][A-Za-z0-9_$]*)\s*\(`)
	reTSFuncCall          = regexp.MustCompile(`\b([A-Za-z_$][A-Za-z0-9_$]*)\s*\(`)
	reTSTypeAnnot         = regexp.MustCompile(`(?::\s*|\bextends\s+|\bimplements\s+|<\s*)([A-Z][A-Za-z0-9_]*)`)
	reTSComplexityTok     = regexp.MustCompile(`\b(?:if|for|while|switch|case|catch)\b|&&|\|\|`)
)

var tsIgnoredCallers = map[string]bool{
	"this": true, "console": true, "Math": true, "Object": true, "Array": true,
	"JSON": true, "Promise": true, "window": true, "document": true, "Date": true,
	"Number": true, "String": true, "Boolean": true, "Set": true, "Map": true,
	"RegExp": true, "Error": true, "Symbol": true, "Reflect": true, "Intl": true,
	"localStorage": true, "sessionStorage": true, "navigator": true, "location": true,
}

var tsIgnoredFuncs = map[string]bool{
	"if": true, "for": true, "while": true, "switch": true, "catch": true,
	"return": true, "typeof": true, "new": true, "super": true, "constructor": true,
	"function": true, "import": true, "require": true, "inject": true,
	"signal": true, "computed": true, "effect": true, "input": true, "output": true,
	"viewChild": true, "viewChildren": true, "model": true,
	"describe": true, "it": true, "test": true, "expect": true,
	"beforeEach": true, "afterEach": true, "beforeAll": true, "afterAll": true,
	"setTimeout": true, "setInterval": true, "clearTimeout": true, "clearInterval": true,
	"parseInt": true, "parseFloat": true, "isNaN": true, "Number": true, "String": true,
	"Boolean": true, "Array": true, "Object": true, "Error": true, "Promise": true,
	"fetch": true, "encodeURIComponent": true, "decodeURIComponent": true,
	"Component": true, "Injectable": true, "Directive": true, "Pipe": true, "NgModule": true,
}

var tsBuiltinTypes = map[string]bool{
	"Object": true, "String": true, "Number": true, "Boolean": true, "Date": true,
	"Array": true, "ReadonlyArray": true, "Map": true, "Set": true, "WeakMap": true,
	"WeakSet": true, "Promise": true, "Record": true, "Partial": true, "Required": true,
	"Readonly": true, "Pick": true, "Omit": true, "Exclude": true, "Extract": true,
	"NonNullable": true, "ReturnType": true, "Parameters": true, "Error": true,
	"Event": true, "MouseEvent": true, "KeyboardEvent": true, "HTMLElement": true,
	"HTMLInputElement": true, "HTMLCanvasElement": true, "Element": true, "Node": true,
	"Observable": true, "Subject": true, "BehaviorSubject": true, "Subscription": true,
	"Signal": true, "WritableSignal": true, "ElementRef": true, "ChangeDetectorRef": true,
	"DestroyRef": true, "Injector": true, "HttpClient": true, "HttpParams": true,
	"HttpHeaders": true, "ActivatedRoute": true, "Router": true, "Routes": true,
	"FormGroup": true, "FormControl": true, "FormBuilder": true, "OnInit": true,
	"OnDestroy": true, "AfterViewInit": true, "OnChanges": true, "SimpleChanges": true,
}

func isTSBackendRouteLine(trimmed string) bool {
	return reTSBackendRouteCall.MatchString(trimmed) ||
		reTSRouteChainStart.MatchString(trimmed) ||
		reTSFastifyRouteStart.MatchString(trimmed) ||
		reTSNestController.MatchString(trimmed) ||
		reTSNestMethod.MatchString(trimmed)
}

func normalizeTSHTTPMethod(raw string) string {
	m := strings.ToUpper(strings.TrimSpace(raw))
	if m == "ALL" {
		return "ANY"
	}
	return m
}

func joinHTTPRoutePath(prefix, sub string) string {
	p := strings.Trim(strings.TrimSpace(prefix), "/")
	s := strings.Trim(strings.TrimSpace(sub), "/")
	switch {
	case p == "" && s == "":
		return "/"
	case p == "":
		return "/" + s
	case s == "":
		return "/" + p
	default:
		return "/" + p + "/" + s
	}
}

func extractTSRouteHandlerName(argsPart string) string {
	argsPart = strings.TrimSpace(argsPart)
	if argsPart == "" {
		return ""
	}
	// Take the last comma-separated top-level argument (skips middlewares like authGuard, validate, listOrders).
	parts := strings.Split(argsPart, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		cand := strings.TrimSpace(parts[i])
		cand = strings.TrimRight(cand, ";)")
		cand = strings.TrimSpace(cand)
		if cand == "" || strings.HasPrefix(cand, "(") || strings.HasPrefix(cand, "async") || strings.HasPrefix(cand, "function") || strings.Contains(cand, "=>") {
			continue
		}
		if idx := strings.IndexAny(cand, " \t({"); idx >= 0 {
			cand = strings.TrimSpace(cand[:idx])
		}
		if cand != "" && len(cand) <= 64 {
			return cand
		}
	}
	return ""
}

func parseTSJSFile(raw []byte, pf *parsedFile) {
	text := string(raw)

	for _, m := range reTSImportFrom.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 && strings.TrimSpace(m[1]) != "" {
			pf.Imports = append(pf.Imports, strings.TrimSpace(m[1]))
		}
	}
	for _, m := range reTSRequire.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 && strings.TrimSpace(m[1]) != "" {
			pf.Imports = append(pf.Imports, strings.TrimSpace(m[1]))
		}
	}
	for _, m := range reTSExportDecl.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			pf.Symbols = append(pf.Symbols, m[1])
		}
	}
	if reTSNgDecorator.MatchString(text) {
		for _, m := range reTSClassAfterNg.FindAllStringSubmatch(text, -1) {
			if len(m) > 1 {
				pf.Symbols = append(pf.Symbols, m[1])
			}
		}
	}

	// Extract Angular DI via inject(FooService) and constructor(...: FooService)
	for _, m := range reTSInjectFn.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 && !tsBuiltinTypes[m[1]] {
			pf.Injects = append(pf.Injects, m[1])
		}
	}
	for _, cm := range reTSConstructor.FindAllStringSubmatch(text, -1) {
		if len(cm) > 1 {
			for _, pm := range reTSParamType.FindAllStringSubmatch(cm[1], -1) {
				if len(pm) > 1 && !tsBuiltinTypes[pm[1]] {
					pf.Injects = append(pf.Injects, pm[1])
				}
			}
		}
	}

	// Line-by-line SymbolDefs, routes, calls, type refs, and complexity estimation
	lines := strings.Split(text, "\n")
	pendingNgKind := ""
	pendingNgLine := 0
	nestControllerPrefix := ""
	hasNestController := false
	pendingChainPath := ""
	pendingChainLine := 0
	lowerPath := strings.ToLower(pf.RelPath)
	isRouteFile := strings.Contains(lowerPath, "route") ||
		strings.Contains(text, "Routes") ||
		strings.Contains(text, "loadComponent") ||
		strings.Contains(text, "loadChildren")
	hasAngularRouterImport := strings.Contains(text, "@angular/router") ||
		strings.Contains(text, "loadComponent") ||
		strings.Contains(text, "loadChildren")

	complexity := 1
	inBlockComment := false
	backendRouteLines := make(map[int]bool)

	for idx, line := range lines {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if inBlockComment {
			if end := strings.Index(trimmed, "*/"); end >= 0 {
				inBlockComment = false
			}
			continue
		}
		if strings.HasPrefix(trimmed, "/*") {
			if !strings.Contains(trimmed, "*/") {
				inBlockComment = true
			}
			continue
		}
		if strings.HasPrefix(trimmed, "//") {
			continue
		}

		// Track @Component / @Injectable decorators preceding a class declaration.
		if dm := reTSNgDecorator.FindStringSubmatch(trimmed); len(dm) > 1 {
			switch dm[1] {
			case "Component":
				pendingNgKind = "component"
				pendingNgLine = lineNum
			case "Injectable":
				pendingNgKind = "service"
				pendingNgLine = lineNum
			}
		}

		// Backend JS/TS HTTP Route extraction:
		// 1) NestJS @Controller('prefix') + @Get/@Post/@Put/@Patch/@Delete/@Options/@Head/@All
		if cm := reTSNestController.FindStringSubmatch(trimmed); len(cm) > 1 {
			nestControllerPrefix = strings.TrimSpace(cm[1])
			hasNestController = true
			backendRouteLines[lineNum] = true
		}
		if hasNestController {
			if mm := reTSNestMethod.FindStringSubmatch(trimmed); len(mm) > 2 {
				method := normalizeTSHTTPMethod(mm[1])
				fullRoutePath := joinHTTPRoutePath(nestControllerPrefix, mm[2])
				handler := ""
				for peek := idx + 1; peek < len(lines) && peek <= idx+5; peek++ {
					pt := strings.TrimSpace(lines[peek])
					if pt == "" || strings.HasPrefix(pt, "@") || strings.HasPrefix(pt, "//") {
						continue
					}
					if hm := reTSMethodNamePeek.FindStringSubmatch(pt); len(hm) > 1 && !tsIgnoredFuncs[hm[1]] {
						handler = hm[1]
					}
					break
				}
				pf.Routes = append(pf.Routes, parsedRoute{
					Method:  method,
					Path:    fullRoutePath,
					Handler: handler,
					Line:    lineNum,
				})
				backendRouteLines[lineNum] = true
			}
		}

		// 2) Express / Fastify / Hono shorthand: app|router|server|fastify|hono|*Router.get('/path', handler)
		if bm := reTSBackendRouteCall.FindAllStringSubmatch(trimmed, -1); len(bm) > 0 {
			for _, m := range bm {
				if len(m) > 4 {
					method := normalizeTSHTTPMethod(m[2])
					routePath := strings.TrimSpace(m[3])
					handler := extractTSRouteHandlerName(m[4])
					if routePath != "" && strings.HasPrefix(routePath, "/") {
						pf.Routes = append(pf.Routes, parsedRoute{
							Method:  method,
							Path:    routePath,
							Handler: handler,
							Line:    lineNum,
						})
						backendRouteLines[lineNum] = true
					}
				}
			}
		}

		// 3) Express router.route('/path').get(h1).post(h2)
		if rcm := reTSRouteChainStart.FindStringSubmatch(trimmed); len(rcm) > 1 {
			pendingChainPath = strings.TrimSpace(rcm[1])
			pendingChainLine = lineNum
			backendRouteLines[lineNum] = true
		}
		if pendingChainPath != "" && lineNum-pendingChainLine <= 6 {
			for _, m := range reTSRouteChainMethod.FindAllStringSubmatch(trimmed, -1) {
				if len(m) > 2 {
					pf.Routes = append(pf.Routes, parsedRoute{
						Method:  normalizeTSHTTPMethod(m[1]),
						Path:    pendingChainPath,
						Handler: extractTSRouteHandlerName(m[2]),
						Line:    lineNum,
					})
					backendRouteLines[lineNum] = true
				}
			}
			if strings.HasSuffix(trimmed, ";") {
				pendingChainPath = ""
			}
		} else if pendingChainPath != "" && lineNum-pendingChainLine > 6 {
			pendingChainPath = ""
		}

		// 4) Fastify object route: fastify.route({ method: 'GET', url: '/api/orders', handler: listOrders })
		if reTSFastifyRouteStart.MatchString(trimmed) {
			blockEnd := min(len(lines), idx+12)
			block := strings.Join(lines[idx:blockEnd], "\n")
			if closeIdx := strings.Index(block, "})"); closeIdx >= 0 {
				block = block[:closeIdx+2]
			}
			mm := reTSFastifyMethod.FindStringSubmatch(block)
			um := reTSFastifyURL.FindStringSubmatch(block)
			if len(mm) > 1 && len(um) > 1 {
				handler := ""
				if hm := reTSFastifyHandler.FindStringSubmatch(block); len(hm) > 1 {
					handler = hm[1]
				}
				pf.Routes = append(pf.Routes, parsedRoute{
					Method:  normalizeTSHTTPMethod(mm[1]),
					Path:    strings.TrimSpace(um[1]),
					Handler: handler,
					Line:    lineNum,
				})
				for k := idx + 1; k <= blockEnd; k++ {
					backendRouteLines[k] = true
				}
			}
		}

		isDeclLine := false
		if m := reTSLineClass.FindStringSubmatch(line); len(m) > 2 {
			kind := "class"
			if pendingNgKind != "" && lineNum-pendingNgLine <= 160 {
				kind = pendingNgKind
			}
			pendingNgKind = ""
			pf.SymbolDefs = append(pf.SymbolDefs, SymbolDef{
				Name:     m[2],
				Kind:     kind,
				File:     pf.RelPath,
				Line:     lineNum,
				Exported: strings.TrimSpace(m[1]) != "",
			})
			isDeclLine = true
		} else if m := reTSLineInterface.FindStringSubmatch(line); len(m) > 2 {
			pf.SymbolDefs = append(pf.SymbolDefs, SymbolDef{
				Name:     m[2],
				Kind:     "interface",
				File:     pf.RelPath,
				Line:     lineNum,
				Exported: strings.TrimSpace(m[1]) != "",
			})
			isDeclLine = true
		} else if m := reTSLineType.FindStringSubmatch(line); len(m) > 2 {
			pf.SymbolDefs = append(pf.SymbolDefs, SymbolDef{
				Name:     m[2],
				Kind:     "type",
				File:     pf.RelPath,
				Line:     lineNum,
				Exported: strings.TrimSpace(m[1]) != "",
			})
			isDeclLine = true
		} else if m := reTSLineFunction.FindStringSubmatch(line); len(m) > 2 {
			pf.SymbolDefs = append(pf.SymbolDefs, SymbolDef{
				Name:     m[2],
				Kind:     "func",
				File:     pf.RelPath,
				Line:     lineNum,
				Exported: strings.TrimSpace(m[1]) != "",
			})
			isDeclLine = true
		}

		if isRouteFile && !backendRouteLines[lineNum] && (hasAngularRouterImport || !hasNestController) {
			for _, m := range reTSNgRoute.FindAllStringSubmatch(line, -1) {
				if len(m) > 1 {
					rp := strings.TrimSpace(m[1])
					if rp == "" || rp == "**" {
						continue
					}
					if !strings.HasPrefix(rp, "/") {
						rp = "/" + rp
					}
					pf.Routes = append(pf.Routes, parsedRoute{
						Method: "UI",
						Path:   rp,
						Line:   lineNum,
					})
				}
			}
		}

		// Extract frontend API URL calls on non-backend-route lines.
		if !backendRouteLines[lineNum] && !strings.Contains(trimmed, ".startsWith(") {
			for _, m := range reTSAPIURL.FindAllStringSubmatch(trimmed, -1) {
				if len(m) > 1 {
					if norm := normalizeAPIPath(m[1]); norm != "/" && norm != "/api" {
						pf.APIURLs = append(pf.APIURLs, norm)
					}
				}
			}
			// Also capture non-/api/ API calls (/v1/, /v2/, /graphql, /auth/, /ws, /health) when line looks like an HTTP call.
			if reTSHTTPClientHint.MatchString(trimmed) && !strings.Contains(trimmed, "path:") {
				for _, m := range reTSExtendedAPIURL.FindAllStringSubmatch(trimmed, -1) {
					if len(m) > 1 {
						if norm := normalizeAPIPath(m[1]); norm != "/" && norm != "/api" {
							pf.APIURLs = append(pf.APIURLs, norm)
						}
					}
				}
			}
		}

		// Skip import/export-from lines for calls & type refs
		if !strings.HasPrefix(trimmed, "import ") && !strings.HasPrefix(trimmed, "export ") {
			complexity += len(reTSComplexityTok.FindAllString(trimmed, -1))
		}

		if !strings.HasPrefix(trimmed, "import ") {
			// Extract TypeRefs (skip self-defining type declarations unless extends/implements)
			for _, tm := range reTSTypeAnnot.FindAllStringSubmatch(trimmed, -1) {
				if len(tm) > 1 && !tsBuiltinTypes[tm[1]] {
					pf.TypeRefs = append(pf.TypeRefs, tm[1])
				}
			}

			// Extract calls (skip class/function/method signature definition lines)
			if !isDeclLine && !looksLikeTSMethodDef(trimmed) {
				for _, cm := range reTSThisMemberCall.FindAllStringSubmatch(trimmed, -1) {
					if len(cm) > 2 {
						pf.Calls = append(pf.Calls, cm[1]+"."+cm[2])
					}
				}
				for _, cm := range reTSMemberCall.FindAllStringSubmatch(trimmed, -1) {
					if len(cm) > 2 && !tsIgnoredCallers[cm[1]] {
						pf.Calls = append(pf.Calls, cm[1]+"."+cm[2])
					}
				}
				for _, cm := range reTSFuncCall.FindAllStringSubmatch(trimmed, -1) {
					if len(cm) > 1 && !tsIgnoredFuncs[cm[1]] && len(cm[1]) > 1 {
						// Avoid matching method names already captured as obj.method(
						idxPos := strings.Index(trimmed, cm[1]+"(")
						if idxPos > 0 && trimmed[idxPos-1] == '.' {
							continue
						}
						pf.Calls = append(pf.Calls, cm[1])
					}
				}
			}
		}
	}

	pf.Complexity = complexity
}

var reTSMethodDefLine = regexp.MustCompile(`^(?:(?:public|private|protected|readonly|static|async|override|get|set)\s+)*[A-Za-z_$][A-Za-z0-9_$]*\s*(?:<[^>]*>)?\s*\([^)]*\)\s*(?::.*)?\{\s*$`)

func looksLikeTSMethodDef(trimmed string) bool {
	if len(trimmed) > 300 || !strings.HasSuffix(trimmed, "{") {
		return false
	}
	for _, kw := range []string{"if ", "if(", "for ", "for(", "while ", "while(", "switch ", "switch(", "catch ", "catch(", "return ", "throw ", "const ", "let ", "var ", "await ", "new "} {
		if strings.HasPrefix(trimmed, kw) {
			return false
		}
	}
	return reTSMethodDefLine.MatchString(trimmed)
}

var reTemplateVar = regexp.MustCompile(`\$\{[^}]+\}`)

func normalizeAPIPath(raw string) string {
	// Strip query string
	if idx := strings.IndexByte(raw, '?'); idx >= 0 {
		raw = raw[:idx]
	}
	// Replace JS template interpolations ${...} with {param}
	raw = reTemplateVar.ReplaceAllString(raw, "{param}")
	raw = strings.TrimRight(raw, "/")
	if raw == "" {
		return "/"
	}
	return raw
}

// --- Python Parser ---

var (
	rePyImport          = regexp.MustCompile(`(?m)^\s*import\s+([A-Za-z0-9_.,\s]+)`)
	rePyFromImportMulti = regexp.MustCompile(`(?m)^\s*from\s+(\.+[A-Za-z0-9_.]*|[A-Za-z0-9_.]+)\s+import\s*\(([\s\S]*?)\)`)
	rePyFromImportLine  = regexp.MustCompile(`(?m)^\s*from\s+(\.+[A-Za-z0-9_.]*|[A-Za-z0-9_.]+)\s+import\s+([^\n#(]+)`)
	rePyDef             = regexp.MustCompile(`(?m)^(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)`)
	rePyClass           = regexp.MustCompile(`(?m)^class\s+([A-Za-z_][A-Za-z0-9_]*)`)
	rePyLineClass       = regexp.MustCompile(`^(\s*)class\s+([A-Za-z_][A-Za-z0-9_]*)`)
	rePyLineDef         = regexp.MustCompile(`^(\s*)(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)`)
	rePyRoute           = regexp.MustCompile(`@(?:app|router|bp)\.(get|post|put|delete|patch|route)\(\s*['"]([^'"]+)['"]`)
	rePyCall            = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)?)\s*\(`)
	rePyComplexityTok   = regexp.MustCompile(`\b(?:if|elif|for|while|except|and|or)\b`)
)

var pyIgnoredCalls = map[string]bool{
	"def": true, "class": true, "if": true, "elif": true, "while": true, "for": true,
	"return": true, "print": true, "len": true, "range": true, "str": true, "int": true,
	"float": true, "bool": true, "list": true, "dict": true, "set": true, "tuple": true,
	"isinstance": true, "issubclass": true, "super": true, "type": true, "open": true,
	"enumerate": true, "zip": true, "map": true, "filter": true, "sorted": true,
	"min": true, "max": true, "sum": true, "any": true, "all": true, "abs": true,
	"hasattr": true, "getattr": true, "setattr": true, "delattr": true, "repr": true,
	"Exception": true, "ValueError": true, "TypeError": true, "KeyError": true,
	"RuntimeError": true, "NotImplementedError": true, "OSError": true, "IOError": true,
}

func appendPythonFromImports(mod, itemsRaw string, out *[]string) {
	mod = strings.TrimSpace(mod)
	if mod == "" {
		return
	}
	emitted := false
	for _, part := range strings.Split(itemsRaw, ",") {
		part = strings.TrimSpace(part)
		if idx := strings.IndexByte(part, '#'); idx >= 0 {
			part = strings.TrimSpace(part[:idx])
		}
		if part == "" || part == "*" || part == "\\" {
			continue
		}
		toks := strings.Fields(part)
		if len(toks) == 0 {
			continue
		}
		name := strings.Trim(toks[0], "()")
		if name == "" || name == "*" {
			continue
		}
		if strings.HasSuffix(mod, ".") {
			*out = append(*out, mod+name)
		} else {
			*out = append(*out, mod+"."+name)
		}
		emitted = true
	}
	if !emitted {
		*out = append(*out, mod)
	}
}

func parsePythonFile(raw []byte, pf *parsedFile) {
	text := string(raw)
	for _, m := range rePyImport.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			for _, part := range strings.Split(m[1], ",") {
				tok := strings.Fields(strings.TrimSpace(part))
				if len(tok) > 0 {
					pf.Imports = append(pf.Imports, tok[0])
				}
			}
		}
	}
	for _, m := range rePyFromImportMulti.FindAllStringSubmatch(text, -1) {
		if len(m) > 2 {
			appendPythonFromImports(m[1], m[2], &pf.Imports)
		}
	}
	for _, m := range rePyFromImportLine.FindAllStringSubmatch(text, -1) {
		if len(m) > 2 {
			appendPythonFromImports(m[1], m[2], &pf.Imports)
		}
	}
	for _, m := range rePyClass.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			pf.Symbols = append(pf.Symbols, m[1])
		}
	}
	for _, m := range rePyDef.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 && !strings.HasPrefix(m[1], "_") {
			pf.Symbols = append(pf.Symbols, m[1])
		}
	}

	lines := strings.Split(text, "\n")
	currentClass := ""
	currentClassIndent := -1
	complexity := 1

	for idx, line := range lines {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}

		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if currentClass != "" && indent <= currentClassIndent && !strings.HasPrefix(trimmed, "@") {
			currentClass = ""
			currentClassIndent = -1
		}

		isDefLine := false
		if m := rePyLineClass.FindStringSubmatch(line); len(m) > 2 {
			name := m[2]
			currentClass = name
			currentClassIndent = len(m[1])
			pf.SymbolDefs = append(pf.SymbolDefs, SymbolDef{
				Name:     name,
				Kind:     "class",
				File:     pf.RelPath,
				Line:     lineNum,
				Exported: !strings.HasPrefix(name, "_"),
			})
			isDefLine = true
		} else if m := rePyLineDef.FindStringSubmatch(line); len(m) > 2 {
			name := m[2]
			kind := "func"
			recv := ""
			if currentClass != "" && len(m[1]) > currentClassIndent {
				kind = "method"
				recv = currentClass
			}
			pf.SymbolDefs = append(pf.SymbolDefs, SymbolDef{
				Name:     name,
				Kind:     kind,
				File:     pf.RelPath,
				Line:     lineNum,
				Receiver: recv,
				Exported: !strings.HasPrefix(name, "_"),
			})
			isDefLine = true
		}

		for _, m := range rePyRoute.FindAllStringSubmatch(line, -1) {
			if len(m) > 2 && strings.HasPrefix(m[2], "/") {
				method := strings.ToUpper(m[1])
				if method == "ROUTE" {
					method = ""
				}
				handler := ""
				for peek := idx + 1; peek < len(lines) && peek <= idx+4; peek++ {
					pt := strings.TrimSpace(lines[peek])
					if pt == "" || strings.HasPrefix(pt, "@") || strings.HasPrefix(pt, "#") {
						continue
					}
					if dm := rePyLineDef.FindStringSubmatch(lines[peek]); len(dm) > 2 {
						handler = dm[2]
					}
					break
				}
				pf.Routes = append(pf.Routes, parsedRoute{
					Method:  method,
					Path:    m[2],
					Handler: handler,
					Line:    lineNum,
				})
			}
		}

		complexity += len(rePyComplexityTok.FindAllString(trimmed, -1))

		if !isDefLine && !strings.HasPrefix(trimmed, "import ") && !strings.HasPrefix(trimmed, "from ") {
			for _, cm := range rePyCall.FindAllStringSubmatch(trimmed, -1) {
				if len(cm) > 1 {
					target := cm[1]
					if pyIgnoredCalls[target] || strings.HasPrefix(target, "self.") {
						if strings.HasPrefix(target, "self.") {
							short := strings.TrimPrefix(target, "self.")
							if !pyIgnoredCalls[short] {
								pf.Calls = append(pf.Calls, short)
							}
						}
						continue
					}
					pf.Calls = append(pf.Calls, target)
				}
			}
		}
	}
	pf.Complexity = complexity
}

// --- Rust Parser ---

var (
	reRsMod           = regexp.MustCompile(`(?m)^\s*(?:pub(?:\([^)]*\))?\s+)?mod\s+([A-Za-z_][A-Za-z0-9_]*)\s*;`)
	reRsUse           = regexp.MustCompile(`(?m)^\s*(?:pub(?:\([^)]*\))?\s+)?use\s+([A-Za-z_][A-Za-z0-9_:]*)(?:::\{([^}]+)\})?`)
	reRsDecl          = regexp.MustCompile(`(?m)^\s*pub(?:\([^)]*\))?\s+(?:async\s+)?(?:unsafe\s+)?(?:fn|struct|enum|trait|type)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reRsLineDecl      = regexp.MustCompile(`^\s*(pub(?:\([^)]*\))?\s+)?(?:async\s+)?(?:unsafe\s+)?(fn|struct|trait|enum|type)\s+([A-Za-z_][A-Za-z0-9_]*)`)
	reRsLineImpl      = regexp.MustCompile(`^\s*(?:unsafe\s+)?impl(?:<[^>]*>)?\s+(?:[A-Za-z0-9_:<>]+\s+for\s+)?([A-Za-z_][A-Za-z0-9_]*)`)
	reRsCall          = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*(?:::[A-Za-z_][A-Za-z0-9_]*|\.[A-Za-z_][A-Za-z0-9_]*)?)\s*\(`)
	reRsComplexityTok = regexp.MustCompile(`\b(?:if|for|while|match)\b|=>|&&|\|\|`)
)

var rsIgnoredUseRoots = map[string]bool{
	"std": true, "core": true, "alloc": true,
}

var rsIgnoredCalls = map[string]bool{
	"fn": true, "if": true, "while": true, "for": true, "match": true, "loop": true,
	"return": true, "Some": true, "None": true, "Ok": true, "Err": true,
	"Box": true, "Vec": true, "String": true, "Arc": true, "Rc": true,
	"println": true, "eprintln": true, "format": true, "vec": true,
	"assert": true, "assert_eq": true, "assert_ne": true, "panic": true,
	"todo": true, "unimplemented": true, "unreachable": true,
}

func parseRustFile(raw []byte, pf *parsedFile) {
	text := string(raw)
	for _, m := range reRsMod.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			pf.Imports = append(pf.Imports, "mod:"+m[1])
		}
	}
	for _, m := range reRsUse.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			base := strings.TrimRight(strings.TrimSpace(m[1]), ":")
			if base == "" {
				continue
			}
			rootSeg := base
			if sep := strings.Index(base, "::"); sep >= 0 {
				rootSeg = base[:sep]
			}
			if rsIgnoredUseRoots[rootSeg] {
				continue
			}
			if len(m) > 2 && strings.TrimSpace(m[2]) != "" {
				addedGroup := false
				for _, item := range strings.Split(m[2], ",") {
					item = strings.TrimSpace(item)
					if asIdx := strings.Index(item, " as "); asIdx >= 0 {
						item = strings.TrimSpace(item[:asIdx])
					}
					if item == "" || item == "*" {
						continue
					}
					if item == "self" {
						pf.Imports = append(pf.Imports, base)
					} else {
						pf.Imports = append(pf.Imports, base+"::"+item)
					}
					addedGroup = true
				}
				if !addedGroup {
					pf.Imports = append(pf.Imports, base)
				}
			} else if strings.Contains(base, "::") {
				pf.Imports = append(pf.Imports, base)
			}
		}
	}
	for _, m := range reRsDecl.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			pf.Symbols = append(pf.Symbols, m[1])
		}
	}

	lines := strings.Split(text, "\n")
	currentImpl := ""
	braceDepth := 0
	implStartDepth := -1
	complexity := 1

	for idx, line := range lines {
		lineNum := idx + 1
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") {
			continue
		}

		isDefLine := false
		if m := reRsLineImpl.FindStringSubmatch(line); len(m) > 1 {
			currentImpl = m[1]
			implStartDepth = braceDepth
			pf.SymbolDefs = append(pf.SymbolDefs, SymbolDef{
				Name:     m[1],
				Kind:     "impl",
				File:     pf.RelPath,
				Line:     lineNum,
				Exported: true,
			})
			isDefLine = true
		} else if m := reRsLineDecl.FindStringSubmatch(line); len(m) > 3 {
			exported := strings.TrimSpace(m[1]) != ""
			rawKind := m[2]
			name := m[3]
			kind := rawKind
			recv := ""
			if rawKind == "fn" {
				if currentImpl != "" && braceDepth > implStartDepth {
					kind = "method"
					recv = currentImpl
				} else {
					kind = "func"
				}
			}
			pf.SymbolDefs = append(pf.SymbolDefs, SymbolDef{
				Name:     name,
				Kind:     kind,
				File:     pf.RelPath,
				Line:     lineNum,
				Receiver: recv,
				Exported: exported,
			})
			isDefLine = true
		}

		complexity += len(reRsComplexityTok.FindAllString(trimmed, -1))

		if !isDefLine && !strings.HasPrefix(trimmed, "use ") && !strings.HasPrefix(trimmed, "mod ") {
			for _, cm := range reRsCall.FindAllStringSubmatch(trimmed, -1) {
				if len(cm) > 1 {
					target := cm[1]
					if rsIgnoredCalls[target] {
						continue
					}
					pf.Calls = append(pf.Calls, target)
				}
			}
		}

		braceDepth += strings.Count(trimmed, "{") - strings.Count(trimmed, "}")
		if braceDepth < 0 {
			braceDepth = 0
		}
		if currentImpl != "" && braceDepth <= implStartDepth {
			currentImpl = ""
			implStartDepth = -1
		}
	}
	pf.Complexity = complexity
}

// --- SQL Parser ---

var (
	reSQLCreate = regexp.MustCompile(`(?i)\bCREATE\s+(?:OR\s+REPLACE\s+)?(?:TEMP(?:ORARY)?\s+)?(?:TABLE|VIEW|MATERIALIZED\s+VIEW|FUNCTION|TRIGGER)\s+(?:IF\s+NOT\s+EXISTS\s+)?([A-Za-z0-9_."` + "`" + `]+)`)
	reSQLRef    = regexp.MustCompile(`(?i)\bREFERENCES\s+([A-Za-z0-9_."` + "`" + `]+)`)
)

func parseSQLFile(raw []byte, pf *parsedFile) {
	text := string(raw)
	lines := strings.Split(text, "\n")
	for idx, line := range lines {
		for _, m := range reSQLCreate.FindAllStringSubmatch(line, -1) {
			if len(m) > 1 {
				name := strings.Trim(m[1], "\"`")
				pf.Symbols = append(pf.Symbols, name)
				pf.SymbolDefs = append(pf.SymbolDefs, SymbolDef{
					Name:     name,
					Kind:     "table",
					File:     pf.RelPath,
					Line:     idx + 1,
					Exported: true,
				})
			}
		}
	}
	for _, m := range reSQLRef.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			name := strings.Trim(m[1], "\"`")
			pf.Mentions = append(pf.Mentions, "table:"+strings.ToLower(name))
		}
	}
}

// --- Markdown Parser ---

var (
	reMDHeading = regexp.MustCompile(`(?m)^#{1,3}\s+(.+)$`)
	reMDLink    = regexp.MustCompile(`\[[^\]]+\]\(([^)#\s]+)(?:#[^)]+)?\)`)
	reMDCodeRef = regexp.MustCompile("`([A-Za-z0-9_./-]+\\.(?:go|ts|tsx|js|jsx|mjs|py|rs|sql|yaml|yml|json|md))`")
)

func parseMarkdownFile(raw []byte, pf *parsedFile) {
	text := string(raw)
	for _, m := range reMDHeading.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			h := strings.TrimSpace(strings.TrimRight(m[1], "#"))
			if h != "" && len(pf.Symbols) < 12 {
				pf.Symbols = append(pf.Symbols, h)
			}
		}
	}
	for _, m := range reMDLink.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			target := strings.TrimSpace(m[1])
			if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "mailto:") {
				continue
			}
			pf.DocLinks = append(pf.DocLinks, target)
		}
	}
	for _, m := range reMDCodeRef.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			pf.Mentions = append(pf.Mentions, strings.TrimSpace(m[1]))
		}
	}
}

// --- OpenAPI / JSON Schema Parser ---

func parseJSONSchemaOrOpenAPI(raw []byte, pf *parsedFile) bool {
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
		return false
	}
	return extractSchemaMap(doc, pf)
}

func parseYAMLSchemaOrOpenAPI(raw []byte, pf *parsedFile) bool {
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil || doc == nil {
		return false
	}
	return extractSchemaMap(doc, pf)
}

func extractSchemaMap(doc map[string]any, pf *parsedFile) bool {
	_, hasOpenAPI := doc["openapi"]
	_, hasSwagger := doc["swagger"]
	_, hasSchema := doc["$schema"]
	_, hasPaths := doc["paths"]
	_, hasDefs := doc["$defs"]
	_, hasDefinitions := doc["definitions"]

	if !hasOpenAPI && !hasSwagger && !hasSchema && !hasPaths && !hasDefs && !hasDefinitions {
		return false
	}
	pf.Kind = "schema"

	if paths, ok := doc["paths"].(map[string]any); ok {
		for _, p := range slices.Sorted(maps.Keys(paths)) {
			if !strings.HasPrefix(p, "/") {
				continue
			}
			if methodsMap, ok := paths[p].(map[string]any); ok {
				added := false
				for _, m := range slices.Sorted(maps.Keys(methodsMap)) {
					if isHTTPMethod(m) {
						pf.Routes = append(pf.Routes, parsedRoute{
							Method: strings.ToUpper(m),
							Path:   p,
						})
						added = true
					}
				}
				if !added {
					pf.Routes = append(pf.Routes, parsedRoute{Path: p})
				}
			} else {
				pf.Routes = append(pf.Routes, parsedRoute{Path: p})
			}
		}
	}

	if comps, ok := doc["components"].(map[string]any); ok {
		if schemas, ok := comps["schemas"].(map[string]any); ok {
			pf.Symbols = append(pf.Symbols, slices.Sorted(maps.Keys(schemas))...)
		}
	}
	if defs, ok := doc["$defs"].(map[string]any); ok {
		pf.Symbols = append(pf.Symbols, slices.Sorted(maps.Keys(defs))...)
	}
	if defs, ok := doc["definitions"].(map[string]any); ok {
		pf.Symbols = append(pf.Symbols, slices.Sorted(maps.Keys(defs))...)
	}
	if props, ok := doc["properties"].(map[string]any); ok && len(pf.Symbols) == 0 {
		pf.Symbols = append(pf.Symbols, slices.Sorted(maps.Keys(props))...)
	}
	if title, ok := doc["title"].(string); ok && strings.TrimSpace(title) != "" {
		pf.Symbols = append([]string{strings.TrimSpace(title)}, pf.Symbols...)
	}
	return true
}

func dedupeLimitStrings(in []string, limit int) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}
