package codegraph

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

type tsPathMapping struct {
	prefix  string
	suffix  string
	hasWild bool
	targets []string // repo-relative slash patterns (may contain '*')
}

type tsConfigInfo struct {
	ConfigDir string // "." for root, or slash-separated relative dir like "frontend"
	BaseDir   string // resolved baseUrl relative to repo root
	HasBase   bool
	Mappings  []tsPathMapping
}

type rawTSConfigJSON struct {
	Extends         string `json:"extends"`
	CompilerOptions struct {
		BaseURL string              `json:"baseUrl"`
		Paths   map[string][]string `json:"paths"`
	} `json:"compilerOptions"`
}

func stripJSONC(raw []byte) []byte {
	// Pass 1: strip // and /* */ comments while respecting double-quoted JSON strings.
	noComments := make([]byte, 0, len(raw))
	inStr := false
	escaped := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if inStr {
			noComments = append(noComments, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			noComments = append(noComments, c)
			continue
		}
		if c == '/' && i+1 < len(raw) && raw[i+1] == '/' {
			i += 2
			for i < len(raw) && raw[i] != '\n' {
				i++
			}
			if i < len(raw) {
				noComments = append(noComments, '\n')
			}
			continue
		}
		if c == '/' && i+1 < len(raw) && raw[i+1] == '*' {
			i += 2
			for i+1 < len(raw) && !(raw[i] == '*' && raw[i+1] == '/') {
				i++
			}
			i++ // skip '/'
			continue
		}
		noComments = append(noComments, c)
	}

	// Pass 2: strip trailing commas before '}' or ']' outside strings.
	out := make([]byte, 0, len(noComments))
	inStr = false
	escaped = false
	for i := 0; i < len(noComments); i++ {
		c := noComments[i]
		if inStr {
			out = append(out, c)
			if escaped {
				escaped = false
			} else if c == '\\' {
				escaped = true
			} else if c == '"' {
				inStr = false
			}
			continue
		}
		if c == '"' {
			inStr = true
			out = append(out, c)
			continue
		}
		if c == ',' {
			j := i + 1
			for j < len(noComments) && (noComments[j] == ' ' || noComments[j] == '\t' || noComments[j] == '\r' || noComments[j] == '\n') {
				j++
			}
			if j < len(noComments) && (noComments[j] == '}' || noComments[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}

func loadTSConfigs(rootPath string) []tsConfigInfo {
	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || isProtectedCodegraphPath(cleanRoot) {
		return nil
	}

	ignores := loadIgnoreMatcher(cleanRoot)
	byDir := make(map[string]*tsConfigInfo)

	mergeConfig := func(fullPath, configRelDir string) {
		baseURL, hasBase, paths := parseTSConfigRecursive(cleanRoot, fullPath, 0, map[string]bool{})
		if !hasBase && len(paths) == 0 {
			return
		}
		if configRelDir == "" {
			configRelDir = "."
		}
		resolvedBase := configRelDir
		if hasBase && strings.TrimSpace(baseURL) != "" {
			b := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(baseURL)), "./")
			if configRelDir == "." {
				resolvedBase = path.Clean(b)
			} else {
				resolvedBase = path.Clean(path.Join(configRelDir, b))
			}
			if resolvedBase == "" {
				resolvedBase = "."
			}
		}

		info, exists := byDir[configRelDir]
		if !exists {
			info = &tsConfigInfo{
				ConfigDir: configRelDir,
				BaseDir:   resolvedBase,
				HasBase:   hasBase,
			}
			byDir[configRelDir] = info
		} else if hasBase && !info.HasBase {
			info.BaseDir = resolvedBase
			info.HasBase = true
		}

		for alias, rawTargets := range paths {
			alias = strings.TrimSpace(alias)
			if alias == "" || len(rawTargets) == 0 {
				continue
			}
			m := tsPathMapping{}
			if star := strings.IndexByte(alias, '*'); star >= 0 {
				m.hasWild = true
				m.prefix = alias[:star]
				m.suffix = alias[star+1:]
			} else {
				m.prefix = alias
			}
			for _, t := range rawTargets {
				t = strings.TrimSpace(filepath.ToSlash(t))
				if t == "" {
					continue
				}
				// Resolve target relative to BaseDir (or ConfigDir if baseUrl not set).
				anchor := resolvedBase
				if anchor == "" {
					anchor = configRelDir
				}
				var fullTarget string
				if anchor == "." {
					fullTarget = strings.TrimPrefix(path.Clean(t), "./")
				} else {
					fullTarget = strings.TrimPrefix(path.Clean(path.Join(anchor, t)), "./")
				}
				if fullTarget != "" && !strings.HasPrefix(fullTarget, "..") {
					m.targets = append(m.targets, fullTarget)
				}
			}
			if len(m.targets) > 0 {
				info.Mappings = append(info.Mappings, m)
			}
		}
	}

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
		switch lowerName {
		case "tsconfig.json", "tsconfig.base.json", "tsconfig.app.json", "jsconfig.json":
			mergeConfig(fullPath, path.Dir(relSlash))
		}
		return nil
	})

	configs := make([]tsConfigInfo, 0, len(byDir))
	for _, cfg := range byDir {
		// Sort mappings by specificity: exact matches & longest prefixes first.
		sort.Slice(cfg.Mappings, func(i, j int) bool {
			if cfg.Mappings[i].hasWild != cfg.Mappings[j].hasWild {
				return !cfg.Mappings[i].hasWild
			}
			if len(cfg.Mappings[i].prefix) != len(cfg.Mappings[j].prefix) {
				return len(cfg.Mappings[i].prefix) > len(cfg.Mappings[j].prefix)
			}
			return cfg.Mappings[i].prefix < cfg.Mappings[j].prefix
		})
		configs = append(configs, *cfg)
	}
	// Sort configs by deepest directory first so nested frontend/tsconfig.json wins over root tsconfig.json.
	sort.Slice(configs, func(i, j int) bool {
		if configs[i].ConfigDir == "." && configs[j].ConfigDir != "." {
			return false
		}
		if configs[i].ConfigDir != "." && configs[j].ConfigDir == "." {
			return true
		}
		if len(configs[i].ConfigDir) != len(configs[j].ConfigDir) {
			return len(configs[i].ConfigDir) > len(configs[j].ConfigDir)
		}
		return configs[i].ConfigDir < configs[j].ConfigDir
	})
	return configs
}

func parseTSConfigRecursive(cleanRoot, cfgPath string, depth int, visited map[string]bool) (baseURL string, hasBase bool, paths map[string][]string) {
	if depth > 6 {
		return "", false, nil
	}
	absCfg := filepath.Clean(cfgPath)
	if visited[absCfg] || isProtectedCodegraphPath(absCfg) {
		return "", false, nil
	}
	visited[absCfg] = true

	raw, err := os.ReadFile(absCfg)
	if err != nil || len(raw) == 0 || len(raw) > maxFileBytes {
		return "", false, nil
	}
	var parsed rawTSConfigJSON
	if err := json.Unmarshal(stripJSONC(raw), &parsed); err != nil {
		return "", false, nil
	}

	paths = make(map[string][]string)
	if ext := strings.TrimSpace(parsed.Extends); ext != "" && (strings.HasPrefix(ext, "./") || strings.HasPrefix(ext, "../")) {
		parentPath := filepath.Clean(filepath.Join(filepath.Dir(absCfg), filepath.FromSlash(ext)))
		if !strings.HasSuffix(strings.ToLower(parentPath), ".json") {
			parentPath += ".json"
		}
		if rel, relErr := filepath.Rel(cleanRoot, parentPath); relErr == nil && !strings.HasPrefix(rel, "..") {
			pBase, pHasBase, pPaths := parseTSConfigRecursive(cleanRoot, parentPath, depth+1, visited)
			if pHasBase {
				// Adjust inherited baseUrl relative to child config dir if needed
				baseURL = pBase
				hasBase = true
			}
			for k, v := range pPaths {
				paths[k] = append([]string(nil), v...)
			}
		}
	}

	if strings.TrimSpace(parsed.CompilerOptions.BaseURL) != "" {
		baseURL = strings.TrimSpace(parsed.CompilerOptions.BaseURL)
		hasBase = true
	}
	for k, v := range parsed.CompilerOptions.Paths {
		paths[k] = append([]string(nil), v...)
	}
	return baseURL, hasBase, paths
}

func probeTSFileCandidates(joined string, fileSet map[string]*parsedFile) string {
	joined = strings.TrimPrefix(path.Clean(joined), "./")
	if joined == "" || joined == "." || strings.HasPrefix(joined, "..") {
		return ""
	}
	candidates := []string{joined}
	// Handle ESM TS imports ending in .js/.mjs referring to .ts/.tsx
	if strings.HasSuffix(joined, ".js") {
		stem := strings.TrimSuffix(joined, ".js")
		candidates = append(candidates, stem+".ts", stem+".tsx")
	} else if strings.HasSuffix(joined, ".mjs") {
		stem := strings.TrimSuffix(joined, ".mjs")
		candidates = append(candidates, stem+".ts", stem+".tsx")
	}
	exts := []string{".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs"}
	for _, ext := range exts {
		candidates = append(candidates, joined+ext)
	}
	for _, idx := range []string{"/index.ts", "/index.tsx", "/index.js", "/index.jsx", "/index.mjs"} {
		candidates = append(candidates, joined+idx)
	}
	for _, c := range candidates {
		c = strings.TrimPrefix(c, "./")
		if _, ok := fileSet[c]; ok {
			return c
		}
	}
	return ""
}

func resolveTSImport(fromRel, spec string, fileSet map[string]*parsedFile) string {
	return resolveTSImportWithConfigs(fromRel, spec, fileSet, nil)
}

func resolveTSImportWithConfigs(fromRel, spec string, fileSet map[string]*parsedFile, tsConfigs []tsConfigInfo) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	// 1. Standard relative imports (./ and ../)
	if strings.HasPrefix(spec, "./") || strings.HasPrefix(spec, "../") {
		baseDir := path.Dir(fromRel)
		joined := path.Clean(path.Join(baseDir, spec))
		if target := probeTSFileCandidates(joined, fileSet); target != "" && target != fromRel {
			return target
		}
		return ""
	}

	// 2. tsconfig.json / jsconfig.json compilerOptions.paths & baseUrl resolution
	if len(tsConfigs) == 0 {
		return ""
	}
	fromClean := strings.TrimPrefix(filepath.ToSlash(fromRel), "./")
	for _, cfg := range tsConfigs {
		if cfg.ConfigDir != "." && fromClean != cfg.ConfigDir && !strings.HasPrefix(fromClean, cfg.ConfigDir+"/") {
			continue
		}
		// Try compilerOptions.paths aliases first.
		for _, m := range cfg.Mappings {
			if m.hasWild {
				if strings.HasPrefix(spec, m.prefix) && strings.HasSuffix(spec, m.suffix) && len(spec) >= len(m.prefix)+len(m.suffix) {
					captured := spec[len(m.prefix) : len(spec)-len(m.suffix)]
					for _, t := range m.targets {
						candidate := strings.Replace(t, "*", captured, 1)
						if resolved := probeTSFileCandidates(candidate, fileSet); resolved != "" && resolved != fromRel {
							return resolved
						}
					}
				}
			} else if spec == m.prefix {
				for _, t := range m.targets {
					if resolved := probeTSFileCandidates(t, fileSet); resolved != "" && resolved != fromRel {
						return resolved
					}
				}
			}
		}
		// Fallback to compilerOptions.baseUrl non-relative lookup (e.g. import 'app/core/api.service').
		if cfg.HasBase {
			var joined string
			if cfg.BaseDir == "." {
				joined = spec
			} else {
				joined = path.Join(cfg.BaseDir, spec)
			}
			if resolved := probeTSFileCandidates(joined, fileSet); resolved != "" && resolved != fromRel {
				return resolved
			}
		}
	}
	return ""
}

func resolvePythonImport(fromRel, spec string, fileSet map[string]*parsedFile) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}

	tryCandidates := func(base string) string {
		if base == "" || base == "." || strings.HasPrefix(base, "..") {
			return ""
		}
		for _, c := range []string{base + ".py", base + "/__init__.py"} {
			c = strings.TrimPrefix(path.Clean(c), "./")
			if c != fromRel {
				if _, ok := fileSet[c]; ok {
					return c
				}
			}
		}
		return ""
	}

	if strings.HasPrefix(spec, ".") {
		dots := 0
		for dots < len(spec) && spec[dots] == '.' {
			dots++
		}
		dir := path.Dir(fromRel)
		for i := 1; i < dots; i++ {
			if dir == "." || dir == "/" {
				return ""
			}
			dir = path.Dir(dir)
		}
		restRaw := strings.Trim(spec[dots:], ".")
		rest := strings.ReplaceAll(restRaw, ".", "/")
		var base string
		if rest == "" {
			base = dir
		} else if dir == "." {
			base = rest
		} else {
			base = path.Clean(path.Join(dir, rest))
		}
		if hit := tryCandidates(base); hit != "" {
			return hit
		}
		// When `from .pkg import Symbol` or `from . import Symbol` imports a symbol from a module file,
		// fall back to the parent module file (pkg.py or pkg/__init__.py).
		if rest != "" {
			parent := path.Dir(base)
			if hit := tryCandidates(parent); hit != "" {
				return hit
			}
		}
		return ""
	}

	base := strings.ReplaceAll(spec, ".", "/")
	if hit := tryCandidates(base); hit != "" {
		return hit
	}
	// Try stripping trailing symbol segment (e.g. `from app.utils import helper` -> `app/utils.py`).
	if strings.Contains(base, "/") {
		if hit := tryCandidates(path.Dir(base)); hit != "" {
			return hit
		}
	}
	// Common Python src/ layout fallback (`src/<pkg>/<mod>.py`).
	if hit := tryCandidates(path.Join("src", base)); hit != "" {
		return hit
	}
	if strings.Contains(base, "/") {
		if hit := tryCandidates(path.Join("src", path.Dir(base))); hit != "" {
			return hit
		}
	}
	return ""
}

func rustCrateSrcRoot(fromRel string) string {
	clean := strings.TrimPrefix(filepath.ToSlash(fromRel), "./")
	if idx := strings.LastIndex(clean, "/src/"); idx >= 0 {
		return clean[:idx+4] // e.g. "crates/engine/src"
	}
	if strings.HasPrefix(clean, "src/") {
		return "src"
	}
	return "src"
}

func resolveRustImport(fromRel, spec string, fileSet map[string]*parsedFile) string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		return ""
	}
	dir := path.Dir(fromRel)
	baseName := path.Base(fromRel)
	fileStem := ""
	if baseName != "mod.rs" && baseName != "lib.rs" && baseName != "main.rs" && strings.HasSuffix(baseName, ".rs") {
		fileStem = strings.TrimSuffix(baseName, ".rs")
	}
	crateSrc := rustCrateSrcRoot(fromRel)

	var candidates []string
	appendModPaths := func(anchor, sub string) {
		if sub == "" {
			return
		}
		if anchor == "" || anchor == "." {
			candidates = append(candidates, sub+".rs", path.Join(sub, "mod.rs"))
		} else {
			candidates = append(candidates, path.Join(anchor, sub+".rs"), path.Join(anchor, sub, "mod.rs"))
		}
	}

	switch {
	case strings.HasPrefix(spec, "mod:"):
		name := strings.TrimPrefix(spec, "mod:")
		appendModPaths(dir, name)
		if fileStem != "" {
			appendModPaths(path.Join(dir, fileStem), name)
		}
		appendModPaths(crateSrc, name)
		if crateSrc != "src" {
			appendModPaths("src", name)
		}

	case strings.HasPrefix(spec, "crate::"):
		parts := strings.Split(strings.TrimPrefix(spec, "crate::"), "::")
		for k := len(parts); k >= 1; k-- {
			sub := path.Join(parts[:k]...)
			appendModPaths(crateSrc, sub)
			if crateSrc != "src" {
				appendModPaths("src", sub)
			}
			candidates = append(candidates, sub+".rs")
		}

	case strings.HasPrefix(spec, "self::"):
		parts := strings.Split(strings.TrimPrefix(spec, "self::"), "::")
		for k := len(parts); k >= 1; k-- {
			sub := path.Join(parts[:k]...)
			appendModPaths(dir, sub)
			if fileStem != "" {
				appendModPaths(path.Join(dir, fileStem), sub)
			}
		}

	case strings.HasPrefix(spec, "super::"):
		rest := spec
		levels := 0
		for strings.HasPrefix(rest, "super::") {
			levels++
			rest = strings.TrimPrefix(rest, "super::")
		}
		parts := strings.Split(rest, "::")
		// In Rust 2018, for `dir/foo.rs`, `super::` points to `dir`; for `dir/foo/mod.rs`, `super::` points to `path.Dir(dir)`.
		anchors := []string{}
		if fileStem != "" {
			a := dir
			for i := 1; i < levels; i++ {
				a = path.Dir(a)
			}
			anchors = append(anchors, a)
		}
		aParent := dir
		for i := 0; i < levels; i++ {
			aParent = path.Dir(aParent)
		}
		anchors = append(anchors, aParent)
		for _, anchor := range anchors {
			for k := len(parts); k >= 1; k-- {
				sub := path.Join(parts[:k]...)
				appendModPaths(anchor, sub)
			}
		}

	case strings.Contains(spec, "::"):
		// Cargo workspace cross-crate import: e.g. `use shared_core::models::Order;` -> `crates/shared_core/src/...` or `crates/shared-core/src/...`
		parts := strings.Split(spec, "::")
		crateName := parts[0]
		subParts := parts[1:]
		crateNames := []string{crateName}
		if hyph := strings.ReplaceAll(crateName, "_", "-"); hyph != crateName {
			crateNames = append(crateNames, hyph)
		}
		for _, rootPrefix := range []string{"crates", "packages", "libs", "services"} {
			for _, cn := range crateNames {
				srcDir := path.Join(rootPrefix, cn, "src")
				for k := len(subParts); k >= 1; k-- {
					appendModPaths(srcDir, path.Join(subParts[:k]...))
				}
				candidates = append(candidates, path.Join(srcDir, "lib.rs"))
			}
		}
	}

	for _, c := range candidates {
		c = strings.TrimPrefix(path.Clean(c), "./")
		if c == "" || c == fromRel || strings.HasPrefix(c, "..") {
			continue
		}
		if _, ok := fileSet[c]; ok {
			return c
		}
	}
	return ""
}

func resolveDocLink(fromRel, link string, fileSet map[string]*parsedFile) string {
	cleanLink := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(link)), "./")
	if cleanLink == "" {
		return ""
	}
	relCandidate := strings.TrimPrefix(path.Clean(path.Join(path.Dir(fromRel), cleanLink)), "./")
	if _, ok := fileSet[relCandidate]; ok {
		return relCandidate
	}
	rootCandidate := strings.TrimPrefix(path.Clean(cleanLink), "./")
	if _, ok := fileSet[rootCandidate]; ok {
		return rootCandidate
	}
	return ""
}

func resolveCodeMention(fromRel, mention string, fileSet map[string]*parsedFile, basenameIndex map[string][]string) string {
	m := strings.TrimPrefix(filepath.ToSlash(strings.TrimSpace(mention)), "./")
	if m == "" {
		return ""
	}
	if _, ok := fileSet[m]; ok {
		return m
	}
	relCandidate := strings.TrimPrefix(path.Clean(path.Join(path.Dir(fromRel), m)), "./")
	if _, ok := fileSet[relCandidate]; ok {
		return relCandidate
	}
	if !strings.Contains(m, "/") {
		if matches := basenameIndex[m]; len(matches) == 1 {
			return matches[0]
		}
	}
	return ""
}
