package codegraph

import (
	"bufio"
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"gopkg.in/yaml.v3"
)

const (
	maxScanFiles    = 2500
	maxFileBytes    = 512 * 1024 // 512 KB
	binarySniffSize = 8192
	maxSymbolsFile  = 30
)

var defaultSkipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"vendor":       true,
	".angular":     true,
	".zenit-graph": true,
	".claude":      true,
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
	Method  string
	Path    string
	Handler string
	Line    int
}

type parsedFile struct {
	RelPath     string
	Language    string
	Kind        string // file, doc, schema
	Subsystem   string
	PackageName string
	PackageDir  string
	Symbols     []string
	Imports     []string // raw import paths or module specs
	Routes      []parsedRoute
	APIURLs     []string // e.g. /api/workspaces
	DocLinks    []string // explicit markdown links
	Mentions    []string // inferred path/table mentions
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
	for _, name := range []string{".agentsignore", ".zenitignore"} {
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

func readGoModulePath(rootPath string) string {
	raw, err := os.ReadFile(filepath.Join(rootPath, "go.mod"))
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

func scanRepository(rootPath string) ([]*parsedFile, string, error) {
	info, err := os.Stat(rootPath)
	if err != nil {
		return nil, "", err
	}
	if !info.IsDir() {
		return nil, "", fs.ErrInvalid
	}

	ignores := loadIgnoreMatcher(rootPath)
	goModule := readGoModulePath(rootPath)

	var files []*parsedFile
	walkErr := filepath.WalkDir(rootPath, func(fullPath string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if fullPath == rootPath {
			return nil
		}
		rel, err := filepath.Rel(rootPath, fullPath)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)
		name := d.Name()
		lowerName := strings.ToLower(name)

		// Strictly protect .claude/ and CLAUDE.md
		if config.IsProtectedClaudePath(relSlash) || config.IsProtectedClaudePath(name) {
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

		if len(files) >= maxScanFiles {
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

		fi, err := d.Info()
		if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxFileBytes {
			return nil
		}

		raw, err := os.ReadFile(fullPath)
		if err != nil {
			return nil
		}
		if isLikelyBinary(raw) {
			return nil
		}

		pf := parseSourceFile(fullPath, relSlash, lang, kind, raw)
		if pf != nil {
			files = append(files, pf)
		}
		return nil
	})
	if walkErr != nil && walkErr != fs.SkipAll {
		return nil, goModule, walkErr
	}

	sort.Slice(files, func(i, j int) bool {
		return files[i].RelPath < files[j].RelPath
	})
	return files, goModule, nil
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

func isLikelyBinary(data []byte) bool {
	if len(data) == 0 {
		return false
	}
	sample := data
	if len(sample) > binarySniffSize {
		sample = sample[:binarySniffSize]
	}
	if bytes.IndexByte(sample, 0) >= 0 {
		return true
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
		}
	}

	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.GenDecl:
			if d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.Name == nil {
					continue
				}
				if ast.IsExported(ts.Name.Name) {
					pf.Symbols = append(pf.Symbols, ts.Name.Name)
				}
			}
		case *ast.FuncDecl:
			if d.Name == nil {
				continue
			}
			if !ast.IsExported(d.Name.Name) && d.Name.Name != "main" {
				continue
			}
			if d.Recv != nil && len(d.Recv.List) > 0 {
				recvName := extractReceiverTypeName(d.Recv.List[0].Type)
				if recvName != "" {
					pf.Symbols = append(pf.Symbols, recvName+"."+d.Name.Name)
					continue
				}
			}
			pf.Symbols = append(pf.Symbols, d.Name.Name)
		}
	}

	ast.Inspect(file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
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
			handler = exprShortName(call.Args[1])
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
	reTSImportFrom   = regexp.MustCompile(`(?m)^\s*(?:import|export)\s+(?:type\s+)?(?:[\s\S]*?\s+from\s+)?['"]([^'"]+)['"]`)
	reTSRequire      = regexp.MustCompile(`(?:require|import)\(\s*['"]([^'"]+)['"]\s*\)`)
	reTSExportDecl   = regexp.MustCompile(`(?m)^\s*export\s+(?:default\s+)?(?:declare\s+)?(?:abstract\s+)?(?:async\s+)?(?:class|interface|type|enum|function|const|let)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	reTSNgDecorator  = regexp.MustCompile(`@(Component|Injectable|Directive|Pipe|NgModule)\s*\(`)
	reTSClassAfterNg = regexp.MustCompile(`(?s)@(?:Component|Injectable|Directive|Pipe|NgModule)\s*\(.*?\bclass\s+([A-Za-z_$][A-Za-z0-9_$]*)`)
	reTSNgRoute      = regexp.MustCompile(`path\s*:\s*['"]([^'"]+)['"]`)
	reTSAPIURL       = regexp.MustCompile("['\"`](/api/[A-Za-z0-9_./:${}-]+)['\"`]")
)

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

	// Extract Angular routes only from files that look like route definitions
	lowerPath := strings.ToLower(pf.RelPath)
	if strings.Contains(lowerPath, "route") || strings.Contains(text, "Routes") || strings.Contains(text, "loadComponent") || strings.Contains(text, "loadChildren") {
		lines := strings.Split(text, "\n")
		for idx, line := range lines {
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
						Line:   idx + 1,
					})
				}
			}
		}
	}

	for _, m := range reTSAPIURL.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			pf.APIURLs = append(pf.APIURLs, normalizeAPIPath(m[1]))
		}
	}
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
	rePyImport     = regexp.MustCompile(`(?m)^\s*import\s+([A-Za-z0-9_.,\s]+)`)
	rePyFromImport = regexp.MustCompile(`(?m)^\s*from\s+(\.+[A-Za-z0-9_.]*|[A-Za-z0-9_.]+)\s+import\s+`)
	rePyDef        = regexp.MustCompile(`(?m)^(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)`)
	rePyClass      = regexp.MustCompile(`(?m)^class\s+([A-Za-z_][A-Za-z0-9_]*)`)
	rePyRoute      = regexp.MustCompile(`@(?:app|router|bp)\.(get|post|put|delete|patch|route)\(\s*['"]([^'"]+)['"]`)
)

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
	for _, m := range rePyFromImport.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			pf.Imports = append(pf.Imports, strings.TrimSpace(m[1]))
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
	for idx, line := range lines {
		for _, m := range rePyRoute.FindAllStringSubmatch(line, -1) {
			if len(m) > 2 && strings.HasPrefix(m[2], "/") {
				method := strings.ToUpper(m[1])
				if method == "ROUTE" {
					method = ""
				}
				pf.Routes = append(pf.Routes, parsedRoute{
					Method: method,
					Path:   m[2],
					Line:   idx + 1,
				})
			}
		}
	}
}

// --- Rust Parser ---

var (
	reRsMod  = regexp.MustCompile(`(?m)^\s*(?:pub(?:\([^)]*\))?\s+)?mod\s+([A-Za-z_][A-Za-z0-9_]*)\s*;`)
	reRsUse  = regexp.MustCompile(`(?m)^\s*(?:pub(?:\([^)]*\))?\s+)?use\s+((?:crate|super|self)::[A-Za-z0-9_:]+)`)
	reRsDecl = regexp.MustCompile(`(?m)^\s*pub(?:\([^)]*\))?\s+(?:async\s+)?(?:unsafe\s+)?(?:fn|struct|enum|trait|type)\s+([A-Za-z_][A-Za-z0-9_]*)`)
)

func parseRustFile(raw []byte, pf *parsedFile) {
	text := string(raw)
	for _, m := range reRsMod.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			pf.Imports = append(pf.Imports, "mod:"+m[1])
		}
	}
	for _, m := range reRsUse.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			pf.Imports = append(pf.Imports, m[1])
		}
	}
	for _, m := range reRsDecl.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			pf.Symbols = append(pf.Symbols, m[1])
		}
	}
}

// --- SQL Parser ---

var (
	reSQLCreate = regexp.MustCompile(`(?i)\bCREATE\s+(?:OR\s+REPLACE\s+)?(?:TEMP(?:ORARY)?\s+)?(?:TABLE|VIEW|MATERIALIZED\s+VIEW|FUNCTION|TRIGGER)\s+(?:IF\s+NOT\s+EXISTS\s+)?([A-Za-z0-9_."` + "`" + `]+)`)
	reSQLRef    = regexp.MustCompile(`(?i)\bREFERENCES\s+([A-Za-z0-9_."` + "`" + `]+)`)
)

func parseSQLFile(raw []byte, pf *parsedFile) {
	text := string(raw)
	for _, m := range reSQLCreate.FindAllStringSubmatch(text, -1) {
		if len(m) > 1 {
			name := strings.Trim(m[1], "\"`")
			pf.Symbols = append(pf.Symbols, name)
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
		keys := sortedMapKeys(paths)
		for _, p := range keys {
			if !strings.HasPrefix(p, "/") {
				continue
			}
			if methodsMap, ok := paths[p].(map[string]any); ok {
				mKeys := sortedMapKeys(methodsMap)
				added := false
				for _, m := range mKeys {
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
			pf.Symbols = append(pf.Symbols, sortedMapKeys(schemas)...)
		}
	}
	if defs, ok := doc["$defs"].(map[string]any); ok {
		pf.Symbols = append(pf.Symbols, sortedMapKeys(defs)...)
	}
	if defs, ok := doc["definitions"].(map[string]any); ok {
		pf.Symbols = append(pf.Symbols, sortedMapKeys(defs)...)
	}
	if props, ok := doc["properties"].(map[string]any); ok && len(pf.Symbols) == 0 {
		pf.Symbols = append(pf.Symbols, sortedMapKeys(props)...)
	}
	if title, ok := doc["title"].(string); ok && strings.TrimSpace(title) != "" {
		pf.Symbols = append([]string{strings.TrimSpace(title)}, pf.Symbols...)
	}
	return true
}

func sortedMapKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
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
