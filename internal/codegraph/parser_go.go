package codegraph

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path"
	"strings"
)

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
