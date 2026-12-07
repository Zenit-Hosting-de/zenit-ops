package codegraph

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	refactorMaxOccurrences = 250
	refactorMaxSnippetLen  = 160
)

// PreviewSymbolRefactor builds a cross-repository reference map for symbol using exact
// whole-word identifier matching, evaluates name conflicts and blast radius when renaming
// to newName, and generates dry-run PreviewLine snippets without modifying any file on disk.
func PreviewSymbolRefactor(g *CodeGraphSummary, idx *GraphIndex, rootPath, symbol, newName string) SymbolRefactorPreview {
	sym := strings.TrimSpace(symbol)
	targetName := strings.TrimSpace(newName)

	res := SymbolRefactorPreview{
		Symbol:           sym,
		NewName:          targetName,
		RiskLevel:        "low",
		RiskScore:        0,
		Occurrences:      []SymbolOccurrence{},
		BlastRadiusFiles: []string{},
		RecommendedTests: []string{},
	}

	if sym == "" {
		res.Summary = "Kein Symbolname für die Refactoring-Vorschau angegeben."
		return res
	}
	if g == nil || len(g.Nodes) == 0 {
		res.Summary = fmt.Sprintf("Kein Code-Graph geladen — Refactoring-Vorschau für %q nicht möglich.", sym)
		return res
	}
	if idx == nil {
		idx = BuildIndex(g)
	}

	cleanRoot := strings.TrimSpace(rootPath)
	if cleanRoot == "" {
		cleanRoot = strings.TrimSpace(g.RootPath)
	}
	if cleanRoot != "" {
		cleanRoot = filepath.Clean(cleanRoot)
	}

	// 1. Locate symbol definition across graph nodes (exact -> case-insensitive -> suffix).
	def := refactorLocateDefinition(g, sym)
	if def.found {
		res.Kind = def.kind
		res.DefinedIn = def.file
		res.DefinedLine = def.line
		res.Subsystem = def.subsystem
	}

	// 2. Collect unique indexed non-protected file paths from g.Nodes.
	fileNodeByPath := make(map[string]GraphNode, len(g.Nodes))
	filePaths := make([]string, 0, len(g.Nodes))
	seenFiles := make(map[string]bool, len(g.Nodes))

	for _, n := range g.Nodes {
		if n.Kind == "route" || n.Kind == "package" {
			continue
		}
		rel := n.File
		if rel == "" {
			rel = n.ID
		}
		rel = refactorNormalizeRelPath(rel)
		if rel == "" || refactorIsProtectedPath(rel) {
			continue
		}
		ext := strings.ToLower(path.Ext(rel))
		if binaryExtensions[ext] {
			continue
		}
		if !seenFiles[rel] {
			seenFiles[rel] = true
			filePaths = append(filePaths, rel)
			fileNodeByPath[rel] = n
		}
	}
	sort.Strings(filePaths)

	// 3. Scan files for exact whole-word occurrences of sym (and check newName presence in one pass).
	affectedFileSet := make(map[string]bool)
	affectedTestFileSet := make(map[string]bool)
	newNameFiles := make(map[string]bool)

	checkNewName := targetName != "" && targetName != sym
	canReadDisk := cleanRoot != "" && !isProtectedCodegraphPath(cleanRoot)
	// Node paths may come from a committed graph.json; resolve symlinks so snippets never come from
	// files outside the repository.
	realRoot, rootErr := filepath.EvalSymlinks(cleanRoot)
	canReadDisk = canReadDisk && rootErr == nil

	if canReadDisk {
		for _, rel := range filePaths {
			absPath, err := filepath.EvalSymlinks(filepath.Join(cleanRoot, filepath.FromSlash(rel)))
			if err != nil {
				continue
			}
			if r, err := filepath.Rel(realRoot, absPath); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || config.IsProtectedPath(r) {
				continue
			}
			fi, err := os.Stat(absPath)
			if err != nil || !fi.Mode().IsRegular() || fi.Size() > maxFileBytes {
				continue
			}
			raw, err := os.ReadFile(absPath)
			if err != nil || isLikelyBinary(raw) {
				continue
			}

			isTest := isTestFile(rel) || isTestFilePath(rel)
			content := string(raw)
			lines := strings.Split(content, "\n")

			fileMatched := false
			fileHasNew := false

			for i, rawLine := range lines {
				line := strings.TrimRight(rawLine, "\r")
				lineNum := i + 1

				if checkNewName && !fileHasNew && len(refactorFindWholeWordCols(line, targetName)) > 0 {
					fileHasNew = true
				}

				cols := refactorFindWholeWordCols(line, sym)
				if len(cols) == 0 {
					continue
				}

				fileMatched = true
				trimmed := strings.TrimSpace(line)
				snippet := truncateUTF8(trimmed, refactorMaxSnippetLen)
				declLine := refactorIsDeclarationLine(trimmed, sym)
				previewLine := ""
				if targetName != "" {
					replaced := refactorReplaceWholeWord(trimmed, sym, targetName)
					previewLine = truncateUTF8(replaced, refactorMaxSnippetLen)
				}

				for _, col := range cols {
					res.TotalReferences++
					isDef := (res.DefinedIn != "" && rel == res.DefinedIn && res.DefinedLine > 0 && lineNum == res.DefinedLine) || declLine

					if len(res.Occurrences) < refactorMaxOccurrences {
						res.Occurrences = append(res.Occurrences, SymbolOccurrence{
							File:         rel,
							Line:         lineNum,
							Column:       col,
							Snippet:      snippet,
							IsDefinition: isDef,
							IsTest:       isTest,
							PreviewLine:  previewLine,
						})
					}
				}
			}

			if fileMatched {
				affectedFileSet[rel] = true
				if isTest {
					affectedTestFileSet[rel] = true
				}
			}
			if fileHasNew {
				newNameFiles[rel] = true
			}
		}
	}

	// Fallback: if definition was not in SymbolDefs, infer from first IsDefinition occurrence.
	if res.DefinedIn == "" {
		for _, occ := range res.Occurrences {
			if occ.IsDefinition {
				res.DefinedIn = occ.File
				res.DefinedLine = occ.Line
				if n, ok := fileNodeByPath[occ.File]; ok && n.Subsystem != "" {
					res.Subsystem = n.Subsystem
				} else {
					res.Subsystem = computeSubsystem(occ.File)
				}
				if res.Kind == "" {
					res.Kind = "symbol"
				}
				break
			}
		}
	}
	if res.DefinedIn != "" && res.Subsystem == "" {
		res.Subsystem = computeSubsystem(res.DefinedIn)
	}

	res.AffectedFiles = len(affectedFileSet)
	res.AffectedTestFiles = len(affectedTestFileSet)

	// 4. Detect naming conflicts when renaming to a different newName.
	if checkNewName {
		conflict, detail := refactorCheckNameConflict(g, res.DefinedIn, res.Subsystem, targetName, affectedFileSet, newNameFiles)
		res.NameConflict = conflict
		res.ConflictDetail = detail
	}

	// 5. Compute BlastRadiusFiles (affected files + AnalyzeImpact on DefinedIn) and RecommendedTests.
	blastSet := make(map[string]bool, len(affectedFileSet)+8)
	testRecSet := make(map[string]bool, len(affectedTestFileSet)+4)

	for f := range affectedFileSet {
		blastSet[f] = true
	}
	if res.DefinedIn != "" && !refactorIsProtectedPath(res.DefinedIn) {
		blastSet[res.DefinedIn] = true
	}
	for tf := range affectedTestFileSet {
		testRecSet[tf] = true
	}

	if res.DefinedIn != "" {
		imp := AnalyzeImpact(g, []string{res.DefinedIn}, 2)
		for _, a := range imp.AffectedNodes {
			f := refactorNodeFilePath(a.Node)
			if f == "" || refactorIsProtectedPath(f) {
				continue
			}
			blastSet[f] = true
			if a.ImpactKind == "test" || isTestFile(f) || isTestFilePath(f) {
				testRecSet[f] = true
			}
		}
		for _, t := range imp.AffectedTests {
			f := refactorNodeFilePath(t)
			if f == "" || refactorIsProtectedPath(f) {
				continue
			}
			blastSet[f] = true
			testRecSet[f] = true
		}
	}

	// Also include linked TESTS nodes from GraphIndex for DefinedIn and all affected files.
	checkTestNodeIDs := make([]string, 0, len(affectedFileSet)+1)
	if res.DefinedIn != "" {
		checkTestNodeIDs = append(checkTestNodeIDs, res.DefinedIn)
	}
	for f := range affectedFileSet {
		if f != res.DefinedIn {
			checkTestNodeIDs = append(checkTestNodeIDs, f)
		}
	}
	for _, f := range checkTestNodeIDs {
		nodeID := f
		if n, ok := fileNodeByPath[f]; ok {
			nodeID = n.ID
		}
		for _, e := range idx.Incoming(nodeID) {
			if e.Relation != "TESTS" {
				continue
			}
			if src, ok := idx.Node(e.From); ok {
				tf := refactorNodeFilePath(src)
				if tf != "" && !refactorIsProtectedPath(tf) {
					testRecSet[tf] = true
					blastSet[tf] = true
				}
			}
		}
	}

	for f := range blastSet {
		res.BlastRadiusFiles = append(res.BlastRadiusFiles, f)
	}
	sort.Strings(res.BlastRadiusFiles)

	for tf := range testRecSet {
		res.RecommendedTests = append(res.RecommendedTests, tf)
	}
	sort.Strings(res.RecommendedTests)

	// 6. Count affected subsystems for risk scoring.
	affectedSubsystems := make(map[string]bool)
	if res.Subsystem != "" {
		affectedSubsystems[res.Subsystem] = true
	}
	for f := range affectedFileSet {
		if n, ok := fileNodeByPath[f]; ok && n.Subsystem != "" {
			affectedSubsystems[n.Subsystem] = true
		} else {
			affectedSubsystems[computeSubsystem(f)] = true
		}
	}

	res.RiskScore, res.RiskLevel = refactorComputeRisk(res, len(affectedSubsystems))
	res.Summary = refactorBuildSummary(res)
	return res
}

type refactorDefMatch struct {
	found     bool
	tier      int // 1 = exact, 2 = case-insensitive, 3 = suffix
	fromDef   bool
	exported  bool
	isTest    bool
	pageRank  float64
	kind      string
	file      string
	line      int
	subsystem string
}

func refactorLocateDefinition(g *CodeGraphSummary, symbol string) refactorDefMatch {
	symLower := strings.ToLower(symbol)
	var best refactorDefMatch

	consider := func(cand refactorDefMatch) {
		if !cand.found {
			return
		}
		if !best.found {
			best = cand
			return
		}
		if cand.tier != best.tier {
			if cand.tier < best.tier {
				best = cand
			}
			return
		}
		if cand.fromDef != best.fromDef {
			if cand.fromDef {
				best = cand
			}
			return
		}
		if cand.isTest != best.isTest {
			if !cand.isTest {
				best = cand
			}
			return
		}
		if cand.exported != best.exported {
			if cand.exported {
				best = cand
			}
			return
		}
		if cand.pageRank != best.pageRank {
			if cand.pageRank > best.pageRank {
				best = cand
			}
			return
		}
		if cand.file != best.file {
			if cand.file < best.file {
				best = cand
			}
			return
		}
		if cand.line < best.line {
			best = cand
		}
	}

	for _, n := range g.Nodes {
		if n.Kind == "route" || n.Kind == "package" {
			continue
		}
		nodeFile := refactorNormalizeRelPath(n.File)
		if nodeFile == "" {
			nodeFile = refactorNormalizeRelPath(n.ID)
		}
		if nodeFile == "" || refactorIsProtectedPath(nodeFile) {
			continue
		}
		sub := n.Subsystem
		if sub == "" {
			sub = computeSubsystem(nodeFile)
		}

		for _, sd := range n.SymbolDefs {
			name := strings.TrimSpace(sd.Name)
			if name == "" {
				continue
			}
			qualified := name
			if recv := strings.TrimSpace(sd.Receiver); recv != "" {
				qualified = recv + "." + name
			}
			sdFile := refactorNormalizeRelPath(sd.File)
			if sdFile == "" {
				sdFile = nodeFile
			}
			if refactorIsProtectedPath(sdFile) {
				continue
			}

			tier := 0
			switch {
			case name == symbol || qualified == symbol:
				tier = 1
			case strings.EqualFold(name, symbol) || strings.EqualFold(qualified, symbol):
				tier = 2
			case strings.HasSuffix(strings.ToLower(name), symLower) ||
				strings.HasSuffix(strings.ToLower(qualified), "."+symLower):
				tier = 3
			}
			if tier == 0 {
				continue
			}
			kind := sd.Kind
			if kind == "" {
				kind = "symbol"
			}
			consider(refactorDefMatch{
				found:     true,
				tier:      tier,
				fromDef:   true,
				exported:  sd.Exported,
				isTest:    isTestFile(sdFile) || isTestFilePath(sdFile),
				pageRank:  n.PageRank,
				kind:      kind,
				file:      sdFile,
				line:      sd.Line,
				subsystem: sub,
			})
		}

		for _, s := range n.Symbols {
			name := strings.TrimSpace(s)
			if name == "" {
				continue
			}
			tier := 0
			switch {
			case name == symbol:
				tier = 1
			case strings.EqualFold(name, symbol):
				tier = 2
			case strings.HasSuffix(strings.ToLower(name), symLower) ||
				strings.HasSuffix(strings.ToLower(name), "."+symLower):
				tier = 3
			}
			if tier == 0 {
				continue
			}
			consider(refactorDefMatch{
				found:     true,
				tier:      tier,
				fromDef:   false,
				exported:  true,
				isTest:    isTestFile(nodeFile) || isTestFilePath(nodeFile),
				pageRank:  n.PageRank,
				kind:      "symbol",
				file:      nodeFile,
				line:      n.Line,
				subsystem: sub,
			})
		}
	}

	return best
}

func refactorCheckNameConflict(
	g *CodeGraphSummary,
	definedIn, subsystem, newName string,
	affectedFiles, newNameFiles map[string]bool,
) (bool, string) {
	// 1. Check defined symbols in same file, same subsystem, or any affected file.
	type defConflict struct {
		file      string
		line      int
		subsystem string
		sameFile  bool
	}
	var bestConflict *defConflict

	for _, n := range g.Nodes {
		if n.Kind == "route" || n.Kind == "package" {
			continue
		}
		rel := refactorNormalizeRelPath(n.File)
		if rel == "" {
			rel = refactorNormalizeRelPath(n.ID)
		}
		if rel == "" || refactorIsProtectedPath(rel) {
			continue
		}
		sub := n.Subsystem
		if sub == "" {
			sub = computeSubsystem(rel)
		}

		sameFile := definedIn != "" && rel == definedIn
		sameSub := subsystem != "" && sub == subsystem
		inAffected := affectedFiles[rel]
		if !sameFile && !sameSub && !inAffected {
			continue
		}

		for _, sd := range n.SymbolDefs {
			name := strings.TrimSpace(sd.Name)
			qualified := name
			if recv := strings.TrimSpace(sd.Receiver); recv != "" {
				qualified = recv + "." + name
			}
			if name == newName || qualified == newName {
				cand := &defConflict{
					file:      rel,
					line:      sd.Line,
					subsystem: sub,
					sameFile:  sameFile,
				}
				if bestConflict == nil ||
					(cand.sameFile && !bestConflict.sameFile) ||
					(cand.sameFile == bestConflict.sameFile && cand.file < bestConflict.file) {
					bestConflict = cand
				}
			}
		}

		for _, s := range n.Symbols {
			s = strings.TrimSpace(s)
			short := s
			if dot := strings.LastIndexByte(s, '.'); dot >= 0 {
				short = s[dot+1:]
			}
			if s == newName || short == newName {
				cand := &defConflict{
					file:      rel,
					line:      n.Line,
					subsystem: sub,
					sameFile:  sameFile,
				}
				if bestConflict == nil ||
					(cand.sameFile && !bestConflict.sameFile) ||
					(cand.sameFile == bestConflict.sameFile && cand.file < bestConflict.file) {
					bestConflict = cand
				}
			}
		}
	}

	if bestConflict != nil {
		if bestConflict.sameFile {
			if bestConflict.line > 0 {
				return true, fmt.Sprintf("Namenskonflikt: Symbol %q ist bereits in derselben Datei %s (Zeile %d) definiert.", newName, bestConflict.file, bestConflict.line)
			}
			return true, fmt.Sprintf("Namenskonflikt: Symbol %q ist bereits in derselben Datei %s definiert.", newName, bestConflict.file)
		}
		if bestConflict.line > 0 {
			return true, fmt.Sprintf("Namenskonflikt: Symbol %q existiert bereits in %s (Zeile %d, Subsystem %s).", newName, bestConflict.file, bestConflict.line, bestConflict.subsystem)
		}
		return true, fmt.Sprintf("Namenskonflikt: Symbol %q existiert bereits in %s (Subsystem %s).", newName, bestConflict.file, bestConflict.subsystem)
	}

	// 2. Check whether newName already appears as an identifier in any affected file or DefinedIn.
	conflictFiles := make([]string, 0)
	for f := range affectedFiles {
		if newNameFiles[f] {
			conflictFiles = append(conflictFiles, f)
		}
	}
	if definedIn != "" && !affectedFiles[definedIn] && newNameFiles[definedIn] {
		conflictFiles = append(conflictFiles, definedIn)
	}
	sort.Strings(conflictFiles)

	if len(conflictFiles) > 0 {
		if len(conflictFiles) == 1 {
			return true, fmt.Sprintf("Namenskonflikt: Bezeichner %q wird bereits in der betroffenen Datei %s verwendet.", newName, conflictFiles[0])
		}
		return true, fmt.Sprintf("Namenskonflikt: Bezeichner %q wird bereits in %d betroffenen Dateien verwendet (z. B. %s).", newName, len(conflictFiles), conflictFiles[0])
	}

	return false, ""
}

func refactorIsIdentByte(b byte) bool {
	return (b >= 'a' && b <= 'z') ||
		(b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9') ||
		b == '_'
}

// refactorFindWholeWordCols returns all 1-indexed column positions where ident appears
// in line with strict non-identifier boundaries ([A-Za-z0-9_]) before and after.
func refactorFindWholeWordCols(line, ident string) []int {
	if ident == "" || len(line) < len(ident) {
		return nil
	}
	var cols []int
	start := 0
	for start <= len(line)-len(ident) {
		idx := strings.Index(line[start:], ident)
		if idx < 0 {
			break
		}
		pos := start + idx
		end := pos + len(ident)

		beforeOK := pos == 0 || !refactorIsIdentByte(line[pos-1])
		afterOK := end == len(line) || !refactorIsIdentByte(line[end])
		if beforeOK && afterOK {
			cols = append(cols, pos+1)
			start = end
		} else {
			start = pos + 1
		}
	}
	return cols
}

func refactorReplaceWholeWord(line, oldIdent, newIdent string) string {
	if oldIdent == "" || len(line) < len(oldIdent) {
		return line
	}
	var sb strings.Builder
	sb.Grow(len(line))
	start := 0
	for start < len(line) {
		idx := strings.Index(line[start:], oldIdent)
		if idx < 0 {
			sb.WriteString(line[start:])
			break
		}
		pos := start + idx
		end := pos + len(oldIdent)

		beforeOK := pos == 0 || !refactorIsIdentByte(line[pos-1])
		afterOK := end == len(line) || !refactorIsIdentByte(line[end])
		if beforeOK && afterOK {
			sb.WriteString(line[start:pos])
			sb.WriteString(newIdent)
			start = end
		} else {
			sb.WriteString(line[start : pos+1])
			start = pos + 1
		}
	}
	return sb.String()
}

var reRefactorDeclPrefix = regexp.MustCompile(
	`^(?:export\s+)?(?:default\s+)?(?:declare\s+)?(?:abstract\s+)?(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?` +
		`(?:func(?:\s*\([^)]*\))?|type|class|interface|enum|function|const|let|var|def|fn|struct|trait)\s+([A-Za-z_$][A-Za-z0-9_$]*)`,
)

func refactorIsDeclarationLine(trimmedLine, sym string) bool {
	if trimmedLine == "" || sym == "" {
		return false
	}
	m := reRefactorDeclPrefix.FindStringSubmatch(trimmedLine)
	if len(m) >= 2 && m[1] == sym {
		return true
	}
	return false
}

func refactorNormalizeRelPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = filepath.ToSlash(p)
	p = strings.TrimPrefix(p, "./")
	p = path.Clean(p)
	if p == "" || p == "." || strings.HasPrefix(p, "../") {
		return ""
	}
	return p
}

func refactorIsProtectedPath(relSlash string) bool {
	if config.IsProtectedPath(relSlash) {
		return true
	}
	for _, seg := range strings.Split(relSlash, "/") {
		if config.IsProtectedPath(seg) {
			return true
		}
	}
	return false
}

func refactorNodeFilePath(n GraphNode) string {
	if n.File != "" {
		return refactorNormalizeRelPath(n.File)
	}
	if n.Kind == "file" || n.Kind == "doc" || n.Kind == "schema" {
		return refactorNormalizeRelPath(n.ID)
	}
	return ""
}

func refactorComputeRisk(res SymbolRefactorPreview, subsystemCount int) (int, string) {
	level := "low"
	switch {
	case res.NameConflict || res.AffectedFiles >= 10 || res.TotalReferences >= 30:
		level = "high"
	case res.AffectedFiles >= 3 || res.TotalReferences >= 8:
		level = "medium"
	default:
		level = "low"
	}

	filePts := min(35, res.AffectedFiles*4)
	refPts := min(30, res.TotalReferences)
	blastPts := min(15, len(res.BlastRadiusFiles)*2)
	subsysPts := 0
	if subsystemCount > 1 {
		subsysPts = min(10, (subsystemCount-1)*5)
	}
	conflictPts := 0
	if res.NameConflict {
		conflictPts = 35
	}

	score := filePts + refPts + blastPts + subsysPts + conflictPts

	// Keep numeric RiskScore aligned with discrete RiskLevel tiers.
	switch level {
	case "high":
		if res.NameConflict && score < 80 {
			score = 80
		} else if score < 70 {
			score = 70
		}
	case "medium":
		if score < 35 {
			score = 35
		}
		if score > 69 {
			score = 69
		}
	case "low":
		if score > 34 {
			score = 34
		}
	}

	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}
	return score, level
}

func refactorBuildSummary(res SymbolRefactorPreview) string {
	var sb strings.Builder
	if res.NewName != "" {
		sb.WriteString(fmt.Sprintf("Refactoring-Vorschau %q → %q: ", res.Symbol, res.NewName))
	} else {
		sb.WriteString(fmt.Sprintf("Referenz-Analyse für %q: ", res.Symbol))
	}

	if res.TotalReferences == 0 && res.DefinedIn == "" {
		sb.WriteString("Symbol wurde im indexierten Repository nicht gefunden.")
		return sb.String()
	}

	if res.DefinedIn != "" {
		if res.DefinedLine > 0 {
			sb.WriteString(fmt.Sprintf("definiert in %s:%d (%s), ", res.DefinedIn, res.DefinedLine, res.Kind))
		} else {
			sb.WriteString(fmt.Sprintf("definiert in %s (%s), ", res.DefinedIn, res.Kind))
		}
	}

	sb.WriteString(fmt.Sprintf(
		"%d Referenz(en) in %d Datei(en) (%d Testdatei(en)), Blast-Radius %d Datei(en) — Risiko %s (%d/100).",
		res.TotalReferences,
		res.AffectedFiles,
		res.AffectedTestFiles,
		len(res.BlastRadiusFiles),
		strings.ToUpper(res.RiskLevel),
		res.RiskScore,
	))

	if res.NameConflict {
		sb.WriteString(" ACHTUNG: " + res.ConflictDetail)
	}
	return sb.String()
}
