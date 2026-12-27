package codegraph

import (
	"path"
	"strings"
)

const (
	ambiguousOwner          = "\x00ambiguous"
	maxCallsEdgesPerFile    = 25
	maxInjectsEdgesPerFile  = 15
	maxTypeRefsEdgesPerFile = 20
	maxTestsEdgesPerFile    = 10
)

// resolveCallAndTestEdges resolves deep semantic CALLS, INJECTS, USES_TYPE, and TESTS edges
// across Go, TypeScript/JavaScript/Angular, Python, and Rust files.
// Guards against self-edges and caps per-file edge fanout to keep graphs crisp and high-signal.
func resolveCallAndTestEdges(
	files []*parsedFile,
	goModule string,
	nodeMap map[string]GraphNode,
	addEdge func(from, to, relation, confidence string),
) {
	var mods []goModuleInfo
	if goModule != "" {
		mods = []goModuleInfo{{ModPath: goModule, Dir: "."}}
	}
	resolveCallAndTestEdgesWithContext(files, mods, nil, nodeMap, addEdge)
}

func resolveCallAndTestEdgesWithContext(
	files []*parsedFile,
	goModules []goModuleInfo,
	tsConfigs []tsConfigInfo,
	nodeMap map[string]GraphNode,
	addEdge func(from, to, relation, confidence string),
) {
	if len(files) == 0 || addEdge == nil {
		return
	}

	fileSet := make(map[string]*parsedFile, len(files))
	basenameOwners := make(map[string][]string, len(files))

	// Go symbol indexes
	goPkgNameByDir := make(map[string]string)
	goNonTestDirFiles := make(map[string][]*parsedFile)
	goSymOwner := make(map[string]string)                              // pkgDir::ExportedSym -> relPath
	goLocalSymOwner := make(map[string]string)                         // pkgDir::Sym -> relPath
	goTypeOwner := make(map[string]string)                             // pkgDir::ExportedType -> relPath
	goPkgStructFields := make(map[string]map[string]map[string]string) // pkgDir -> structName -> fieldName -> fieldType
	goUniqueTypeOwner := make(map[string]string)
	goUniqueFuncOwner := make(map[string]string)

	// TS/JS symbol indexes
	tsSymOwner := make(map[string]string)
	tsServiceOwner := make(map[string]string)
	tsTypeOwner := make(map[string]string)
	tsFileSymbols := make(map[string]map[string]bool)
	tsFileTypes := make(map[string]map[string]bool)

	// Python & Rust symbol indexes
	pySymOwner := make(map[string]string)
	pyFileSymbols := make(map[string]map[string]bool)
	rsSymOwner := make(map[string]string)
	rsFileSymbols := make(map[string]map[string]bool)

	// Pass 1: Build fast lookup maps across all scanned files.
	for _, pf := range files {
		fileSet[pf.RelPath] = pf
		isTest := pf.IsTest || isTestFile(pf.RelPath)
		if !isTest {
			base := path.Base(pf.RelPath)
			basenameOwners[base] = append(basenameOwners[base], pf.RelPath)
		}

		switch pf.Language {
		case "go":
			if pf.PackageName != "" {
				prev := goPkgNameByDir[pf.PackageDir]
				if prev == "" || (strings.HasSuffix(prev, "_test") && !strings.HasSuffix(pf.PackageName, "_test")) {
					goPkgNameByDir[pf.PackageDir] = pf.PackageName
				}
			}
			if isTest {
				continue
			}
			goNonTestDirFiles[pf.PackageDir] = append(goNonTestDirFiles[pf.PackageDir], pf)

			if len(pf.StructFields) > 0 {
				pkgMap := goPkgStructFields[pf.PackageDir]
				if pkgMap == nil {
					pkgMap = make(map[string]map[string]string)
					goPkgStructFields[pf.PackageDir] = pkgMap
				}
				for sName, fields := range pf.StructFields {
					if pkgMap[sName] == nil {
						pkgMap[sName] = make(map[string]string, len(fields))
					}
					for fName, fType := range fields {
						pkgMap[sName][fName] = fType
					}
				}
			}

			if len(pf.SymbolDefs) > 0 {
				for _, sd := range pf.SymbolDefs {
					if sd.Name == "" {
						continue
					}
					if sd.Receiver == "" {
						registerUniqueOwner(goLocalSymOwner, pf.PackageDir+"::"+sd.Name, pf.RelPath)
						if sd.Exported {
							registerUniqueOwner(goSymOwner, pf.PackageDir+"::"+sd.Name, pf.RelPath)
							if sd.Kind == "struct" || sd.Kind == "interface" || sd.Kind == "type" {
								registerUniqueOwner(goTypeOwner, pf.PackageDir+"::"+sd.Name, pf.RelPath)
								registerUniqueOwner(goUniqueTypeOwner, sd.Name, pf.RelPath)
							} else if sd.Kind == "func" && sd.Name != "main" && sd.Name != "init" {
								registerUniqueOwner(goUniqueFuncOwner, sd.Name, pf.RelPath)
							}
						}
					} else {
						qual := sd.Receiver + "." + sd.Name
						registerUniqueOwner(goLocalSymOwner, pf.PackageDir+"::"+qual, pf.RelPath)
						if sd.Exported {
							registerUniqueOwner(goSymOwner, pf.PackageDir+"::"+qual, pf.RelPath)
						}
					}
				}
			} else {
				// Fallback if SymbolDefs is empty (e.g. legacy or synthetic parsedFile)
				for _, sym := range pf.Symbols {
					if sym == "" {
						continue
					}
					registerUniqueOwner(goLocalSymOwner, pf.PackageDir+"::"+sym, pf.RelPath)
					registerUniqueOwner(goSymOwner, pf.PackageDir+"::"+sym, pf.RelPath)
					if !strings.Contains(sym, ".") && sym != "main" {
						registerUniqueOwner(goUniqueFuncOwner, sym, pf.RelPath)
						registerUniqueOwner(goTypeOwner, pf.PackageDir+"::"+sym, pf.RelPath)
						registerUniqueOwner(goUniqueTypeOwner, sym, pf.RelPath)
					}
				}
			}

		case "typescript", "javascript":
			if isTest {
				continue
			}
			symSet := make(map[string]bool)
			typeSet := make(map[string]bool)
			if len(pf.SymbolDefs) > 0 {
				for _, sd := range pf.SymbolDefs {
					if sd.Name == "" || !sd.Exported {
						continue
					}
					symSet[sd.Name] = true
					registerUniqueOwner(tsSymOwner, sd.Name, pf.RelPath)
					switch sd.Kind {
					case "service":
						registerUniqueOwner(tsServiceOwner, sd.Name, pf.RelPath)
						typeSet[sd.Name] = true
						registerUniqueOwner(tsTypeOwner, sd.Name, pf.RelPath)
					case "class", "component", "interface", "type":
						typeSet[sd.Name] = true
						registerUniqueOwner(tsTypeOwner, sd.Name, pf.RelPath)
						if strings.HasSuffix(sd.Name, "Service") || strings.HasSuffix(sd.Name, "Store") {
							registerUniqueOwner(tsServiceOwner, sd.Name, pf.RelPath)
						}
					}
				}
			}
			for _, sym := range pf.Symbols {
				if sym == "" {
					continue
				}
				symSet[sym] = true
				registerUniqueOwner(tsSymOwner, sym, pf.RelPath)
				if strings.HasSuffix(sym, "Service") || strings.HasSuffix(sym, "Store") {
					registerUniqueOwner(tsServiceOwner, sym, pf.RelPath)
				}
				if len(pf.SymbolDefs) == 0 && len(sym) > 0 && sym[0] >= 'A' && sym[0] <= 'Z' {
					typeSet[sym] = true
					registerUniqueOwner(tsTypeOwner, sym, pf.RelPath)
				}
			}
			tsFileSymbols[pf.RelPath] = symSet
			tsFileTypes[pf.RelPath] = typeSet

		case "python":
			if isTest {
				continue
			}
			symSet := make(map[string]bool)
			for _, sd := range pf.SymbolDefs {
				if sd.Name == "" || !sd.Exported || sd.Receiver != "" {
					continue
				}
				symSet[sd.Name] = true
				registerUniqueOwner(pySymOwner, sd.Name, pf.RelPath)
			}
			for _, sym := range pf.Symbols {
				if sym == "" {
					continue
				}
				symSet[sym] = true
				registerUniqueOwner(pySymOwner, sym, pf.RelPath)
			}
			pyFileSymbols[pf.RelPath] = symSet

		case "rust":
			if isTest {
				continue
			}
			symSet := make(map[string]bool)
			for _, sd := range pf.SymbolDefs {
				if sd.Name == "" || !sd.Exported || sd.Kind == "impl" {
					continue
				}
				symSet[sd.Name] = true
				registerUniqueOwner(rsSymOwner, sd.Name, pf.RelPath)
			}
			for _, sym := range pf.Symbols {
				if sym == "" {
					continue
				}
				symSet[sym] = true
				registerUniqueOwner(rsSymOwner, sym, pf.RelPath)
			}
			rsFileSymbols[pf.RelPath] = symSet
		}
	}

	emitCapped := func(emitted map[string]bool, limit int, from, to, relation, confidence string) bool {
		if to == "" || to == from {
			return false
		}
		if _, ok := nodeMap[from]; !ok {
			return false
		}
		if _, ok := nodeMap[to]; !ok {
			return false
		}
		if emitted[to] {
			if confidence == "EXTRACTED" {
				addEdge(from, to, relation, confidence)
			}
			return true
		}
		if len(emitted) >= limit {
			return false
		}
		emitted[to] = true
		addEdge(from, to, relation, confidence)
		return true
	}

	// Precompute merged package-level Go import alias maps so cross-file struct fields
	// (e.g. Server defined in server.go with field `store *orders.OrderStore`, accessed in handlers.go)
	// resolve cleanly even when handlers.go doesn't directly import `orders`.
	goPkgMergedAliases := make(map[string]map[string]string)
	for _, pf := range files {
		if pf.Language != "go" {
			continue
		}
		fileAliases := buildGoImportAliasMapMulti(pf, goModules, goPkgNameByDir)
		if len(fileAliases) == 0 {
			continue
		}
		if goPkgMergedAliases[pf.PackageDir] == nil {
			goPkgMergedAliases[pf.PackageDir] = make(map[string]string, len(fileAliases))
		}
		for k, v := range fileAliases {
			if _, exists := goPkgMergedAliases[pf.PackageDir][k]; !exists {
				goPkgMergedAliases[pf.PackageDir][k] = v
			}
		}
	}

	// Pass 2: Emit CALLS, INJECTS, USES_TYPE, and TESTS edges per file.
	for _, pf := range files {
		isTest := pf.IsTest || isTestFile(pf.RelPath)
		emittedCalls := make(map[string]bool)
		emittedInjects := make(map[string]bool)
		emittedTypes := make(map[string]bool)
		emittedTests := make(map[string]bool)

		switch pf.Language {
		case "go":
			pkgAliasToDir := buildGoImportAliasMapMulti(pf, goModules, goPkgNameByDir)
			pkgStructFields := goPkgStructFields[pf.PackageDir]
			pkgMergedAliases := goPkgMergedAliases[pf.PackageDir]

			resolvePkgAlias := func(alias string) (string, bool) {
				if dir, ok := pkgAliasToDir[alias]; ok {
					return dir, true
				}
				if dir, ok := pkgMergedAliases[alias]; ok {
					return dir, true
				}
				return "", false
			}

			// CALLS
			for _, call := range pf.Calls {
				if len(emittedCalls) >= maxCallsEdgesPerFile {
					break
				}
				if dot := strings.IndexByte(call, '.'); dot > 0 {
					lhs := call[:dot]
					rhs := call[dot+1:]
					// 1) Package-qualified call: `pkg.Func` or `pkg.Type.Method`
					if targetDir, ok := pkgAliasToDir[lhs]; ok {
						if owner := lookupUniqueOwner(goSymOwner, targetDir+"::"+rhs); owner != "" {
							emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, owner, "CALLS", "EXTRACTED")
							continue
						}
						// Single-file package fallback for qualified pkg.Symbol call
						if dirFiles := goNonTestDirFiles[targetDir]; len(dirFiles) == 1 {
							emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, dirFiles[0].RelPath, "CALLS", "EXTRACTED")
							continue
						}
					}
					// 2) Cross-file struct field call: `StructType.field.Method`
					if secondDot := strings.IndexByte(rhs, '.'); secondDot > 0 && pkgStructFields != nil {
						fieldName := rhs[:secondDot]
						methodName := rhs[secondDot+1:]
						if fields := pkgStructFields[lhs]; fields != nil {
							if fieldType := fields[fieldName]; fieldType != "" {
								if ftDot := strings.IndexByte(fieldType, '.'); ftDot > 0 {
									fPkg := fieldType[:ftDot]
									fType := fieldType[ftDot+1:]
									if targetDir, ok := resolvePkgAlias(fPkg); ok {
										if owner := lookupUniqueOwner(goSymOwner, targetDir+"::"+fType+"."+methodName); owner != "" {
											emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, owner, "CALLS", "EXTRACTED")
											continue
										}
										if dirFiles := goNonTestDirFiles[targetDir]; len(dirFiles) == 1 {
											emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, dirFiles[0].RelPath, "CALLS", "EXTRACTED")
											continue
										}
									}
								} else if owner := lookupUniqueOwner(goLocalSymOwner, pf.PackageDir+"::"+fieldType+"."+methodName); owner != "" {
									emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, owner, "CALLS", "EXTRACTED")
									continue
								}
							}
						}
					}
					// 3) Same-package receiver method call: `Server.HandleFoo`
					if owner := lookupUniqueOwner(goLocalSymOwner, pf.PackageDir+"::"+call); owner != "" {
						conf := "INFERRED"
						if len(lhs) > 0 && lhs[0] >= 'A' && lhs[0] <= 'Z' {
							conf = "EXTRACTED"
						}
						emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, owner, "CALLS", conf)
					}
				} else {
					if owner := lookupUniqueOwner(goLocalSymOwner, pf.PackageDir+"::"+call); owner != "" {
						emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, owner, "CALLS", "EXTRACTED")
						continue
					}
					if owner := lookupUniqueOwner(goUniqueFuncOwner, call); owner != "" {
						emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, owner, "CALLS", "INFERRED")
					}
				}
			}

			// USES_TYPE
			for _, tref := range pf.TypeRefs {
				if len(emittedTypes) >= maxTypeRefsEdgesPerFile {
					break
				}
				if dot := strings.IndexByte(tref, '.'); dot > 0 {
					lhs := tref[:dot]
					rhs := tref[dot+1:]
					if targetDir, ok := pkgAliasToDir[lhs]; ok {
						if owner := lookupUniqueOwner(goTypeOwner, targetDir+"::"+rhs); owner != "" {
							emitCapped(emittedTypes, maxTypeRefsEdgesPerFile, pf.RelPath, owner, "USES_TYPE", "INFERRED")
						}
					}
				} else {
					if owner := lookupUniqueOwner(goTypeOwner, pf.PackageDir+"::"+tref); owner != "" {
						emitCapped(emittedTypes, maxTypeRefsEdgesPerFile, pf.RelPath, owner, "USES_TYPE", "INFERRED")
						continue
					}
					if owner := lookupUniqueOwner(goUniqueTypeOwner, tref); owner != "" {
						emitCapped(emittedTypes, maxTypeRefsEdgesPerFile, pf.RelPath, owner, "USES_TYPE", "INFERRED")
					}
				}
			}

			// TESTS
			if isTest && strings.HasSuffix(pf.RelPath, "_test.go") {
				stemTarget := strings.TrimSuffix(pf.RelPath, "_test.go") + ".go"
				if _, ok := fileSet[stemTarget]; ok {
					emitCapped(emittedTests, maxTestsEdgesPerFile, pf.RelPath, stemTarget, "TESTS", "EXTRACTED")
				}
				// Link same-package production files whose symbols or receiver methods are called or referenced by this test
				for _, call := range pf.Calls {
					if len(emittedTests) >= maxTestsEdgesPerFile {
						break
					}
					if dot := strings.IndexByte(call, '.'); dot > 0 {
						lhs, rhs := call[:dot], call[dot+1:]
						if targetDir, ok := pkgAliasToDir[lhs]; ok && targetDir == pf.PackageDir {
							if owner := lookupUniqueOwner(goSymOwner, pf.PackageDir+"::"+rhs); owner != "" {
								emitCapped(emittedTests, maxTestsEdgesPerFile, pf.RelPath, owner, "TESTS", "EXTRACTED")
								continue
							}
						}
						if owner := lookupUniqueOwner(goLocalSymOwner, pf.PackageDir+"::"+call); owner != "" {
							emitCapped(emittedTests, maxTestsEdgesPerFile, pf.RelPath, owner, "TESTS", "EXTRACTED")
						}
					} else {
						if owner := lookupUniqueOwner(goLocalSymOwner, pf.PackageDir+"::"+call); owner != "" {
							emitCapped(emittedTests, maxTestsEdgesPerFile, pf.RelPath, owner, "TESTS", "EXTRACTED")
						}
					}
				}
				for _, tref := range pf.TypeRefs {
					if len(emittedTests) >= maxTestsEdgesPerFile {
						break
					}
					if !strings.Contains(tref, ".") {
						if owner := lookupUniqueOwner(goTypeOwner, pf.PackageDir+"::"+tref); owner != "" {
							emitCapped(emittedTests, maxTestsEdgesPerFile, pf.RelPath, owner, "TESTS", "EXTRACTED")
						}
					}
				}
				// Fallback: single non-test file in same Go package
				if len(emittedTests) == 0 {
					if dirFiles := goNonTestDirFiles[pf.PackageDir]; len(dirFiles) == 1 {
						emitCapped(emittedTests, maxTestsEdgesPerFile, pf.RelPath, dirFiles[0].RelPath, "TESTS", "EXTRACTED")
					}
				}
			}

		case "typescript", "javascript":
			importedFiles := resolveAllTSImportsWithConfigs(pf, fileSet, tsConfigs)

			// INJECTS (Angular DI)
			for _, svc := range pf.Injects {
				if len(emittedInjects) >= maxInjectsEdgesPerFile {
					break
				}
				if target := findSymbolInImportedFiles(svc, importedFiles, tsFileSymbols); target != "" {
					emitCapped(emittedInjects, maxInjectsEdgesPerFile, pf.RelPath, target, "INJECTS", "EXTRACTED")
					continue
				}
				if owner := lookupUniqueOwner(tsServiceOwner, svc); owner != "" {
					emitCapped(emittedInjects, maxInjectsEdgesPerFile, pf.RelPath, owner, "INJECTS", "EXTRACTED")
					continue
				}
				if owner := lookupUniqueOwner(tsSymOwner, svc); owner != "" {
					emitCapped(emittedInjects, maxInjectsEdgesPerFile, pf.RelPath, owner, "INJECTS", "EXTRACTED")
				}
			}

			// CALLS
			for _, call := range pf.Calls {
				if len(emittedCalls) >= maxCallsEdgesPerFile {
					break
				}
				if dot := strings.IndexByte(call, '.'); dot > 0 {
					lhs := call[:dot]
					if target := matchTSImportedReceiver(lhs, importedFiles, tsFileSymbols); target != "" {
						emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, target, "CALLS", "EXTRACTED")
						continue
					}
					if owner := lookupUniqueOwner(tsSymOwner, lhs); owner != "" {
						emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, owner, "CALLS", "INFERRED")
					}
				} else {
					if target := findSymbolInImportedFiles(call, importedFiles, tsFileSymbols); target != "" {
						emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, target, "CALLS", "EXTRACTED")
						continue
					}
					if owner := lookupUniqueOwner(tsSymOwner, call); owner != "" {
						emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, owner, "CALLS", "INFERRED")
					}
				}
			}

			// USES_TYPE
			for _, tref := range pf.TypeRefs {
				if len(emittedTypes) >= maxTypeRefsEdgesPerFile {
					break
				}
				if target := findSymbolInImportedFiles(tref, importedFiles, tsFileTypes); target != "" {
					emitCapped(emittedTypes, maxTypeRefsEdgesPerFile, pf.RelPath, target, "USES_TYPE", "INFERRED")
					continue
				}
				if owner := lookupUniqueOwner(tsTypeOwner, tref); owner != "" {
					emitCapped(emittedTypes, maxTypeRefsEdgesPerFile, pf.RelPath, owner, "USES_TYPE", "INFERRED")
				}
			}

			// TESTS (*.spec.ts / *.test.ts / *.spec.tsx / *.test.tsx / *.spec.js / *.test.js)
			if isTest {
				if target := resolveTSTestTarget(pf.RelPath, fileSet, basenameOwners); target != "" {
					emitCapped(emittedTests, maxTestsEdgesPerFile, pf.RelPath, target, "TESTS", "EXTRACTED")
				}
				if len(emittedTests) == 0 {
					for _, impFile := range importedFiles {
						if len(emittedTests) >= maxTestsEdgesPerFile {
							break
						}
						if impPF, ok := fileSet[impFile]; ok && !(impPF.IsTest || isTestFile(impPF.RelPath)) {
							emitCapped(emittedTests, maxTestsEdgesPerFile, pf.RelPath, impFile, "TESTS", "EXTRACTED")
						}
					}
				}
			}

		case "python":
			importedFiles := resolveAllPythonImports(pf, fileSet)

			// CALLS
			for _, call := range pf.Calls {
				if len(emittedCalls) >= maxCallsEdgesPerFile {
					break
				}
				sym := call
				if dot := strings.LastIndexByte(call, '.'); dot > 0 {
					sym = call[dot+1:]
				}
				if target := findSymbolInImportedFiles(sym, importedFiles, pyFileSymbols); target != "" {
					emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, target, "CALLS", "EXTRACTED")
					continue
				}
				if owner := lookupUniqueOwner(pySymOwner, call); owner != "" {
					emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, owner, "CALLS", "INFERRED")
					continue
				}
				if sym != call && len(sym) >= 4 {
					if owner := lookupUniqueOwner(pySymOwner, sym); owner != "" {
						emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, owner, "CALLS", "INFERRED")
					}
				}
			}

			// TESTS (test_foo.py / foo_test.py -> foo.py)
			if isTest {
				if target := resolvePythonTestTarget(pf.RelPath, fileSet, basenameOwners); target != "" {
					emitCapped(emittedTests, maxTestsEdgesPerFile, pf.RelPath, target, "TESTS", "EXTRACTED")
				}
				if len(emittedTests) == 0 {
					for _, impFile := range importedFiles {
						if len(emittedTests) >= maxTestsEdgesPerFile {
							break
						}
						if impPF, ok := fileSet[impFile]; ok && !(impPF.IsTest || isTestFile(impPF.RelPath)) {
							emitCapped(emittedTests, maxTestsEdgesPerFile, pf.RelPath, impFile, "TESTS", "EXTRACTED")
						}
					}
				}
			}

		case "rust":
			importedFiles := resolveAllRustImports(pf, fileSet)

			// CALLS
			for _, call := range pf.Calls {
				if len(emittedCalls) >= maxCallsEdgesPerFile {
					break
				}
				sym := call
				if idx := strings.LastIndex(call, "::"); idx >= 0 {
					sym = call[idx+2:]
				} else if dot := strings.LastIndexByte(call, '.'); dot >= 0 {
					sym = call[dot+1:]
				}
				if target := findSymbolInImportedFiles(sym, importedFiles, rsFileSymbols); target != "" {
					emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, target, "CALLS", "EXTRACTED")
					continue
				}
				if owner := lookupUniqueOwner(rsSymOwner, sym); owner != "" {
					emitCapped(emittedCalls, maxCallsEdgesPerFile, pf.RelPath, owner, "CALLS", "INFERRED")
				}
			}

			// TESTS (*_test.rs -> *.rs)
			if isTest && strings.HasSuffix(pf.RelPath, "_test.rs") {
				stemTarget := strings.TrimSuffix(pf.RelPath, "_test.rs") + ".rs"
				if _, ok := fileSet[stemTarget]; ok {
					emitCapped(emittedTests, maxTestsEdgesPerFile, pf.RelPath, stemTarget, "TESTS", "EXTRACTED")
				}
			}
		}
	}
}

func registerUniqueOwner(m map[string]string, key, owner string) {
	if key == "" || owner == "" {
		return
	}
	prev, exists := m[key]
	if !exists {
		m[key] = owner
		return
	}
	if prev != owner {
		m[key] = ambiguousOwner
	}
}

func lookupUniqueOwner(m map[string]string, key string) string {
	owner := m[key]
	if owner == "" || owner == ambiguousOwner {
		return ""
	}
	return owner
}

func resolveGoImportDir(imp, goModule string) string {
	if goModule == "" || imp == "" {
		return ""
	}
	if imp == goModule {
		return "."
	}
	if strings.HasPrefix(imp, goModule+"/") {
		return strings.TrimPrefix(imp, goModule+"/")
	}
	return ""
}

func resolveGoImportDirMulti(imp string, goModules []goModuleInfo) string {
	if imp == "" || len(goModules) == 0 {
		return ""
	}
	for _, m := range goModules {
		if m.ModPath == "" {
			continue
		}
		if imp == m.ModPath {
			if m.Dir == "" || m.Dir == "." {
				return "."
			}
			return m.Dir
		}
		if strings.HasPrefix(imp, m.ModPath+"/") {
			sub := strings.TrimPrefix(imp, m.ModPath+"/")
			if m.Dir == "" || m.Dir == "." {
				return sub
			}
			return strings.TrimPrefix(path.Clean(path.Join(m.Dir, sub)), "./")
		}
	}
	return ""
}

func buildGoImportAliasMap(pf *parsedFile, goModule string, goPkgNameByDir map[string]string) map[string]string {
	var mods []goModuleInfo
	if goModule != "" {
		mods = []goModuleInfo{{ModPath: goModule, Dir: "."}}
	}
	return buildGoImportAliasMapMulti(pf, mods, goPkgNameByDir)
}

func buildGoImportAliasMapMulti(pf *parsedFile, goModules []goModuleInfo, goPkgNameByDir map[string]string) map[string]string {
	aliases := make(map[string]string, len(pf.Imports))
	for _, imp := range pf.Imports {
		targetDir := resolveGoImportDirMulti(imp, goModules)
		if targetDir == "" {
			continue
		}
		pkgName := goPkgNameByDir[targetDir]
		if pkgName == "" {
			pkgName = path.Base(targetDir)
		}
		aliases[pkgName] = targetDir
	}
	for alias, imp := range pf.ImportAliases {
		if targetDir := resolveGoImportDirMulti(imp, goModules); targetDir != "" {
			aliases[alias] = targetDir
		}
	}
	return aliases
}

func resolveAllTSImports(pf *parsedFile, fileSet map[string]*parsedFile) []string {
	return resolveAllTSImportsWithConfigs(pf, fileSet, nil)
}

func resolveAllTSImportsWithConfigs(pf *parsedFile, fileSet map[string]*parsedFile, tsConfigs []tsConfigInfo) []string {
	if len(pf.Imports) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(pf.Imports))
	out := make([]string, 0, len(pf.Imports))
	for _, imp := range pf.Imports {
		target := resolveTSImportWithConfigs(pf.RelPath, imp, fileSet, tsConfigs)
		if target != "" && target != pf.RelPath && !seen[target] {
			seen[target] = true
			out = append(out, target)
		}
	}
	return out
}

func resolveAllPythonImports(pf *parsedFile, fileSet map[string]*parsedFile) []string {
	if len(pf.Imports) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(pf.Imports))
	out := make([]string, 0, len(pf.Imports))
	for _, imp := range pf.Imports {
		target := resolvePythonImport(pf.RelPath, imp, fileSet)
		if target != "" && target != pf.RelPath && !seen[target] {
			seen[target] = true
			out = append(out, target)
		}
	}
	return out
}

func resolveAllRustImports(pf *parsedFile, fileSet map[string]*parsedFile) []string {
	if len(pf.Imports) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(pf.Imports))
	out := make([]string, 0, len(pf.Imports))
	for _, imp := range pf.Imports {
		target := resolveRustImport(pf.RelPath, imp, fileSet)
		if target != "" && target != pf.RelPath && !seen[target] {
			seen[target] = true
			out = append(out, target)
		}
	}
	return out
}

func findSymbolInImportedFiles(sym string, importedFiles []string, fileSymbols map[string]map[string]bool) string {
	if sym == "" || len(importedFiles) == 0 {
		return ""
	}
	match := ""
	for _, impFile := range importedFiles {
		if syms := fileSymbols[impFile]; syms != nil && syms[sym] {
			if match != "" && match != impFile {
				return "" // ambiguous across multiple imported files
			}
			match = impFile
		}
	}
	return match
}

// matchTSImportedReceiver maps receiver names like "api", "apiService", or "workstationState"
// to a uniquely matching imported TS file (e.g., api.service.ts exporting ApiService).
func matchTSImportedReceiver(lhs string, importedFiles []string, tsFileSymbols map[string]map[string]bool) string {
	if len(lhs) < 2 || len(importedFiles) == 0 {
		return ""
	}
	lhsLower := strings.ToLower(lhs)
	exactMatch := ""
	prefixMatch := ""
	prefixCount := 0
	containsMatch := ""
	containsCount := 0

	for _, impFile := range importedFiles {
		syms := tsFileSymbols[impFile]
		for sym := range syms {
			symLower := strings.ToLower(sym)
			if symLower == lhsLower {
				if exactMatch != "" && exactMatch != impFile {
					return ""
				}
				exactMatch = impFile
				break
			}
			if len(lhsLower) >= 3 && strings.HasPrefix(symLower, lhsLower) {
				if prefixMatch != impFile {
					prefixMatch = impFile
					prefixCount++
				}
			} else if len(lhsLower) >= 4 && strings.Contains(symLower, lhsLower) {
				if containsMatch != impFile {
					containsMatch = impFile
					containsCount++
				}
			}
		}
	}
	if exactMatch != "" {
		return exactMatch
	}
	if prefixCount == 1 {
		return prefixMatch
	}
	if prefixCount == 0 && containsCount == 1 {
		return containsMatch
	}
	return ""
}

func resolveTSTestTarget(testRel string, fileSet map[string]*parsedFile, basenameOwners map[string][]string) string {
	replacements := [][2]string{
		{".spec.ts", ".ts"},
		{".test.ts", ".ts"},
		{".spec.tsx", ".tsx"},
		{".test.tsx", ".tsx"},
		{".spec.js", ".js"},
		{".test.js", ".js"},
		{".spec.jsx", ".jsx"},
		{".test.jsx", ".jsx"},
	}
	for _, pair := range replacements {
		if strings.HasSuffix(testRel, pair[0]) {
			direct := strings.TrimSuffix(testRel, pair[0]) + pair[1]
			if _, ok := fileSet[direct]; ok {
				return direct
			}
			// Check sibling parent directory (e.g. __tests__/foo.test.ts -> ../foo.ts)
			dir := path.Dir(testRel)
			targetBase := path.Base(direct)
			if path.Base(dir) == "__tests__" {
				parentCandidate := strings.TrimPrefix(path.Clean(path.Join(path.Dir(dir), targetBase)), "./")
				if _, ok := fileSet[parentCandidate]; ok {
					return parentCandidate
				}
			}
			// Unique basename match across repository
			if matches := basenameOwners[targetBase]; len(matches) == 1 {
				return matches[0]
			}
			break
		}
	}
	return ""
}

func resolvePythonTestTarget(testRel string, fileSet map[string]*parsedFile, basenameOwners map[string][]string) string {
	dir := path.Dir(testRel)
	base := path.Base(testRel)
	var targetBase string
	if strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py") {
		targetBase = strings.TrimPrefix(base, "test_")
	} else if strings.HasSuffix(base, "_test.py") {
		targetBase = strings.TrimSuffix(base, "_test.py") + ".py"
	}
	if targetBase == "" {
		return ""
	}
	sameDir := strings.TrimPrefix(path.Clean(path.Join(dir, targetBase)), "./")
	if _, ok := fileSet[sameDir]; ok {
		return sameDir
	}
	parentDir := strings.TrimPrefix(path.Clean(path.Join(path.Dir(dir), targetBase)), "./")
	if _, ok := fileSet[parentDir]; ok {
		return parentDir
	}
	if matches := basenameOwners[targetBase]; len(matches) == 1 {
		return matches[0]
	}
	return ""
}
