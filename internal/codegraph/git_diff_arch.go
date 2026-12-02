package codegraph

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const archDiffGitTimeout = 10 * time.Second

var reArchDiffSafeGitRef = regexp.MustCompile(`^[A-Za-z0-9_./~^{}@:-]+$`)

type archDiffFileChange struct {
	relPath string
	status  string // "added", "modified", "deleted"
	lang    string
	kind    string
}

// ComputeGitArchDiff compares the live workspace against any Git ref (e.g. HEAD~1, main, v1.5.0)
// purely in-memory without modifying or checking out the working tree. It extracts per-file
// symbol, import, route, complexity, and cycle deltas and computes an overall architecture risk score.
func ComputeGitArchDiff(g *CodeGraphSummary, rootPath, baseRef string) (GitArchDiffReport, error) {
	reqRef := strings.TrimSpace(baseRef)
	if reqRef == "" {
		reqRef = "HEAD~1"
	}

	report := GitArchDiffReport{
		BaseRef:       reqRef,
		HeadRef:       "HEAD",
		NewRoutes:     []string{},
		RemovedRoutes: []string{},
		RiskLevel:     "low",
		RiskScore:     0,
		FileDeltas:    []ArchDiffFileDelta{},
	}

	cleanRoot := filepath.Clean(strings.TrimSpace(rootPath))
	if cleanRoot == "" || cleanRoot == "." {
		return report, errors.New("rootPath darf nicht leer sein")
	}
	if isProtectedCodegraphPath(cleanRoot) {
		return report, config.ErrProtectedPath
	}
	if err := archDiffValidateGitRef(reqRef); err != nil {
		return report, err
	}

	ctx, cancel := context.WithTimeout(context.Background(), archDiffGitTimeout)
	defer cancel()

	headOut, err := archDiffRunGit(ctx, cleanRoot, "rev-parse", "--short", "HEAD")
	if err != nil {
		return report, fmt.Errorf("HEAD konnte im Repository %s nicht aufgelöst werden: %w", cleanRoot, err)
	}
	headCommit := strings.TrimSpace(string(headOut))
	report.HeadCommit = headCommit

	effectiveRef := reqRef
	baseOut, err := archDiffRunGit(ctx, cleanRoot, "rev-parse", "--short", effectiveRef)
	if err != nil {
		// Fallback for single-commit repositories when comparing against HEAD~1.
		if effectiveRef == "HEAD~1" && archDiffCommitCount(ctx, cleanRoot) <= 1 {
			effectiveRef = "HEAD"
			report.BaseRef = "HEAD"
			report.BaseCommit = headCommit
		} else {
			return report, fmt.Errorf("Git-Referenz %q konnte nicht aufgelöst werden: %w", reqRef, err)
		}
	} else {
		report.BaseCommit = strings.TrimSpace(string(baseOut))
	}

	diffOut, err := archDiffRunGit(ctx, cleanRoot, "diff", "--name-status", effectiveRef, "--")
	if err != nil {
		return report, fmt.Errorf("git diff gegen %q fehlgeschlagen: %w", effectiveRef, err)
	}

	rawChanges := archDiffParseNameStatus(string(diffOut))

	// Include untracked source files when diffing against HEAD or HEAD~1.
	if effectiveRef == "HEAD" || effectiveRef == "HEAD~1" {
		if untrackedOut, uErr := archDiffRunGit(ctx, cleanRoot, "ls-files", "--others", "--exclude-standard"); uErr == nil {
			for _, line := range strings.Split(string(untrackedOut), "\n") {
				rel := archDiffNormalizePath(line)
				if rel == "" {
					continue
				}
				if _, exists := rawChanges[rel]; !exists {
					rawChanges[rel] = "added"
				}
			}
		}
	}

	ignores := loadIgnoreMatcher(cleanRoot)
	changes := make([]archDiffFileChange, 0, len(rawChanges))
	for rel, status := range rawChanges {
		lang, kind, ok := archDiffFilterSourceFile(rel, ignores)
		if !ok {
			continue
		}
		changes = append(changes, archDiffFileChange{
			relPath: rel,
			status:  status,
			lang:    lang,
			kind:    kind,
		})
	}
	sort.Slice(changes, func(i, j int) bool {
		return changes[i].relPath < changes[j].relPath
	})

	if len(changes) == 0 {
		report.Summary = fmt.Sprintf(
			"Keine strukturellen Architektur-Änderungen gegenüber %s (%s) erkannt.",
			report.BaseRef, report.BaseCommit,
		)
		return report, nil
	}

	nodeByFile, maxGraphPR := archDiffIndexGraphNodes(g)
	baseRouteSet := make(map[string]struct{})
	currRouteSet := make(map[string]struct{})
	baseParsedByFile := make(map[string]*parsedFile, len(changes))
	statusByFile := make(map[string]string, len(changes))

	basePaths := make([]string, 0, len(changes))
	for _, ch := range changes {
		if ch.status == "modified" || ch.status == "deleted" {
			basePaths = append(basePaths, ch.relPath)
		}
	}
	baseBlobs := archDiffBatchReadBaseFiles(ctx, cleanRoot, effectiveRef, basePaths)

	positiveComplexitySpikes := 0

	for _, ch := range changes {
		absPath := filepath.Join(cleanRoot, filepath.FromSlash(ch.relPath))
		var basePF, currPF *parsedFile

		if ch.status == "modified" || ch.status == "deleted" {
			if baseRaw, ok := baseBlobs[ch.relPath]; ok && len(baseRaw) <= maxFileBytes && !isLikelyBinary(baseRaw) {
				basePF = parseSourceFile(absPath, ch.relPath, ch.lang, ch.kind, baseRaw)
			}
		}
		if ch.status == "added" || ch.status == "modified" {
			if currRaw, readErr := os.ReadFile(absPath); readErr == nil {
				if len(currRaw) <= maxFileBytes && !isLikelyBinary(currRaw) {
					currPF = parseSourceFile(absPath, ch.relPath, ch.lang, ch.kind, currRaw)
				}
			}
		}

		// Skip generic non-schema JSON/YAML or binary files ignored by parseSourceFile.
		if basePF == nil && currPF == nil {
			continue
		}

		baseParsedByFile[ch.relPath] = basePF
		statusByFile[ch.relPath] = ch.status

		baseSyms := archDiffExtractSymbols(basePF)
		currSyms := archDiffExtractSymbols(currPF)
		addedSyms := archDiffStringSetDiff(currSyms, baseSyms)
		removedSyms := archDiffStringSetDiff(baseSyms, currSyms)

		baseImps := archDiffExtractImports(basePF)
		currImps := archDiffExtractImports(currPF)
		addedImps := archDiffStringSetDiff(currImps, baseImps)
		removedImps := archDiffStringSetDiff(baseImps, currImps)

		for _, r := range archDiffExtractRoutes(basePF) {
			baseRouteSet[r] = struct{}{}
		}
		for _, r := range archDiffExtractRoutes(currPF) {
			currRouteSet[r] = struct{}{}
		}

		compBefore := 0
		if basePF != nil {
			compBefore = basePF.Complexity
		}
		compAfter := 0
		if currPF != nil {
			compAfter = currPF.Complexity
		}
		compDelta := compAfter - compBefore
		if compDelta > 0 {
			positiveComplexitySpikes += compDelta
		}

		subsystem := computeSubsystem(ch.relPath)
		pageRank := 0.0
		if currPF != nil && currPF.Subsystem != "" {
			subsystem = currPF.Subsystem
		} else if basePF != nil && basePF.Subsystem != "" {
			subsystem = basePF.Subsystem
		}
		if node, ok := nodeByFile[ch.relPath]; ok {
			pageRank = node.PageRank
			if node.Subsystem != "" {
				subsystem = node.Subsystem
			}
		}

		delta := ArchDiffFileDelta{
			File:             ch.relPath,
			Status:           ch.status,
			Subsystem:        subsystem,
			ComplexityBefore: compBefore,
			ComplexityAfter:  compAfter,
			ComplexityDelta:  compDelta,
			AddedSymbols:     addedSyms,
			RemovedSymbols:   removedSyms,
			AddedImports:     addedImps,
			RemovedImports:   removedImps,
			PageRank:         pageRank,
		}
		report.FileDeltas = append(report.FileDeltas, delta)

		report.ChangedFiles++
		switch ch.status {
		case "added":
			report.AddedFiles++
		case "modified":
			report.ModifiedFiles++
		case "deleted":
			report.DeletedFiles++
		}
		report.AddedSymbols += len(addedSyms)
		report.RemovedSymbols += len(removedSyms)
		report.AddedEdges += len(addedImps)
		report.RemovedEdges += len(removedImps)
		report.ComplexityDelta += compDelta
	}

	if report.ChangedFiles == 0 {
		report.Summary = fmt.Sprintf(
			"Keine strukturellen Architektur-Änderungen gegenüber %s (%s) erkannt.",
			report.BaseRef, report.BaseCommit,
		)
		return report, nil
	}

	report.NewRoutes = archDiffMapDiffSorted(currRouteSet, baseRouteSet)
	report.RemovedRoutes = archDiffMapDiffSorted(baseRouteSet, currRouteSet)

	// Estimate introduced and resolved circular dependencies touching changed files.
	report.NewCycles, report.ResolvedCycles = archDiffEstimateCycleDelta(g, cleanRoot, statusByFile, baseParsedByFile)

	// Deterministic ordering: highest architectural centrality / impact first.
	sort.Slice(report.FileDeltas, func(i, j int) bool {
		if report.FileDeltas[i].PageRank != report.FileDeltas[j].PageRank {
			return report.FileDeltas[i].PageRank > report.FileDeltas[j].PageRank
		}
		absI := archDiffAbsInt(report.FileDeltas[i].ComplexityDelta)
		absJ := archDiffAbsInt(report.FileDeltas[j].ComplexityDelta)
		if absI != absJ {
			return absI > absJ
		}
		symI := len(report.FileDeltas[i].AddedSymbols) + len(report.FileDeltas[i].RemovedSymbols)
		symJ := len(report.FileDeltas[j].AddedSymbols) + len(report.FileDeltas[j].RemovedSymbols)
		if symI != symJ {
			return symI > symJ
		}
		return report.FileDeltas[i].File < report.FileDeltas[j].File
	})

	report.RiskScore, report.RiskLevel = archDiffComputeRisk(report, maxGraphPR, positiveComplexitySpikes)
	report.Summary = archDiffBuildSummary(report)
	return report, nil
}

func archDiffValidateGitRef(ref string) error {
	if ref == "" {
		return errors.New("Git-Referenz darf nicht leer sein")
	}
	if strings.HasPrefix(ref, "-") {
		return fmt.Errorf("ungültige Git-Referenz %q: darf nicht mit '-' beginnen", ref)
	}
	if strings.Contains(ref, "..") || strings.Contains(ref, "//") || strings.HasPrefix(ref, "/") || strings.HasSuffix(ref, "/") {
		return fmt.Errorf("ungültige Git-Referenz %q: Pfad-Traversal oder ungültige Trennzeichen nicht erlaubt", ref)
	}
	if !reArchDiffSafeGitRef.MatchString(ref) {
		return fmt.Errorf("ungültige Git-Referenz %q: enthält unerlaubte Zeichen", ref)
	}
	return nil
}

func archDiffGitEnv() []string {
	return append(os.Environ(),
		"LC_ALL=C",
		"LANGUAGE=C",
		"GIT_TERMINAL_PROMPT=0",
	)
}

func archDiffRunGit(ctx context.Context, rootPath string, args ...string) ([]byte, error) {
	fullArgs := make([]string, 0, len(args)+4)
	fullArgs = append(fullArgs, "-C", rootPath, "-c", "core.quotepath=false")
	fullArgs = append(fullArgs, args...)
	cmd := exec.CommandContext(ctx, "git", fullArgs...)
	cmd.Stdin = strings.NewReader("")
	cmd.Env = archDiffGitEnv()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		errMsg := strings.TrimSpace(stderr.String())
		if errMsg != "" {
			return nil, fmt.Errorf("%w (%s)", err, errMsg)
		}
		return nil, err
	}
	return out, nil
}

// archDiffBatchReadBaseFiles fetches all modified/deleted base blobs at effectiveRef in a single
// `git cat-file --batch` invocation instead of N+1 `git show` subprocesses.
func archDiffBatchReadBaseFiles(ctx context.Context, rootPath, effectiveRef string, relPaths []string) map[string][]byte {
	result := make(map[string][]byte, len(relPaths))
	if len(relPaths) == 0 {
		return result
	}

	var stdinBuf bytes.Buffer
	for _, rel := range relPaths {
		stdinBuf.WriteString(effectiveRef)
		stdinBuf.WriteByte(':')
		stdinBuf.WriteString(rel)
		stdinBuf.WriteByte('\n')
	}

	cmd := exec.CommandContext(ctx, "git", "-C", rootPath, "-c", "core.quotepath=false", "cat-file", "--batch")
	cmd.Env = archDiffGitEnv()
	cmd.Stdin = &stdinBuf
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		// Fallback to individual git show calls only if batch unexpectedly fails.
		for _, rel := range relPaths {
			if raw, showErr := archDiffRunGit(ctx, rootPath, "show", effectiveRef+":"+rel); showErr == nil {
				result[rel] = raw
			}
		}
		return result
	}

	br := bufio.NewReader(&stdout)
	for _, rel := range relPaths {
		headerLine, err := br.ReadString('\n')
		if err != nil {
			break
		}
		header := strings.TrimRight(headerLine, "\r\n")
		if strings.HasSuffix(header, " missing") || strings.HasSuffix(header, " ambiguous") {
			continue
		}
		parts := strings.Fields(header)
		if len(parts) < 3 {
			continue
		}
		objType := parts[1]
		size, parseErr := strconv.ParseInt(parts[2], 10, 64)
		if parseErr != nil || size < 0 {
			continue
		}
		if objType != "blob" || size > maxFileBytes {
			// Drain blob content + trailing LF to stay aligned with subsequent batch entries.
			if _, drainErr := io.CopyN(io.Discard, br, size+1); drainErr != nil {
				break
			}
			continue
		}
		buf := make([]byte, size)
		if _, readErr := io.ReadFull(br, buf); readErr != nil {
			break
		}
		// Consume single trailing newline emitted by git cat-file --batch after each object.
		if _, lfErr := br.ReadByte(); lfErr != nil && lfErr != io.EOF {
			break
		}
		result[rel] = buf
	}
	return result
}

func archDiffCommitCount(ctx context.Context, rootPath string) int {
	out, err := archDiffRunGit(ctx, rootPath, "rev-list", "--count", "HEAD")
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0
	}
	return n
}

func archDiffParseNameStatus(raw string) map[string]string {
	out := make(map[string]string)
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) < 2 {
			continue
		}
		code := strings.TrimSpace(fields[0])
		if code == "" {
			continue
		}
		switch code[0] {
		case 'A':
			if p := archDiffNormalizePath(fields[1]); p != "" {
				out[p] = "added"
			}
		case 'M', 'T', 'U':
			if p := archDiffNormalizePath(fields[1]); p != "" {
				out[p] = "modified"
			}
		case 'D':
			if p := archDiffNormalizePath(fields[1]); p != "" {
				out[p] = "deleted"
			}
		case 'R':
			if len(fields) >= 3 {
				oldP := archDiffNormalizePath(fields[1])
				newP := archDiffNormalizePath(fields[2])
				if oldP != "" && oldP == newP {
					out[newP] = "modified"
				} else {
					if oldP != "" {
						out[oldP] = "deleted"
					}
					if newP != "" {
						out[newP] = "added"
					}
				}
			}
		case 'C':
			if len(fields) >= 3 {
				if newP := archDiffNormalizePath(fields[2]); newP != "" {
					out[newP] = "added"
				}
			}
		}
	}
	return out
}

func archDiffNormalizePath(raw string) string {
	p := strings.TrimSpace(raw)
	p = strings.Trim(p, `"`)
	p = filepath.ToSlash(p)
	p = strings.TrimPrefix(p, "./")
	p = path.Clean(p)
	if p == "" || p == "." || strings.HasPrefix(p, "../") || strings.HasSuffix(p, "/") {
		return ""
	}
	return p
}

func archDiffFilterSourceFile(relSlash string, ignores *ignoreMatcher) (lang, kind string, ok bool) {
	if relSlash == "" {
		return "", "", false
	}
	if config.IsProtectedPath(relSlash) {
		return "", "", false
	}

	segments := strings.Split(relSlash, "/")
	for i, seg := range segments {
		if config.IsProtectedPath(seg) {
			return "", "", false
		}
		if i < len(segments)-1 {
			if defaultSkipDirs[seg] || defaultSkipDirs[strings.ToLower(seg)] {
				return "", "", false
			}
		}
	}

	base := path.Base(relSlash)
	lowerBase := strings.ToLower(base)
	if skipFileNames[lowerBase] {
		return "", "", false
	}
	if strings.HasSuffix(lowerBase, ".min.js") ||
		strings.HasSuffix(lowerBase, ".min.css") ||
		strings.HasSuffix(lowerBase, ".map") {
		return "", "", false
	}
	if ignores != nil && ignores.Match(relSlash, false) {
		return "", "", false
	}

	ext := strings.ToLower(path.Ext(base))
	if binaryExtensions[ext] {
		return "", "", false
	}

	lang, kind, supported := detectLanguage(relSlash, ext)
	if !supported {
		return "", "", false
	}
	return lang, kind, true
}

func archDiffIndexGraphNodes(g *CodeGraphSummary) (map[string]GraphNode, float64) {
	byFile := make(map[string]GraphNode)
	maxPR := 0.0
	if g == nil {
		return byFile, maxPR
	}
	for _, n := range g.Nodes {
		if n.PageRank > maxPR {
			maxPR = n.PageRank
		}
		if n.Kind == "route" || n.Kind == "package" {
			continue
		}
		if normID := archDiffNormalizePath(n.ID); normID != "" {
			byFile[normID] = n
		}
		if normFile := archDiffNormalizePath(n.File); normFile != "" {
			if _, exists := byFile[normFile]; !exists || n.Kind == "file" {
				byFile[normFile] = n
			}
		}
	}
	return byFile, maxPR
}

func archDiffExtractSymbols(pf *parsedFile) []string {
	if pf == nil {
		return []string{}
	}
	seen := make(map[string]struct{}, len(pf.SymbolDefs)+len(pf.Symbols))
	out := make([]string, 0, len(pf.SymbolDefs)+len(pf.Symbols))
	add := func(s string) {
		s = strings.TrimSpace(s)
		if s == "" {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	for _, sd := range pf.SymbolDefs {
		name := strings.TrimSpace(sd.Name)
		if name == "" {
			continue
		}
		if recv := strings.TrimSpace(sd.Receiver); recv != "" {
			add(recv + "." + name)
		} else {
			add(name)
		}
	}
	for _, s := range pf.Symbols {
		add(s)
	}
	sort.Strings(out)
	return out
}

func archDiffExtractImports(pf *parsedFile) []string {
	if pf == nil || len(pf.Imports) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(pf.Imports))
	out := make([]string, 0, len(pf.Imports))
	for _, imp := range pf.Imports {
		imp = strings.TrimSpace(imp)
		if imp == "" {
			continue
		}
		if _, ok := seen[imp]; ok {
			continue
		}
		seen[imp] = struct{}{}
		out = append(out, imp)
	}
	sort.Strings(out)
	return out
}

func archDiffExtractRoutes(pf *parsedFile) []string {
	if pf == nil || len(pf.Routes) == 0 {
		return []string{}
	}
	seen := make(map[string]struct{}, len(pf.Routes))
	out := make([]string, 0, len(pf.Routes))
	for _, r := range pf.Routes {
		id := strings.TrimPrefix(formatRouteID(r.Method, r.Path), "route:")
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func archDiffStringSetDiff(a, b []string) []string {
	bSet := make(map[string]struct{}, len(b))
	for _, item := range b {
		bSet[item] = struct{}{}
	}
	diff := make([]string, 0)
	for _, item := range a {
		if _, ok := bSet[item]; !ok {
			diff = append(diff, item)
		}
	}
	sort.Strings(diff)
	return diff
}

func archDiffMapDiffSorted(a, b map[string]struct{}) []string {
	diff := make([]string, 0)
	for item := range a {
		if _, ok := b[item]; !ok {
			diff = append(diff, item)
		}
	}
	sort.Strings(diff)
	return diff
}

func archDiffEstimateCycleDelta(
	g *CodeGraphSummary,
	rootPath string,
	statusByFile map[string]string,
	baseParsedByFile map[string]*parsedFile,
) (newCycles, resolvedCycles int) {
	if g == nil || len(g.Nodes) == 0 || len(statusByFile) == 0 {
		return 0, 0
	}

	// Build a set of changed node IDs (files and their Go package nodes) to scope cycle comparison.
	touchedIDs := make(map[string]bool, len(statusByFile)*2)
	for rel := range statusByFile {
		touchedIDs[rel] = true
		dir := path.Dir(rel)
		if dir == "." {
			touchedIDs["pkg:."] = true
		} else {
			touchedIDs["pkg:"+dir] = true
		}
	}

	currCycles := DetectCycles(g)
	currSigSet := make(map[string]bool, len(currCycles))
	for _, c := range currCycles {
		if archDiffCycleTouchesAny(c.Nodes, touchedIDs) {
			currSigSet[strings.Join(c.Nodes, "\x00")] = true
		}
	}

	// Build a lightweight simulated base graph by replacing outgoing import edges of changed files.
	goModule := readGoModulePath(rootPath)
	simNodeMap := make(map[string]GraphNode, len(g.Nodes)+len(statusByFile))
	fileSet := make(map[string]*parsedFile, len(g.Nodes))

	for _, n := range g.Nodes {
		if statusByFile[n.ID] == "added" || (n.File != "" && statusByFile[n.File] == "added") {
			continue
		}
		simNodeMap[n.ID] = n
		if n.File != "" && n.Kind != "route" && n.Kind != "package" {
			fileSet[n.File] = &parsedFile{RelPath: n.File, Language: n.Language}
		}
	}
	// Restore deleted files from base parse so resolved cycles involving deleted files are captured.
	for rel, status := range statusByFile {
		if status != "deleted" {
			continue
		}
		pf := baseParsedByFile[rel]
		if pf == nil {
			continue
		}
		simNodeMap[rel] = GraphNode{
			ID:        rel,
			Label:     path.Base(rel),
			Kind:      pf.Kind,
			Language:  pf.Language,
			File:      rel,
			Subsystem: pf.Subsystem,
		}
		fileSet[rel] = pf
		if pf.Language == "go" && pf.PackageDir != "" {
			pkgID := "pkg:" + pf.PackageDir
			if _, exists := simNodeMap[pkgID]; !exists {
				simNodeMap[pkgID] = GraphNode{
					ID:        pkgID,
					Label:     pf.PackageDir,
					Kind:      "package",
					Language:  "go",
					Subsystem: pf.Subsystem,
				}
			}
		}
	}

	simEdges := make([]GraphEdge, 0, len(g.Edges))
	for _, e := range g.Edges {
		if _, ok := simNodeMap[e.From]; !ok {
			continue
		}
		if _, ok := simNodeMap[e.To]; !ok {
			continue
		}
		// Drop current IMPORTS edges for modified files; we'll re-add their base IMPORTS below.
		if e.Relation == "IMPORTS" && statusByFile[e.From] == "modified" {
			continue
		}
		simEdges = append(simEdges, e)
	}

	// Inject base IMPORTS edges for modified and deleted files.
	for rel, status := range statusByFile {
		if status != "modified" && status != "deleted" {
			continue
		}
		pf := baseParsedByFile[rel]
		if pf == nil {
			continue
		}
		for _, imp := range pf.Imports {
			target := archDiffResolveImportTarget(pf, imp, goModule, fileSet, simNodeMap)
			if target != "" && target != rel {
				simEdges = append(simEdges, GraphEdge{
					From:       rel,
					To:         target,
					Relation:   "IMPORTS",
					Confidence: "EXTRACTED",
				})
			}
		}
	}

	simNodes := make([]GraphNode, 0, len(simNodeMap))
	for _, n := range simNodeMap {
		simNodes = append(simNodes, n)
	}
	baseCycles := DetectCycles(&CodeGraphSummary{
		Nodes: simNodes,
		Edges: simEdges,
	})
	baseSigSet := make(map[string]bool, len(baseCycles))
	for _, c := range baseCycles {
		if archDiffCycleTouchesAny(c.Nodes, touchedIDs) {
			baseSigSet[strings.Join(c.Nodes, "\x00")] = true
		}
	}

	for sig := range currSigSet {
		if !baseSigSet[sig] {
			newCycles++
		}
	}
	for sig := range baseSigSet {
		if !currSigSet[sig] {
			resolvedCycles++
		}
	}
	return newCycles, resolvedCycles
}

func archDiffCycleTouchesAny(nodes []string, touched map[string]bool) bool {
	for _, id := range nodes {
		if touched[id] {
			return true
		}
	}
	return false
}

func archDiffResolveImportTarget(
	pf *parsedFile,
	imp, goModule string,
	fileSet map[string]*parsedFile,
	nodeMap map[string]GraphNode,
) string {
	switch pf.Language {
	case "go":
		if goModule == "" {
			return ""
		}
		var targetDir string
		if imp == goModule {
			targetDir = "."
		} else if strings.HasPrefix(imp, goModule+"/") {
			targetDir = strings.TrimPrefix(imp, goModule+"/")
		} else {
			return ""
		}
		pkgID := "pkg:" + targetDir
		if _, ok := nodeMap[pkgID]; ok {
			return pkgID
		}
	case "typescript", "javascript":
		if target := resolveTSImport(pf.RelPath, imp, fileSet); target != "" {
			if _, ok := nodeMap[target]; ok {
				return target
			}
		}
	case "python":
		if target := resolvePythonImport(pf.RelPath, imp, fileSet); target != "" {
			if _, ok := nodeMap[target]; ok {
				return target
			}
		}
	case "rust":
		if target := resolveRustImport(pf.RelPath, imp, fileSet); target != "" {
			if _, ok := nodeMap[target]; ok {
				return target
			}
		}
	}
	return ""
}

func archDiffComputeRisk(report GitArchDiffReport, maxGraphPR float64, positiveComplexitySpikes int) (int, string) {
	// 1. High-PageRank centrality risk (up to 25 pts)
	centralityPts := 0
	for _, fd := range report.FileDeltas {
		if fd.PageRank <= 0 {
			continue
		}
		if maxGraphPR > 0 {
			ratio := fd.PageRank / maxGraphPR
			if ratio >= 0.75 {
				centralityPts += 12
			} else if ratio >= 0.4 {
				centralityPts += 6
			} else if ratio >= 0.2 {
				centralityPts += 3
			}
		} else if fd.PageRank >= 0.05 {
			centralityPts += 8
		}
	}
	centralityPts = min(25, centralityPts)

	// 2. Removed symbols risk (potential breaking changes, up to 25 pts)
	removedSymPts := min(25, report.RemovedSymbols*5)

	// 3. Complexity growth risk (up to 20 pts)
	compGrowth := max(report.ComplexityDelta, positiveComplexitySpikes)
	compPts := 0
	if compGrowth > 0 {
		compPts = min(20, int(math.Round(float64(compGrowth)*1.5)))
	}

	// 4. New dependency cycles risk (up to 20 pts)
	cyclePts := min(20, report.NewCycles*15)

	// 5. Removed API routes risk (breaking contract changes, up to 25 pts)
	routePts := min(25, len(report.RemovedRoutes)*12)

	// 6. Change breadth & deletions (up to 15 pts)
	breadthPts := min(10, report.ChangedFiles*2) + min(10, report.DeletedFiles*4)
	breadthPts = min(15, breadthPts)

	score := centralityPts + removedSymPts + compPts + cyclePts + routePts + breadthPts
	if score < 0 {
		score = 0
	}
	if score > 100 {
		score = 100
	}

	level := "low"
	switch {
	case score >= 65:
		level = "high"
	case score >= 30:
		level = "medium"
	default:
		level = "low"
	}
	return score, level
}

func archDiffBuildSummary(report GitArchDiffReport) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf(
		"Architektur-Diff gegen %s (%s → %s): %d Datei(en) geändert (%d neu, %d modifiziert, %d gelöscht), +%d/-%d Symbole, +%d/-%d Imports, Komplexitäts-Delta %+d — Risiko %s (%d/100).",
		report.BaseRef,
		report.BaseCommit,
		report.HeadCommit,
		report.ChangedFiles,
		report.AddedFiles,
		report.ModifiedFiles,
		report.DeletedFiles,
		report.AddedSymbols,
		report.RemovedSymbols,
		report.AddedEdges,
		report.RemovedEdges,
		report.ComplexityDelta,
		strings.ToUpper(report.RiskLevel),
		report.RiskScore,
	))
	if len(report.NewRoutes) > 0 || len(report.RemovedRoutes) > 0 {
		sb.WriteString(fmt.Sprintf(" API-Routen: +%d neu, -%d entfernt.", len(report.NewRoutes), len(report.RemovedRoutes)))
	}
	if report.NewCycles > 0 || report.ResolvedCycles > 0 {
		sb.WriteString(fmt.Sprintf(" Zyklen: +%d neu, -%d aufgelöst.", report.NewCycles, report.ResolvedCycles))
	}
	return sb.String()
}

func archDiffAbsInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
