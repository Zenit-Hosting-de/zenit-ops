package codegraph

import (
	"regexp"
	"strings"
)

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
