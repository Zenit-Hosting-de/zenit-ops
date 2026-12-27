package codegraph

import (
	"bytes"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"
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
