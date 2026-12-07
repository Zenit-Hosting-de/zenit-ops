package apistudio

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	maxDiscoverFileBytes = 512 * 1024 // 512 KiB
	maxSmallFileBytes    = 1 << 20
)

var skipDirNames = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"vendor":       true,
	".zenit-graph": true,
	".claude":      true,
	".angular":     true,
	".next":        true,
	"__pycache__":  true,
	".venv":        true,
	"venv":         true,
	"target":       true,
	"build":        true,
}

var (
	// Go net/http: HandleFunc("GET /api/...", handler) or Handle("/api/...", handler)
	reGoNetHTTP = regexp.MustCompile(`\b(?:HandleFunc|Handle)\s*\(\s*["` + "`" + `]([^"` + "`" + `]+)["` + "`" + `]\s*(?:,\s*([^,\)\n]+))?`)

	// Go Gin / Echo / Fiber group assignment: v1 := r.Group("/api/v1")
	reGoGroupAssign = regexp.MustCompile(`\b([A-Za-z0-9_]+)\s*:?=\s*([A-Za-z0-9_]+)\.Group\s*\(\s*["` + "`" + `]([^"` + "`" + `]+)["` + "`" + `]`)

	// Go Chi scoped route block: r.Route("/api", func(r chi.Router) { ... })
	reGoChiRoute = regexp.MustCompile(`([A-Za-z0-9_]+)\.Route\s*\(\s*["` + "`" + `]([^"` + "`" + `]+)["` + "`" + `]\s*,\s*func\s*\(\s*([A-Za-z0-9_]+)`)

	// Go Gin / Echo / Chi / Fiber: .GET("/...", handler), .Post("/...", handler), .Any("/...", handler)
	reGoRouter = regexp.MustCompile(`([A-Za-z0-9_]+)\.(GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS|Any|Get|Post|Put|Patch|Delete|Head|Options)\s*\(\s*["` + "`" + `](/[^"` + "`" + `]*)?["` + "`" + `]\s*(?:,\s*([^,\)\n]+))?`)

	// Go Gin/Echo .Handle("GET", "/...", handler)
	reGoRouterHandle = regexp.MustCompile(`([A-Za-z0-9_]+)\.Handle\s*\(\s*["` + "`" + `](GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)["` + "`" + `]\s*,\s*["` + "`" + `](/[^"` + "`" + `]*)["` + "`" + `]\s*(?:,\s*([^,\)\n]+))?`)

	// Node Express / Fastify router mount: app.use('/api', router) or app.use('/api', mw, router)
	reJSExpressUse = regexp.MustCompile(`(?:\bthis\.)?([A-Za-z0-9_$]+)\.use\s*\(\s*['"` + "`" + `](/[^'"` + "`" + `]*)['"` + "`" + `]\s*,\s*(?:[^,\)\n]+,\s*)*([A-Za-z0-9_$]+)\s*\)`)

	// Node Express / Fastify: app.get('/...', handler) or router.post("/...", ...)
	reJSExpress = regexp.MustCompile(`(?:\bthis\.)?([A-Za-z0-9_$]+)\.(get|post|put|patch|delete|head|options|all)\s*\(\s*['"` + "`" + `](/[^'"` + "`" + `]*)['"` + "`" + `]\s*,\s*([^,\)\n]+)`)

	// NestJS class-level @Controller('prefix')
	reNestController = regexp.MustCompile(`@Controller\s*\(\s*(?:['"` + "`" + `]([^'"` + "`" + `]*)['"` + "`" + `])?\s*\)`)

	// NestJS method decorators: @Get('...'), @Post("..."), @Put(), @Patch('...'), @Delete('...')
	reNestRoute = regexp.MustCompile(`@(Get|Post|Put|Patch|Delete|Head|Options|All)\s*\(\s*(?:['"` + "`" + `]([^'"` + "`" + `]*)['"` + "`" + `])?\s*\)`)

	// NestJS method declaration on following line: async getUsers( / getUsers(
	reTSMethod = regexp.MustCompile(`^\s*(?:public|private|protected)?\s*(?:async\s+)?([A-Za-z_$][A-Za-z0-9_$]*)\s*\(`)

	// Python FastAPI APIRouter(prefix="/...") and Flask Blueprint(..., url_prefix="/...")
	rePyRouterPrefix  = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(?:[A-Za-z0-9_.]+\.)?(?:APIRouter|Blueprint)\s*\([^)]*(?:prefix|url_prefix)\s*=\s*['"]([^'"]+)['"]`)
	rePyIncludeRouter = regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_]*\.(?:include_router|register_blueprint)\s*\(\s*([A-Za-z_][A-Za-z0-9_]*)[^)]*(?:prefix|url_prefix)\s*=\s*['"]([^'"]+)['"]`)

	// Python FastAPI / Flask direct method decorator: @app.get("/...") or @router.post('/...')
	rePyMethodDecorator = regexp.MustCompile(`^\s*@([A-Za-z0-9_.]+)\.(get|post|put|patch|delete|head|options)\s*\(\s*['"]([^'"]*)['"]`)

	// Python Flask @app.route("/...", methods=["GET", "POST"])
	rePyFlaskRoute = regexp.MustCompile(`^\s*@([A-Za-z0-9_.]+)\.route\s*\(\s*['"]([^'"]*)['"]([^)]*)\)`)

	// Python methods=[...] extractor inside @app.route(...)
	rePyMethodsList = regexp.MustCompile(`methods\s*=\s*[\[\(]([^\]\)]+)[\]\)]`)

	// Python def handler_name(
	rePyDef = regexp.MustCompile(`^\s*(?:async\s+)?def\s+([A-Za-z_][A-Za-z0-9_]*)\s*\(`)

	// Quoted string helper for methods list
	reQuotedMethod = regexp.MustCompile(`['"]([A-Za-z]+)['"]`)
)

var excludedGoReceivers = map[string]bool{
	"header":   true,
	"headers":  true,
	"query":    true,
	"form":     true,
	"values":   true,
	"http":     true,
	"client":   true,
	"os":       true,
	"env":      true,
	"cache":    true,
	"store":    true,
	"config":   true,
	"metadata": true,
}

var excludedJSReceivers = map[string]bool{
	"http":           true,
	"https":          true,
	"axios":          true,
	"fetch":          true,
	"got":            true,
	"ky":             true,
	"superagent":     true,
	"client":         true,
	"apiclient":      true,
	"httpclient":     true,
	"request":        true,
	"formdata":       true,
	"searchparams":   true,
	"headers":        true,
	"map":            true,
	"cache":          true,
	"store":          true,
	"localstorage":   true,
	"sessionstorage": true,
}

var openAPIMethods = map[string]bool{
	"get":     true,
	"post":    true,
	"put":     true,
	"patch":   true,
	"delete":  true,
	"head":    true,
	"options": true,
}

type scanRoot struct {
	absPath   string
	layerName string
}

type routeDedupKey struct {
	method string
	path   string
	file   string
	line   int
}

// DiscoverRoutes statically scans ws.Path and deduplicated ws.Layers to extract HTTP routes
// across Go net/http, Gin, Echo, Chi, Fiber, Express, Fastify, NestJS, FastAPI, Flask, and OpenAPI/Swagger specs.
func DiscoverRoutes(ws config.Workspace) []DiscoveredRoute {
	roots := collectScanRoots(ws)
	if len(roots) == 0 {
		return []DiscoveredRoute{}
	}

	rootPathSet := make(map[string]bool, len(roots))
	for _, r := range roots {
		rootPathSet[r.absPath] = true
	}

	seen := make(map[routeDedupKey]bool)
	routes := make([]DiscoveredRoute, 0)

	addRoute := func(rt DiscoveredRoute) {
		rt.Method = normalizeDiscoveredMethod(rt.Method)
		rt.Path = strings.TrimSpace(rt.Path)
		if rt.Path == "" {
			return
		}
		if !strings.HasPrefix(rt.Path, "/") {
			rt.Path = "/" + rt.Path
		}
		key := routeDedupKey{
			method: rt.Method,
			path:   rt.Path,
			file:   rt.File,
			line:   rt.Line,
		}
		if seen[key] {
			return
		}
		seen[key] = true
		rt.ID = deterministicRouteID(rt.Method, rt.Path, rt.File, rt.Line)
		routes = append(routes, rt)
	}

	for _, root := range roots {
		_ = filepath.WalkDir(root.absPath, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			name := d.Name()
			if d.IsDir() {
				if path != root.absPath {
					if skipDirNames[name] {
						return filepath.SkipDir
					}
					// If another dedicated layer root covers this subdirectory, skip it from the parent scan.
					if rootPathSet[filepath.Clean(path)] {
						return filepath.SkipDir
					}
				}
				return nil
			}

			if shouldSkipFile(name) {
				return nil
			}
			if !isScannableFile(name) {
				return nil
			}

			info, statErr := d.Info()
			if statErr != nil || !info.Mode().IsRegular() || info.Size() > maxDiscoverFileBytes {
				return nil
			}

			raw, readErr := os.ReadFile(path)
			if readErr != nil || len(raw) == 0 {
				return nil
			}

			rel, relErr := filepath.Rel(root.absPath, path)
			if relErr != nil {
				rel = path
			}
			rel = filepath.ToSlash(rel)

			for _, found := range extractRoutesFromFile(rel, name, raw, root.layerName) {
				addRoute(found)
			}
			return nil
		})
	}

	sort.Slice(routes, func(i, j int) bool {
		if routes[i].Path != routes[j].Path {
			return routes[i].Path < routes[j].Path
		}
		if routes[i].Method != routes[j].Method {
			return routes[i].Method < routes[j].Method
		}
		if routes[i].File != routes[j].File {
			return routes[i].File < routes[j].File
		}
		return routes[i].Line < routes[j].Line
	})

	return routes
}

// InferBaseURL guesses the most likely local base URL for a workspace based on project markers.
func InferBaseURL(ws config.Workspace) string {
	wsNameLower := strings.ToLower(strings.TrimSpace(ws.Name))
	baseNameLower := strings.ToLower(filepath.Base(strings.TrimSpace(ws.Path)))
	if strings.Contains(wsNameLower, "zenit-ops") || baseNameLower == "zenit-ops" {
		return "http://127.0.0.1:3333"
	}

	roots := collectScanRoots(ws)
	hasGo := false
	hasNode := false
	hasPython := false

	for _, r := range roots {
		if data, err := readSmallRegularFile(filepath.Join(r.absPath, "go.mod")); err == nil {
			if strings.Contains(strings.ToLower(string(data)), "zenit-ops") {
				return "http://127.0.0.1:3333"
			}
			hasGo = true
		}
		if fileExists(filepath.Join(r.absPath, "package.json")) {
			hasNode = true
		}
		if fileExists(filepath.Join(r.absPath, "pyproject.toml")) ||
			fileExists(filepath.Join(r.absPath, "requirements.txt")) ||
			fileExists(filepath.Join(r.absPath, "Pipfile")) ||
			fileExists(filepath.Join(r.absPath, "setup.py")) ||
			fileExists(filepath.Join(r.absPath, "main.py")) ||
			fileExists(filepath.Join(r.absPath, "app.py")) {
			hasPython = true
		}
	}

	switch {
	case hasGo:
		return "http://127.0.0.1:8080"
	case hasNode:
		return "http://127.0.0.1:3000"
	case hasPython:
		return "http://127.0.0.1:8000"
	default:
		return "http://127.0.0.1:8080"
	}
}

func collectScanRoots(ws config.Workspace) []scanRoot {
	seen := make(map[string]bool)
	roots := make([]scanRoot, 0, 1+len(ws.Layers))

	addRoot := func(rawPath, layerName string) {
		p := strings.TrimSpace(rawPath)
		if p == "" {
			return
		}
		abs, err := filepath.Abs(p)
		if err != nil {
			return
		}
		abs = filepath.Clean(abs)
		if seen[abs] {
			return
		}
		info, err := os.Stat(abs)
		if err != nil || !info.IsDir() {
			return
		}
		seen[abs] = true
		roots = append(roots, scanRoot{absPath: abs, layerName: layerName})
	}

	// Scan configured layers first so solution workspaces sharing ws.Path preserve LayerName.
	for _, layer := range ws.Layers {
		lp := strings.TrimSpace(layer.Path)
		if lp == "" {
			continue
		}
		name := strings.TrimSpace(layer.Name)
		if name == "" {
			name = strings.TrimSpace(layer.ID)
		}
		resolved := config.ResolveLayerPath(ws.Path, lp, layer.Role)
		addRoot(resolved, name)
	}
	addRoot(ws.Path, "")
	return roots
}

func shouldSkipFile(name string) bool {
	if name == "CLAUDE.md" {
		return true
	}
	lower := strings.ToLower(name)
	if strings.HasSuffix(lower, "_test.go") ||
		strings.HasSuffix(lower, ".spec.ts") ||
		strings.HasSuffix(lower, ".spec.js") ||
		strings.HasSuffix(lower, ".test.ts") ||
		strings.HasSuffix(lower, ".test.js") ||
		strings.HasSuffix(lower, "_test.py") ||
		(strings.HasPrefix(lower, "test_") && strings.HasSuffix(lower, ".py")) {
		return true
	}
	return false
}

func isScannableFile(name string) bool {
	if isOpenAPIFilename(name) {
		return true
	}
	ext := strings.ToLower(filepath.Ext(name))
	switch ext {
	case ".go", ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs", ".py":
		return true
	default:
		return false
	}
}

func isOpenAPIFilename(name string) bool {
	lower := strings.ToLower(name)
	ext := filepath.Ext(lower)
	if ext != ".yaml" && ext != ".yml" && ext != ".json" {
		return false
	}
	return strings.Contains(lower, "openapi") || strings.Contains(lower, "swagger")
}

func extractRoutesFromFile(relPath, fileName string, raw []byte, layerName string) []DiscoveredRoute {
	if isOpenAPIFilename(fileName) {
		return extractOpenAPIRoutes(relPath, fileName, raw, layerName)
	}

	ext := strings.ToLower(filepath.Ext(fileName))
	content := string(raw)
	switch ext {
	case ".go":
		return extractGoRoutes(relPath, content, layerName)
	case ".js", ".jsx", ".ts", ".tsx", ".mjs", ".cjs":
		return extractJSTSRoutes(relPath, content, layerName)
	case ".py":
		return extractPythonRoutes(relPath, content, layerName)
	default:
		return nil
	}
}

type chiRouteScope struct {
	paramName  string
	fullPrefix string
	braceDepth int
}

func countCodeBraces(line string) (opens, closes int) {
	inSingle := false
	inDouble := false
	inBacktick := false
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if !inSingle && !inDouble && !inBacktick && ch == '/' && i+1 < len(line) && line[i+1] == '/' {
			break
		}
		if escaped {
			escaped = false
			continue
		}
		if (inSingle || inDouble) && ch == '\\' {
			escaped = true
			continue
		}
		switch ch {
		case '`':
			if !inSingle && !inDouble {
				inBacktick = !inBacktick
			}
		case '"':
			if !inSingle && !inBacktick {
				inDouble = !inDouble
			}
		case '\'':
			if !inDouble && !inBacktick {
				inSingle = !inSingle
			}
		case '{':
			if !inSingle && !inDouble && !inBacktick {
				opens++
			}
		case '}':
			if !inSingle && !inDouble && !inBacktick {
				closes++
			}
		}
	}
	return opens, closes
}

func extractGoRoutes(relPath, content, layerName string) []DiscoveredRoute {
	out := make([]DiscoveredRoute, 0)
	lines := strings.Split(content, "\n")

	goFramework := detectGoRouterFramework(content)
	groupPrefixes := make(map[string]string)
	var chiScopes []chiRouteScope
	braceDepth := 0

	lookupGoPrefix := func(varName string) string {
		// Check innermost matching chi.Route scope first.
		for i := len(chiScopes) - 1; i >= 0; i-- {
			if chiScopes[i].paramName == varName {
				return chiScopes[i].fullPrefix
			}
		}
		return groupPrefixes[varName]
	}

	for idx, line := range lines {
		if len(line) > 4096 {
			continue
		}
		lineNum := idx + 1
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") {
			continue
		}

		opens, closes := countCodeBraces(line)

		// Track Gin / Echo / Fiber group declarations: api := r.Group("/api/v1")
		if strings.Contains(line, ".Group(") {
			if gm := reGoGroupAssign.FindStringSubmatch(line); len(gm) >= 4 {
				newVar := gm[1]
				parentVar := gm[2]
				seg := strings.TrimSpace(gm[3])
				parentPrefix := lookupGoPrefix(parentVar)
				groupPrefixes[newVar] = joinRoutePaths(parentPrefix, seg)
			}
		}

		// Track Chi scoped blocks: r.Route("/api", func(r chi.Router) {
		pushedChi := false
		if strings.Contains(line, ".Route(") {
			if cm := reGoChiRoute.FindStringSubmatch(line); len(cm) >= 4 {
				parentVar := cm[1]
				seg := strings.TrimSpace(cm[2])
				innerVar := cm[3]
				parentPrefix := lookupGoPrefix(parentVar)
				targetDepth := braceDepth + opens
				if opens == 0 {
					targetDepth = braceDepth + 1
				}
				chiScopes = append(chiScopes, chiRouteScope{
					paramName:  innerVar,
					fullPrefix: joinRoutePaths(parentPrefix, seg),
					braceDepth: targetDepth,
				})
				pushedChi = true
			}
		}

		// 1. net/http HandleFunc / Handle
		if strings.Contains(line, "Handle") {
			if m := reGoNetHTTP.FindStringSubmatch(line); len(m) >= 2 {
				pattern := strings.TrimSpace(m[1])
				handler := ""
				if len(m) >= 3 {
					handler = cleanHandlerName(m[2])
				}
				method, routePath, ok := parseGoNetHTTPPattern(pattern)
				if ok {
					out = append(out, DiscoveredRoute{
						Method:    method,
						Path:      routePath,
						Framework: "go-net-http",
						Handler:   handler,
						File:      relPath,
						Line:      lineNum,
						LayerName: layerName,
					})
					goto updateBraces
				}
			}

			// 2. Gin/Echo .Handle("GET", "/...", handler)
			if m := reGoRouterHandle.FindStringSubmatch(line); len(m) >= 4 {
				recvRaw := m[1]
				recv := strings.ToLower(recvRaw)
				if !excludedGoReceivers[recv] {
					fw := goFramework
					if fw == "" {
						fw = "gin"
					}
					handler := ""
					if len(m) >= 5 {
						handler = cleanHandlerName(m[4])
					}
					fullPath := m[3]
					if pfx := lookupGoPrefix(recvRaw); pfx != "" {
						fullPath = joinRoutePaths(pfx, fullPath)
					}
					out = append(out, DiscoveredRoute{
						Method:    strings.ToUpper(m[2]),
						Path:      fullPath,
						Framework: fw,
						Handler:   handler,
						File:      relPath,
						Line:      lineNum,
						LayerName: layerName,
					})
					goto updateBraces
				}
			}
		}

		// 3. Gin / Echo / Chi / Fiber: .GET("/...", ...), .Post("/...", ...)
		if !pushedChi && strings.Contains(line, ".") && (strings.Contains(line, "/") || len(groupPrefixes) > 0 || len(chiScopes) > 0) {
			if m := reGoRouter.FindStringSubmatch(line); len(m) >= 4 {
				recvRaw := m[1]
				recv := strings.ToLower(recvRaw)
				if excludedGoReceivers[recv] {
					goto updateBraces
				}
				methodToken := m[2]
				routePath := m[3]
				pfx := lookupGoPrefix(recvRaw)
				if routePath == "" && pfx == "" {
					goto updateBraces
				}
				fullPath := routePath
				if pfx != "" {
					fullPath = joinRoutePaths(pfx, routePath)
				}
				handler := ""
				if len(m) >= 5 {
					handler = cleanHandlerName(m[4])
				}
				fw := goFramework
				if fw == "" {
					if methodToken == strings.ToUpper(methodToken) {
						fw = "gin"
					} else {
						fw = "chi"
					}
				}
				out = append(out, DiscoveredRoute{
					Method:    normalizeDiscoveredMethod(methodToken),
					Path:      fullPath,
					Framework: fw,
					Handler:   handler,
					File:      relPath,
					Line:      lineNum,
					LayerName: layerName,
				})
			}
		}

	updateBraces:
		braceDepth += opens - closes
		if braceDepth < 0 {
			braceDepth = 0
		}
		for len(chiScopes) > 0 && braceDepth < chiScopes[len(chiScopes)-1].braceDepth {
			chiScopes = chiScopes[:len(chiScopes)-1]
		}
	}

	return out
}

func detectGoRouterFramework(content string) string {
	switch {
	case strings.Contains(content, "github.com/gin-gonic/gin"):
		return "gin"
	case strings.Contains(content, "github.com/labstack/echo"):
		return "echo"
	case strings.Contains(content, "github.com/go-chi/chi"):
		return "chi"
	case strings.Contains(content, "github.com/gofiber/fiber"):
		return "fiber"
	default:
		return ""
	}
}

func parseGoNetHTTPPattern(pattern string) (method string, routePath string, ok bool) {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return "", "", false
	}
	parts := strings.Fields(pattern)
	if len(parts) >= 2 && isValidHTTPMethod(strings.ToUpper(parts[0])) {
		p := parts[1]
		if !strings.HasPrefix(p, "/") {
			return "", "", false
		}
		return strings.ToUpper(parts[0]), p, true
	}
	if strings.HasPrefix(pattern, "/") {
		return "ANY", pattern, true
	}
	return "", "", false
}

func extractJSTSRoutes(relPath, content, layerName string) []DiscoveredRoute {
	out := make([]DiscoveredRoute, 0)
	lines := strings.Split(content, "\n")

	isFastify := strings.Contains(content, "fastify")
	controllerPrefix := ""

	// Pre-pass: collect Express router mounts like app.use('/api', usersRouter) or apiRouter.use('/v1', subRouter).
	type mountEdge struct {
		parent string
		prefix string
		child  string
	}
	var mountEdges []mountEdge
	for _, line := range lines {
		if len(line) > 4096 || !strings.Contains(line, ".use(") {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") {
			continue
		}
		if um := reJSExpressUse.FindStringSubmatch(line); len(um) >= 4 {
			mountEdges = append(mountEdges, mountEdge{
				parent: um[1],
				prefix: strings.TrimSpace(um[2]),
				child:  um[3],
			})
		}
	}
	mountPrefixes := make(map[string]string, len(mountEdges))
	for pass := 0; pass < 3 && len(mountEdges) > 0; pass++ {
		for _, e := range mountEdges {
			parentPfx := mountPrefixes[e.parent]
			mountPrefixes[e.child] = joinRoutePaths(parentPfx, e.prefix)
		}
	}

	for idx, line := range lines {
		if len(line) > 4096 {
			continue
		}
		lineNum := idx + 1
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") {
			continue
		}

		// NestJS @Controller('prefix') and method decorators
		if strings.Contains(line, "@") {
			if strings.Contains(line, "@Controller") {
				if cm := reNestController.FindStringSubmatch(line); len(cm) >= 2 {
					controllerPrefix = strings.TrimSpace(cm[1])
				}
			}
			if nm := reNestRoute.FindStringSubmatch(line); len(nm) >= 2 {
				method := normalizeDiscoveredMethod(nm[1])
				subPath := ""
				if len(nm) >= 3 {
					subPath = strings.TrimSpace(nm[2])
				}
				fullPath := joinRoutePaths(controllerPrefix, subPath)
				handler := findNextTSMethodName(lines, idx+1)
				out = append(out, DiscoveredRoute{
					Method:    method,
					Path:      fullPath,
					Framework: "nestjs",
					Handler:   handler,
					File:      relPath,
					Line:      lineNum,
					LayerName: layerName,
				})
				continue
			}
		}

		// Express / Fastify: app.get('/...', handler)
		if strings.Contains(line, ".") && strings.Contains(line, "/") {
			if em := reJSExpress.FindStringSubmatch(line); len(em) >= 5 {
				recvRaw := em[1]
				recv := strings.ToLower(recvRaw)
				if excludedJSReceivers[recv] {
					continue
				}
				// Guard against Angular/client calls like this.http.get<T>(...)
				if strings.Contains(line, "this.http.") {
					continue
				}
				fw := "express"
				if isFastify || recv == "fastify" {
					fw = "fastify"
				}
				routePath := em[3]
				if pfx := mountPrefixes[recvRaw]; pfx != "" {
					routePath = joinRoutePaths(pfx, routePath)
				}
				out = append(out, DiscoveredRoute{
					Method:    normalizeDiscoveredMethod(em[2]),
					Path:      routePath,
					Framework: fw,
					Handler:   cleanHandlerName(em[4]),
					File:      relPath,
					Line:      lineNum,
					LayerName: layerName,
				})
			}
		}
	}

	return out
}

func extractPythonRoutes(relPath, content, layerName string) []DiscoveredRoute {
	out := make([]DiscoveredRoute, 0)
	lines := strings.Split(content, "\n")

	lowerContent := strings.ToLower(content)
	defaultPyFramework := "fastapi"
	if strings.Contains(lowerContent, "flask") && !strings.Contains(lowerContent, "fastapi") {
		defaultPyFramework = "flask"
	}

	// Pre-pass: collect FastAPI APIRouter(prefix=...) / Flask Blueprint(url_prefix=...) and include_router(..., prefix=...).
	routerPrefixes := make(map[string]string)
	for _, line := range lines {
		if len(line) > 4096 {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if rm := rePyRouterPrefix.FindStringSubmatch(line); len(rm) >= 3 {
			routerPrefixes[rm[1]] = strings.TrimSpace(rm[2])
		}
	}
	for _, line := range lines {
		if len(line) > 4096 {
			continue
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if im := rePyIncludeRouter.FindStringSubmatch(line); len(im) >= 3 {
			routerVar := im[1]
			incPrefix := strings.TrimSpace(im[2])
			if existing := routerPrefixes[routerVar]; existing != "" {
				routerPrefixes[routerVar] = joinRoutePaths(incPrefix, existing)
			} else {
				routerPrefixes[routerVar] = incPrefix
			}
		}
	}

	for idx, line := range lines {
		if len(line) > 4096 {
			continue
		}
		lineNum := idx + 1
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "@") {
			continue
		}

		// @app.get("/...") / @router.post("/...")
		if m := rePyMethodDecorator.FindStringSubmatch(line); len(m) >= 4 {
			recv := strings.TrimSpace(m[1])
			routePath := strings.TrimSpace(m[3])
			pfx := routerPrefixes[recv]
			if !strings.HasPrefix(routePath, "/") && pfx == "" {
				continue
			}
			fullPath := routePath
			if pfx != "" {
				fullPath = joinRoutePaths(pfx, routePath)
			}
			handler := findNextPyDefName(lines, idx+1)
			out = append(out, DiscoveredRoute{
				Method:    normalizeDiscoveredMethod(m[2]),
				Path:      fullPath,
				Framework: defaultPyFramework,
				Handler:   handler,
				File:      relPath,
				Line:      lineNum,
				LayerName: layerName,
			})
			continue
		}

		// @app.route("/...", methods=["GET", "POST"])
		if m := rePyFlaskRoute.FindStringSubmatch(line); len(m) >= 4 {
			recv := strings.TrimSpace(m[1])
			routePath := strings.TrimSpace(m[2])
			pfx := routerPrefixes[recv]
			if !strings.HasPrefix(routePath, "/") && pfx == "" {
				continue
			}
			fullPath := routePath
			if pfx != "" {
				fullPath = joinRoutePaths(pfx, routePath)
			}
			rest := m[3]
			methods := extractPythonMethods(rest)
			handler := findNextPyDefName(lines, idx+1)
			for _, method := range methods {
				out = append(out, DiscoveredRoute{
					Method:    method,
					Path:      fullPath,
					Framework: "flask",
					Handler:   handler,
					File:      relPath,
					Line:      lineNum,
					LayerName: layerName,
				})
			}
		}
	}

	return out
}

func extractPythonMethods(argRest string) []string {
	mm := rePyMethodsList.FindStringSubmatch(argRest)
	if len(mm) < 2 {
		return []string{"GET"}
	}
	matches := reQuotedMethod.FindAllStringSubmatch(mm[1], -1)
	if len(matches) == 0 {
		return []string{"GET"}
	}
	methods := make([]string, 0, len(matches))
	for _, match := range matches {
		if len(match) >= 2 {
			m := strings.ToUpper(strings.TrimSpace(match[1]))
			if isValidHTTPMethod(m) {
				methods = append(methods, m)
			}
		}
	}
	if len(methods) == 0 {
		return []string{"GET"}
	}
	return methods
}

func extractOpenAPIRoutes(relPath, fileName string, raw []byte, layerName string) []DiscoveredRoute {
	ext := strings.ToLower(filepath.Ext(fileName))
	if ext == ".json" {
		return extractOpenAPIJSON(relPath, raw, layerName)
	}
	return extractOpenAPIYAML(relPath, raw, layerName)
}

func extractOpenAPIYAML(relPath string, raw []byte, layerName string) []DiscoveredRoute {
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil
	}
	if len(doc.Content) == 0 {
		return nil
	}
	root := doc.Content[0]
	if root.Kind != yaml.MappingNode {
		return nil
	}

	pathsNode := yamlMappingLookup(root, "paths")
	if pathsNode == nil || pathsNode.Kind != yaml.MappingNode {
		return nil
	}

	out := make([]DiscoveredRoute, 0)
	for i := 0; i+1 < len(pathsNode.Content); i += 2 {
		pathKey := pathsNode.Content[i]
		pathVal := pathsNode.Content[i+1]
		routePath := strings.TrimSpace(pathKey.Value)
		if !strings.HasPrefix(routePath, "/") || pathVal.Kind != yaml.MappingNode {
			continue
		}
		for j := 0; j+1 < len(pathVal.Content); j += 2 {
			methodKey := pathVal.Content[j]
			opVal := pathVal.Content[j+1]
			methodLower := strings.ToLower(strings.TrimSpace(methodKey.Value))
			if !openAPIMethods[methodLower] {
				continue
			}
			handler := ""
			desc := ""
			if opVal.Kind == yaml.MappingNode {
				if n := yamlMappingLookup(opVal, "operationId"); n != nil {
					handler = strings.TrimSpace(n.Value)
				}
				if n := yamlMappingLookup(opVal, "summary"); n != nil {
					desc = strings.TrimSpace(n.Value)
				} else if n := yamlMappingLookup(opVal, "description"); n != nil {
					desc = strings.TrimSpace(n.Value)
				}
			}
			line := methodKey.Line
			if line <= 0 {
				line = pathKey.Line
			}
			if line <= 0 {
				line = 1
			}
			out = append(out, DiscoveredRoute{
				Method:      strings.ToUpper(methodLower),
				Path:        routePath,
				Framework:   "openapi",
				Handler:     handler,
				File:        relPath,
				Line:        line,
				LayerName:   layerName,
				Description: desc,
			})
		}
	}
	return out
}

func extractOpenAPIJSON(relPath string, raw []byte, layerName string) []DiscoveredRoute {
	var spec struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &spec); err != nil || len(spec.Paths) == 0 {
		return nil
	}

	keyLines := jsonStringLines(strings.Split(string(raw), "\n"))
	out := make([]DiscoveredRoute, 0)

	// Sort keys for deterministic line lookup ordering.
	pathKeys := make([]string, 0, len(spec.Paths))
	for p := range spec.Paths {
		pathKeys = append(pathKeys, p)
	}
	sort.Strings(pathKeys)

	for _, routePath := range pathKeys {
		if !strings.HasPrefix(routePath, "/") {
			continue
		}
		ops := spec.Paths[routePath]
		pathLine := firstLineFrom(keyLines, routePath, 1)

		methodKeys := make([]string, 0, len(ops))
		for m := range ops {
			methodKeys = append(methodKeys, m)
		}
		sort.Strings(methodKeys)

		for _, mKey := range methodKeys {
			methodLower := strings.ToLower(strings.TrimSpace(mKey))
			if !openAPIMethods[methodLower] {
				continue
			}
			var opMeta struct {
				OperationID string `json:"operationId"`
				Summary     string `json:"summary"`
				Description string `json:"description"`
			}
			_ = json.Unmarshal(ops[mKey], &opMeta)
			desc := strings.TrimSpace(opMeta.Summary)
			if desc == "" {
				desc = strings.TrimSpace(opMeta.Description)
			}
			line := firstLineFrom(keyLines, mKey, pathLine)
			if line <= 0 {
				line = pathLine
			}
			if line <= 0 {
				line = 1
			}
			out = append(out, DiscoveredRoute{
				Method:      strings.ToUpper(methodLower),
				Path:        routePath,
				Framework:   "openapi",
				Handler:     strings.TrimSpace(opMeta.OperationID),
				File:        relPath,
				Line:        line,
				LayerName:   layerName,
				Description: desc,
			})
		}
	}
	return out
}

func yamlMappingLookup(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return node.Content[i+1]
		}
	}
	return nil
}

// jsonStringLines indexes, in one pass, the ascending 1-based lines on which each quoted string
// appears; a per-key rescan of the file is quadratic on hostile specs.
func jsonStringLines(lines []string) map[string][]int {
	idx := make(map[string][]int)
	for i, ln := range lines {
		for {
			a := strings.IndexByte(ln, '"')
			if a < 0 {
				break
			}
			b := strings.IndexByte(ln[a+1:], '"')
			if b < 0 {
				break
			}
			tok := ln[a+1 : a+1+b]
			if l := idx[tok]; len(l) == 0 || l[len(l)-1] != i+1 {
				idx[tok] = append(l, i+1)
			}
			ln = ln[a+b+2:]
		}
	}
	return idx
}

// firstLineFrom returns the first line >= from on which key appears as a quoted string, or 1.
func firstLineFrom(idx map[string][]int, key string, from int) int {
	l := idx[key]
	if i := sort.SearchInts(l, from); i < len(l) {
		return l[i]
	}
	return 1
}

func findNextTSMethodName(lines []string, startIdx int) string {
	limit := startIdx + 6
	if limit > len(lines) {
		limit = len(lines)
	}
	for i := startIdx; i < limit; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "@") || strings.HasPrefix(trimmed, "//") {
			continue
		}
		if m := reTSMethod.FindStringSubmatch(trimmed); len(m) >= 2 {
			return m[1]
		}
		break
	}
	return ""
}

func findNextPyDefName(lines []string, startIdx int) string {
	limit := startIdx + 6
	if limit > len(lines) {
		limit = len(lines)
	}
	for i := startIdx; i < limit; i++ {
		trimmed := strings.TrimSpace(lines[i])
		if trimmed == "" || strings.HasPrefix(trimmed, "@") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if m := rePyDef.FindStringSubmatch(trimmed); len(m) >= 2 {
			return m[1]
		}
		break
	}
	return ""
}

func joinRoutePaths(prefix, sub string) string {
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

func cleanHandlerName(raw string) string {
	h := strings.TrimSpace(raw)
	if h == "" {
		return ""
	}
	if strings.HasPrefix(h, "func(") || strings.HasPrefix(h, "func (") || strings.HasPrefix(h, "async (") || strings.HasPrefix(h, "(") {
		return "inline"
	}
	if idx := strings.IndexAny(h, "({,"); idx >= 0 {
		h = strings.TrimSpace(h[:idx])
	}
	h = strings.TrimRight(h, ");")
	return strings.TrimSpace(h)
}

func normalizeDiscoveredMethod(m string) string {
	upper := strings.ToUpper(strings.TrimSpace(m))
	if upper == "ALL" || upper == "ANY" || upper == "" {
		return "ANY"
	}
	return upper
}

func isValidHTTPMethod(m string) bool {
	switch m {
	case "GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS":
		return true
	default:
		return false
	}
}

func deterministicRouteID(method, routePath, file string, line int) string {
	sum := sha256.Sum256([]byte(method + "|" + routePath + "|" + file + "|" + strconv.Itoa(line)))
	return "rt-" + hex.EncodeToString(sum[:6])
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// readSmallRegularFile reads path only when it resolves to a regular file of at most 1 MiB,
// so a repository symlink to a device such as /dev/zero cannot exhaust memory.
func readSmallRegularFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSmallFileBytes {
		return nil, errors.New("not a regular file of at most 1 MiB")
	}
	return os.ReadFile(path)
}
