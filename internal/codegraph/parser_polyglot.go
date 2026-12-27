package codegraph

import (
	"encoding/json"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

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
	reRsUse           = regexp.MustCompile(`(?m)^\s*(?:pub(?:\([^)]*\))?\s+)?use\s+([A-Za-z_][A-Za-z0-9_]*(?:::[A-Za-z_][A-Za-z0-9_]*)*)(?:::\{([^}]+)\})?`)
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
