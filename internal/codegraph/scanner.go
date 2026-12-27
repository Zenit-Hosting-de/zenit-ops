package codegraph

import (
	"bufio"
	"bytes"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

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
		raw, err := os.ReadFile(full)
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

func readGoModulePathFromFile(goModPath string) string {
	raw, err := os.ReadFile(goModPath)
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
	raw, err := os.ReadFile(goWorkPath)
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

func scanRepository(rootPath string) ([]*parsedFile, string, error) {
	files, goModule, _, err := scanRepositoryIncremental(rootPath)
	return files, goModule, err
}

func scanRepositoryIncremental(rootPath string) (files []*parsedFile, goModule string, stats BuildStats, err error) {
	start := time.Now()
	workers := max(2, min(runtime.GOMAXPROCS(0), 8))
	stats = BuildStats{
		WorkersUsed:   workers,
		EngineVersion: "v2.0",
	}

	info, statErr := os.Stat(rootPath)
	if statErr != nil {
		return nil, "", stats, statErr
	}
	if !info.IsDir() {
		return nil, "", stats, fs.ErrInvalid
	}

	ignores := loadIgnoreMatcher(rootPath)
	goModule = readGoModulePath(rootPath)
	oldCache := loadParseCache(rootPath)

	// Phase 1: Walk directory sequentially collecting candidate file metadata.
	var candidates []scanCandidate
	walkErr := filepath.WalkDir(rootPath, func(fullPath string, d fs.DirEntry, walkItemErr error) error {
		if walkItemErr != nil {
			return nil
		}
		if fullPath == rootPath {
			return nil
		}
		rel, relErr := filepath.Rel(rootPath, fullPath)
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
		return nil, goModule, stats, walkErr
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
	if cacheDirty && len(newCache.Entries) > 0 {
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

	return files, goModule, stats, nil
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
