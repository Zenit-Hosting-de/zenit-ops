package codegraph

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const contractMaxReadBytes = 512 * 1024

var (
	// Matches quoted or template-literal API URLs starting with /api/, including query strings and ${...} expressions.
	reContractAPIURL = regexp.MustCompile("['\"`](/api/[^'\"`\\s\\r\\n]+)['\"`]")
	// Matches HTTP client calls with explicit verb on the same line, e.g. http.get<T>('/api/...') or .post(`/api/...`).
	reContractHTTPMethod = regexp.MustCompile(`(?i)\b(?:http|client|axios|api)\s*\.\s*(get|post|put|patch|delete|head|options)\b`)
	// Matches fetch(..., { method: 'POST' }) style verb declarations.
	reContractFetchMethod = regexp.MustCompile(`(?i)\bmethod\s*:\s*['"](GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)['"]`)
	// Matches trailing query-string template variables appended directly to a segment, e.g. /api/fs/browse${q} or ${qs}.
	reContractTrailingQueryVar = regexp.MustCompile(`([A-Za-z0-9_-])\$\{(?:q|qs|query|queryString|params|search|suffix)[^}]*\}$`)
)

type contractBackendRoute struct {
	nodeID       string
	method       string
	rawPath      string
	normPath     string
	displayRoute string
	file         string
	line         int
	handler      string
	isPrefixPath bool
}

type contractFrontendCall struct {
	frontendFile string
	method       string // optional inferred method ("" if unknown)
	rawURL       string
	normPath     string
}

// AnalyzeContractDrift detects alignment, broken frontend API calls, and unused backend routes
// between Frontend TS/JS callers and Backend HTTP route nodes in a Code Knowledge Graph.
func AnalyzeContractDrift(g *CodeGraphSummary, rootPath string) ContractDriftReport {
	report := ContractDriftReport{
		CoveragePercent:  100,
		HealthGrade:      "A",
		BrokenCalls:      []ContractLink{},
		UnusedRoutes:     []ContractLink{},
		MatchedContracts: []ContractLink{},
	}

	if g == nil || len(g.Nodes) == 0 {
		report.Summary = "Keine Backend-Routen oder Frontend-API-Aufrufe im Code-Graph vorhanden."
		return report
	}

	effectiveRoot := strings.TrimSpace(rootPath)
	if effectiveRoot == "" {
		effectiveRoot = strings.TrimSpace(g.RootPath)
	}
	if effectiveRoot != "" {
		effectiveRoot = filepath.Clean(effectiveRoot)
		if config.IsProtectedClaudePath(effectiveRoot) {
			effectiveRoot = ""
		}
	}

	nodeByID := make(map[string]GraphNode, len(g.Nodes))
	for _, n := range g.Nodes {
		nodeByID[n.ID] = n
	}

	// 1. Collect all non-UI backend HTTP route nodes.
	allHTTPRoutes := make([]contractBackendRoute, 0)
	hasAPIPrefixRoutes := false
	for _, n := range g.Nodes {
		br, ok := contractParseBackendRoute(n)
		if !ok {
			continue
		}
		if strings.HasPrefix(br.normPath, "/api/") {
			hasAPIPrefixRoutes = true
		}
		allHTTPRoutes = append(allHTTPRoutes, br)
	}

	backendRoutes := make([]contractBackendRoute, 0, len(allHTTPRoutes))
	backendByNodeID := make(map[string]contractBackendRoute, len(allHTTPRoutes))
	for _, br := range allHTTPRoutes {
		if hasAPIPrefixRoutes && !strings.HasPrefix(br.normPath, "/api/") {
			// Skip non-API static/root handlers when the repository defines /api/... routes.
			continue
		}
		if !hasAPIPrefixRoutes && (br.normPath == "/" || br.normPath == "") {
			continue
		}
		backendRoutes = append(backendRoutes, br)
		backendByNodeID[br.nodeID] = br
	}

	sort.Slice(backendRoutes, func(i, j int) bool {
		if backendRoutes[i].normPath != backendRoutes[j].normPath {
			return backendRoutes[i].normPath < backendRoutes[j].normPath
		}
		if backendRoutes[i].method != backendRoutes[j].method {
			return backendRoutes[i].method < backendRoutes[j].method
		}
		return backendRoutes[i].nodeID < backendRoutes[j].nodeID
	})

	// 2. Collect Frontend API calls from:
	//    (a) Existing CALLS / REFERENCES edges from TS/JS frontend files -> backend route nodes
	//    (b) Lightweight direct scan of TS/JS files inside rootPath so broken calls without edges are caught.
	type callKey struct {
		file     string
		normPath string
		method   string
	}
	callMap := make(map[callKey]contractFrontendCall)
	hasFileDirectScan := make(map[string]bool)

	addCall := func(c contractFrontendCall) {
		if c.frontendFile == "" || c.normPath == "" {
			return
		}
		k := callKey{file: c.frontendFile, normPath: c.normPath, method: c.method}
		if _, exists := callMap[k]; !exists {
			callMap[k] = c
		}
	}

	// Source B first (direct file scan gives exact URL + optional HTTP method, including broken routes).
	if effectiveRoot != "" {
		for _, n := range g.Nodes {
			if !contractIsFrontendFileNode(n) {
				continue
			}
			relFile := contractNodeFilePath(n)
			if relFile == "" || isTestFile(relFile) || config.IsProtectedClaudePath(relFile) {
				continue
			}
			raw, ok := contractReadSafeFile(effectiveRoot, relFile)
			if !ok {
				continue
			}
			hasFileDirectScan[relFile] = true
			for _, extracted := range contractExtractFrontendCalls(relFile, raw) {
				addCall(extracted)
			}
		}
	}

	// Source A: Existing graph edges (CALLS / REFERENCES from TS/JS frontend files -> route nodes).
	// Covers synthetic graphs, federated graphs, or files where disk scan wasn't available.
	for _, e := range g.Edges {
		if e.Relation != "CALLS" && e.Relation != "REFERENCES" {
			continue
		}
		fromNode, okFrom := nodeByID[e.From]
		if !okFrom || !contractIsFrontendFileNode(fromNode) {
			continue
		}
		relFile := contractNodeFilePath(fromNode)
		if relFile == "" || isTestFile(relFile) || config.IsProtectedClaudePath(relFile) {
			continue
		}
		br, okRoute := backendByNodeID[e.To]
		if !okRoute {
			continue
		}
		// If direct scan already captured a call for this file+normPath (possibly with method), avoid creating a duplicate untyped call.
		if hasFileDirectScan[relFile] {
			alreadyCovered := false
			for k := range callMap {
				if k.file == relFile && contractPathsMatch(k.normPath, br) {
					alreadyCovered = true
					break
				}
			}
			if alreadyCovered {
				continue
			}
		}
		addCall(contractFrontendCall{
			frontendFile: relFile,
			method:       br.method,
			rawURL:       br.rawPath,
			normPath:     br.normPath,
		})
	}

	// Deduplicate untyped calls when a typed call exists for the exact same (file, normPath).
	typedPairs := make(map[string]bool)
	for k := range callMap {
		if k.method != "" {
			typedPairs[k.file+"\x00"+k.normPath] = true
		}
	}
	frontendCalls := make([]contractFrontendCall, 0, len(callMap))
	for k, c := range callMap {
		if k.method == "" && typedPairs[k.file+"\x00"+k.normPath] {
			continue
		}
		frontendCalls = append(frontendCalls, c)
	}
	sort.Slice(frontendCalls, func(i, j int) bool {
		if frontendCalls[i].frontendFile != frontendCalls[j].frontendFile {
			return frontendCalls[i].frontendFile < frontendCalls[j].frontendFile
		}
		if frontendCalls[i].normPath != frontendCalls[j].normPath {
			return frontendCalls[i].normPath < frontendCalls[j].normPath
		}
		return frontendCalls[i].method < frontendCalls[j].method
	})

	// 3. Match every Frontend API call against normalized backend route templates.
	matchedBackendIDs := make(map[string]bool, len(backendRoutes))
	type matchKey struct {
		frontendFile string
		callRoute    string
		backendID    string
	}
	seenMatches := make(map[matchKey]bool)

	for _, call := range frontendCalls {
		matches := contractFindMatchingRoutes(call, backendRoutes)
		if len(matches) == 0 {
			report.BrokenCalls = append(report.BrokenCalls, ContractLink{
				Status:       "broken_frontend_call",
				Method:       call.method,
				Route:        call.normPath,
				FrontendFile: call.frontendFile,
				Detail:       fmt.Sprintf("Frontend-Aufruf %s in %s passt zu keiner registrierten Backend-Route.", call.normPath, call.frontendFile),
			})
			continue
		}

		for _, br := range matches {
			matchedBackendIDs[br.nodeID] = true
			mk := matchKey{
				frontendFile: call.frontendFile,
				callRoute:    call.normPath,
				backendID:    br.nodeID,
			}
			if seenMatches[mk] {
				continue
			}
			seenMatches[mk] = true
			report.MatchedContracts = append(report.MatchedContracts, ContractLink{
				Status:       "matched",
				Method:       br.method,
				Route:        call.normPath,
				FrontendFile: call.frontendFile,
				BackendRoute: br.displayRoute,
				BackendFile:  br.file,
				BackendLine:  br.line,
				Handler:      br.handler,
				Detail:       fmt.Sprintf("Vertrag aktiv: %s → %s (%s)", call.frontendFile, br.displayRoute, br.file),
			})
		}
	}

	// 4. Identify unused backend routes (0 matched frontend callers).
	for _, br := range backendRoutes {
		if matchedBackendIDs[br.nodeID] {
			continue
		}
		report.UnusedRoutes = append(report.UnusedRoutes, ContractLink{
			Status:       "unused_backend_route",
			Method:       br.method,
			Route:        br.rawPath,
			BackendRoute: br.displayRoute,
			BackendFile:  br.file,
			BackendLine:  br.line,
			Handler:      br.handler,
			Detail:       fmt.Sprintf("Backend-Route %s hat keinen erkannten Frontend-Aufrufer.", br.displayRoute),
		})
	}

	sort.Slice(report.BrokenCalls, func(i, j int) bool {
		if report.BrokenCalls[i].FrontendFile != report.BrokenCalls[j].FrontendFile {
			return report.BrokenCalls[i].FrontendFile < report.BrokenCalls[j].FrontendFile
		}
		if report.BrokenCalls[i].Route != report.BrokenCalls[j].Route {
			return report.BrokenCalls[i].Route < report.BrokenCalls[j].Route
		}
		return report.BrokenCalls[i].Method < report.BrokenCalls[j].Method
	})

	sort.Slice(report.UnusedRoutes, func(i, j int) bool {
		if report.UnusedRoutes[i].BackendFile != report.UnusedRoutes[j].BackendFile {
			return report.UnusedRoutes[i].BackendFile < report.UnusedRoutes[j].BackendFile
		}
		if report.UnusedRoutes[i].BackendLine != report.UnusedRoutes[j].BackendLine {
			return report.UnusedRoutes[i].BackendLine < report.UnusedRoutes[j].BackendLine
		}
		if report.UnusedRoutes[i].Route != report.UnusedRoutes[j].Route {
			return report.UnusedRoutes[i].Route < report.UnusedRoutes[j].Route
		}
		return report.UnusedRoutes[i].Method < report.UnusedRoutes[j].Method
	})

	sort.Slice(report.MatchedContracts, func(i, j int) bool {
		if report.MatchedContracts[i].FrontendFile != report.MatchedContracts[j].FrontendFile {
			return report.MatchedContracts[i].FrontendFile < report.MatchedContracts[j].FrontendFile
		}
		if report.MatchedContracts[i].Route != report.MatchedContracts[j].Route {
			return report.MatchedContracts[i].Route < report.MatchedContracts[j].Route
		}
		return report.MatchedContracts[i].BackendRoute < report.MatchedContracts[j].BackendRoute
	})

	report.TotalBackendRoutes = len(backendRoutes)
	report.TotalFrontendCalls = len(frontendCalls)
	report.MatchedCount = len(report.MatchedContracts)
	report.BrokenCallCount = len(report.BrokenCalls)
	report.UnusedRouteCount = len(report.UnusedRoutes)

	if report.TotalBackendRoutes == 0 {
		report.CoveragePercent = 100
	} else {
		report.CoveragePercent = (len(matchedBackendIDs) * 100) / report.TotalBackendRoutes
	}

	report.HealthGrade = contractComputeHealthGrade(report.BrokenCallCount, report.CoveragePercent)
	report.Summary = contractBuildSummary(report, len(matchedBackendIDs))

	return report
}

func contractParseBackendRoute(n GraphNode) (contractBackendRoute, bool) {
	if n.Kind != "route" {
		return contractBackendRoute{}, false
	}
	if config.IsProtectedClaudePath(n.ID) || config.IsProtectedClaudePath(n.File) {
		return contractBackendRoute{}, false
	}
	if n.File != "" && isTestFile(n.File) {
		return contractBackendRoute{}, false
	}

	rawID := n.ID
	if idx := strings.Index(rawID, "::"); idx >= 0 {
		rawID = rawID[idx+2:]
	}
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(rawID)), "ROUTE:UI ") ||
		strings.HasPrefix(strings.ToUpper(strings.TrimSpace(n.Label)), "UI ") {
		return contractBackendRoute{}, false
	}

	trimmed := strings.TrimPrefix(rawID, "route:")
	method, routePath := splitRouteString(trimmed)
	if routePath == "" && n.Label != "" {
		method, routePath = splitRouteString(n.Label)
	}
	if routePath == "" || !strings.HasPrefix(routePath, "/") {
		return contractBackendRoute{}, false
	}
	if strings.EqualFold(method, "UI") {
		return contractBackendRoute{}, false
	}

	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = "ANY"
	} else if !isHTTPMethod(method) {
		return contractBackendRoute{}, false
	}

	norm := normalizeRouteTemplate(routePath)
	if norm == "" {
		return contractBackendRoute{}, false
	}

	handler := ""
	if len(n.Symbols) > 0 {
		handler = n.Symbols[0]
	}

	display := routePath
	if method != "" {
		display = method + " " + routePath
	}

	return contractBackendRoute{
		nodeID:       n.ID,
		method:       method,
		rawPath:      routePath,
		normPath:     norm,
		displayRoute: display,
		file:         n.File,
		line:         n.Line,
		handler:      handler,
		isPrefixPath: strings.HasSuffix(strings.TrimSpace(routePath), "/"),
	}, true
}

func contractIsFrontendFileNode(n GraphNode) bool {
	if n.Kind != "file" {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(n.Language)) {
	case "typescript", "javascript":
		return true
	}
	lower := strings.ToLower(contractNodeFilePath(n))
	return strings.HasSuffix(lower, ".ts") ||
		strings.HasSuffix(lower, ".tsx") ||
		strings.HasSuffix(lower, ".js") ||
		strings.HasSuffix(lower, ".jsx") ||
		strings.HasSuffix(lower, ".mjs")
}

func contractNodeFilePath(n GraphNode) string {
	if n.File != "" {
		return filepath.ToSlash(strings.TrimSpace(n.File))
	}
	id := strings.TrimSpace(n.ID)
	if idx := strings.Index(id, "::"); idx >= 0 {
		id = id[idx+2:]
	}
	return filepath.ToSlash(id)
}

func contractReadSafeFile(rootPath, relPath string) ([]byte, bool) {
	if !packerIsSafeRelPath(relPath) || config.IsProtectedClaudePath(rootPath) || config.IsProtectedClaudePath(relPath) {
		return nil, false
	}

	absRoot, err := filepath.Abs(rootPath)
	if err != nil {
		return nil, false
	}
	absFile, err := filepath.Abs(filepath.Join(absRoot, filepath.FromSlash(relPath)))
	if err != nil {
		return nil, false
	}
	relCheck, err := filepath.Rel(absRoot, absFile)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return nil, false
	}
	if config.IsProtectedClaudePath(relCheck) || config.IsProtectedClaudePath(absFile) {
		return nil, false
	}

	realRoot, errRoot := filepath.EvalSymlinks(absRoot)
	realFile, errFile := filepath.EvalSymlinks(absFile)
	if errRoot != nil || errFile != nil {
		return nil, false
	}
	realRel, err := filepath.Rel(realRoot, realFile)
	if err != nil || realRel == "." || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) {
		return nil, false
	}
	if config.IsProtectedClaudePath(realRel) || config.IsProtectedClaudePath(realFile) {
		return nil, false
	}

	f, err := os.Open(realFile)
	if err != nil {
		return nil, false
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil || info.IsDir() || info.Size() > contractMaxReadBytes {
		return nil, false
	}

	raw, err := io.ReadAll(io.LimitReader(f, contractMaxReadBytes))
	if err != nil || len(raw) == 0 {
		return nil, false
	}
	sniff := raw
	if len(sniff) > 4096 {
		sniff = sniff[:4096]
	}
	if bytes.IndexByte(sniff, 0) >= 0 {
		return nil, false
	}
	return raw, true
}

func contractExtractFrontendCalls(relFile string, raw []byte) []contractFrontendCall {
	text := string(raw)
	lines := strings.Split(text, "\n")

	type seenKey struct {
		norm   string
		method string
	}
	seen := make(map[seenKey]bool)
	out := make([]contractFrontendCall, 0)
	inBlockComment := false

	appendURL := func(rawCandidate, method string) {
		norm := contractNormalizeFrontendAPIURL(rawCandidate)
		if norm == "" {
			return
		}
		k := seenKey{norm: norm, method: method}
		if seen[k] {
			return
		}
		seen[k] = true
		out = append(out, contractFrontendCall{
			frontendFile: relFile,
			method:       method,
			rawURL:       rawCandidate,
			normPath:     norm,
		})
	}

	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if inBlockComment {
			if end := strings.Index(trimmed, "*/"); end >= 0 {
				inBlockComment = false
				trimmed = strings.TrimSpace(trimmed[end+2:])
				if trimmed == "" {
					continue
				}
			} else {
				continue
			}
		}
		if strings.HasPrefix(trimmed, "/*") {
			if end := strings.Index(trimmed, "*/"); end >= 0 {
				trimmed = strings.TrimSpace(trimmed[end+2:])
				if trimmed == "" {
					continue
				}
			} else {
				inBlockComment = true
				continue
			}
		}
		if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "*") {
			continue
		}
		// Strip trailing single-line comment unless inside quotes/URL.
		if idx := strings.Index(trimmed, "//"); idx > 0 {
			before := trimmed[:idx]
			if !strings.HasSuffix(before, ":") {
				trimmed = strings.TrimSpace(before)
			}
		}

		// Skip URL prefix checks like req.url.startsWith('/api/').
		if strings.Contains(trimmed, "startsWith('/api/')") || strings.Contains(trimmed, `startsWith("/api/")`) {
			continue
		}

		method := contractInferLineMethod(lines, i)

		// Extract using both parser.go's reTSAPIURL and extended template-literal matcher.
		for _, m := range reTSAPIURL.FindAllStringSubmatch(trimmed, -1) {
			if len(m) > 1 {
				appendURL(m[1], method)
			}
		}
		for _, m := range reContractAPIURL.FindAllStringSubmatch(trimmed, -1) {
			if len(m) > 1 {
				appendURL(m[1], method)
			}
		}
	}

	return out
}

func contractInferLineMethod(lines []string, idx int) string {
	// Check current line and up to 2 preceding lines (handles multi-line this.http.post<Resp>(\n  '/api/...')).
	lo := max(0, idx-2)
	for i := idx; i >= lo; i-- {
		seg := lines[i]
		if m := reContractHTTPMethod.FindStringSubmatch(seg); len(m) > 1 {
			return strings.ToUpper(m[1])
		}
		if m := reContractFetchMethod.FindStringSubmatch(seg); len(m) > 1 {
			return strings.ToUpper(m[1])
		}
	}
	// Also check 1 line ahead for fetch('/api/...', {\n method: 'POST' }).
	if idx+1 < len(lines) {
		if m := reContractFetchMethod.FindStringSubmatch(lines[idx+1]); len(m) > 1 {
			return strings.ToUpper(m[1])
		}
	}
	return ""
}

func contractNormalizeFrontendAPIURL(raw string) string {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "/api/") {
		return ""
	}
	// Strip query string and hash fragment first.
	if idx := strings.IndexByte(s, '?'); idx >= 0 {
		s = s[:idx]
	}
	if idx := strings.IndexByte(s, '#'); idx >= 0 {
		s = s[:idx]
	}
	// Strip query-string template variables appended directly to a word (e.g. /api/fs/browse${q}).
	s = reContractTrailingQueryVar.ReplaceAllString(s, "$1")
	// Normalize template interpolations and route params using parser/graph helpers.
	s = normalizeAPIPath(s)
	s = normalizeRouteTemplate(s)

	// Reject bare "/api" (e.g. from '/api/' prefix checks) or malformed paths.
	if s == "" || s == "/" || s == "/api" || !strings.HasPrefix(s, "/api/") {
		return ""
	}
	if strings.ContainsAny(s, " \t\r\n()[]*\"'<>") {
		return ""
	}
	return s
}

func contractFindMatchingRoutes(call contractFrontendCall, backendRoutes []contractBackendRoute) []contractBackendRoute {
	exactMatches := make([]contractBackendRoute, 0)
	paramMatches := make([]contractBackendRoute, 0)
	prefixMatches := make([]contractBackendRoute, 0)

	for _, br := range backendRoutes {
		switch contractMatchKind(call.normPath, br) {
		case 3:
			exactMatches = append(exactMatches, br)
		case 2:
			paramMatches = append(paramMatches, br)
		case 1:
			prefixMatches = append(prefixMatches, br)
		}
	}

	candidates := exactMatches
	if len(candidates) == 0 {
		candidates = paramMatches
	}
	if len(candidates) == 0 {
		candidates = prefixMatches
	}
	if len(candidates) == 0 {
		return nil
	}

	// If an HTTP method was inferred on the frontend call, prefer matching-method backend routes
	// (or ANY routes), falling back to all path-matched candidates if only another method exists.
	if call.method != "" {
		methodFiltered := make([]contractBackendRoute, 0, len(candidates))
		for _, br := range candidates {
			if br.method == call.method || br.method == "ANY" || br.method == "" {
				methodFiltered = append(methodFiltered, br)
			}
		}
		if len(methodFiltered) > 0 {
			return methodFiltered
		}
	}

	return candidates
}

// contractMatchKind returns 3 for exact normalized match, 2 for segment-wise parameterized match,
// 1 for parameterized/prefix fallback match, and 0 for no match.
func contractMatchKind(feNorm string, br contractBackendRoute) int {
	if feNorm == br.normPath {
		return 3
	}

	feSegs := contractSplitSegments(feNorm)
	beSegs := contractSplitSegments(br.normPath)
	if len(feSegs) < 2 || len(beSegs) < 2 {
		return 0
	}

	// Segment-wise parameterized match (e.g. /api/orders/123 vs /api/orders/{param}).
	if len(feSegs) == len(beSegs) {
		matched := true
		hasLiteralAfterAPI := false
		for i := range feSegs {
			if feSegs[i] == beSegs[i] {
				if i >= 1 && feSegs[i] != "{param}" {
					hasLiteralAfterAPI = true
				}
				continue
			}
			if beSegs[i] == "{param}" || feSegs[i] == "{param}" {
				continue
			}
			matched = false
			break
		}
		if matched && hasLiteralAfterAPI {
			return 2
		}
	}

	// Prefix fallback:
	// (a) Backend registered as trailing-slash prefix mount (e.g. /api/files/).
	if br.isPrefixPath && strings.HasPrefix(feNorm, br.normPath+"/") {
		return 1
	}
	// (b) Parameterized extension on either side (e.g. /api/orders vs /api/orders/{param}).
	if strings.HasPrefix(feNorm, br.normPath+"/{param}") || strings.HasPrefix(br.normPath, feNorm+"/{param}") {
		return 1
	}

	return 0
}

func contractPathsMatch(feNorm string, br contractBackendRoute) bool {
	return contractMatchKind(feNorm, br) > 0
}

func contractSplitSegments(p string) []string {
	trimmed := strings.Trim(p, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

func contractComputeHealthGrade(brokenCalls, coveragePercent int) string {
	switch {
	case brokenCalls == 0 && coveragePercent >= 80:
		return "A"
	case brokenCalls == 0 && coveragePercent >= 60:
		return "B"
	case brokenCalls <= 2:
		return "C"
	case brokenCalls <= 5:
		return "D"
	default:
		return "F"
	}
}

func contractBuildSummary(r ContractDriftReport, coveredBackendRoutes int) string {
	if r.TotalBackendRoutes == 0 && r.TotalFrontendCalls == 0 {
		return "Keine Backend-API-Routen oder Frontend-API-Aufrufe erkannt (Note A, 100% Abdeckung)."
	}
	return fmt.Sprintf(
		"API-Vertragsstatus Note %s (%d%% Backend-Abdeckung: %d/%d Routen genutzt): %d verknüpfte Verträge, %d defekte Frontend-Aufrufe, %d ungenutzte Backend-Routen.",
		r.HealthGrade,
		r.CoveragePercent,
		coveredBackendRoutes,
		r.TotalBackendRoutes,
		r.MatchedCount,
		r.BrokenCallCount,
		r.UnusedRouteCount,
	)
}
