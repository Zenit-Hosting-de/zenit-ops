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

// Calls and routes both grow with repo size, so a generated repo makes matching and the
// matched links quadratic: 20k calls × 20k routes took 50 s, 200 × 10k allocated 4 GB.
const (
	contractMaxReadBytes  = 512 * 1024
	contractMaxMatchPairs = 25_000_000 // a few seconds of route matching
	contractMaxLinks      = 20_000
)

// contractCapCalls keeps the (sorted) calls whose matching fits contractMaxMatchPairs.
// shortcut: calls beyond the budget are not analyzed; index routes by segment if real repos hit it.
func contractCapCalls(calls []contractFrontendCall, routes int) []contractFrontendCall {
	if routes > 0 && len(calls) > contractMaxMatchPairs/routes {
		return calls[:max(1, contractMaxMatchPairs/routes)]
	}
	return calls
}

var (
	// Matches quoted or template-literal API URLs starting with /api/, including query strings and ${...} expressions.
	reContractAPIURL = regexp.MustCompile("['\"`](/api/[^'\"`\\s\\r\\n]+)['\"`]")
	// Matches quoted or template-literal non-/api/ recognized API endpoints (/v1/, /v2/, /graphql, /auth/, /ws, /health, etc.).
	reContractExtendedAPIURL = regexp.MustCompile("['\"`](/(?:(?:v[0-9]+|auth|rpc|trpc|oauth|webhooks?)/[^'\"`\\s\\r\\n]+|(?:graphql|ws|health|healthz|ready|readyz|metrics)(?:[/?#][^'\"`\\s\\r\\n]*)?))['\"`]")
	// Matches HTTP client calls with explicit verb on the same line, e.g. http.get<T>('/api/...') or .post(`/api/...`).
	reContractHTTPMethod = regexp.MustCompile(`(?i)\b(?:http|httpClient|client|axios|api|apiClient)\s*\.\s*(get|post|put|patch|delete|head|options)\b`)
	// Matches fetch(..., { method: 'POST' }) style verb declarations.
	reContractFetchMethod = regexp.MustCompile(`(?i)\bmethod\s*:\s*['"](GET|POST|PUT|PATCH|DELETE|HEAD|OPTIONS)['"]`)
	// Matches trailing query-string template variables appended directly to a segment, e.g. /api/fs/browse${q} or ${qs}.
	reContractTrailingQueryVar = regexp.MustCompile(`([A-Za-z0-9_-])\$\{(?:q|qs|query|queryString|params|search|suffix)[^}]*\}$`)
	// Matches inline query string keys like ?search=...&limit=...
	reContractInlineQueryParam = regexp.MustCompile(`[?&]([A-Za-z_][A-Za-z0-9_-]*)=`)
	// Matches buildQuery({ ... }) or params: { ... } helper object literals.
	reContractQueryObjCall = regexp.MustCompile(`(?:\bbuildQuery\s*\(|\bparams\s*:|\bsearchParams\s*:)\s*\{([^}]{1,400})\}`)
	// Matches URLSearchParams / HttpParams .set('key', ...) or .append('key', ...)
	reContractParamsSetCall = regexp.MustCompile(`\.(?:set|append)\s*\(\s*['"]([A-Za-z_][A-Za-z0-9_-]*)['"]`)
	// Matches object literal key entries like `search: val` or shorthand `limit,`
	reContractObjKey = regexp.MustCompile(`(?:^|,)\s*['"]?([A-Za-z_][A-Za-z0-9_-]*)['"]?\s*(?::|,|$)`)
	// Matches HTTP client call with generic response type, e.g. http.get<MyDTO>(
	reContractHTTPGenericStart = regexp.MustCompile(`(?i)\b(?:http|httpClient|client|axios|api|apiClient)\s*\.\s*(?:get|post|put|patch|delete|head|options)\s*<`)
	// Matches enclosing method signature return type Observable<T> or Promise<T>
	reContractReturnTypeHint = regexp.MustCompile(`:\s*(?:Observable|Promise)\s*<([^>\n]{1,120})>`)
	// Matches recognized versioned API path prefix /v1/, /v2/, etc.
	reContractVersionPrefix = regexp.MustCompile(`^/v[0-9]+(?:/|$)`)
	// Matches payload variable passed as 2nd argument to post/put/patch(url, payload)
	reContractPayloadVar = regexp.MustCompile(`(?i)\.(?:post|put|patch)\s*(?:<[^>]*>)?\s*\(\s*['"` + "`" + `][^'"` + "`" + `]+['"` + "`" + `]\s*,\s*([A-Za-z_$][A-Za-z0-9_$]*)`)
	// Matches typed parameter declaration like `payload: CreateOrderReq`
	reContractParamDecl = regexp.MustCompile(`\b([A-Za-z_$][A-Za-z0-9_$]*)\s*\??\s*:\s*([A-Z][A-Za-z0-9_<>\[\] |&]*)`)
)

type contractBackendRoute struct {
	nodeID       string
	layer        string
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
	layer        string
	line         int
	method       string // optional inferred method ("" if unknown)
	rawURL       string
	normPath     string
	queryParams  []string
	responseType string
	requestType  string
}

func contractIsRecognizedAPIPath(normPath string) bool {
	p := strings.ToLower(strings.TrimSpace(normPath))
	if p == "" || p == "/" {
		return false
	}
	if strings.HasPrefix(p, "/api/") || reContractVersionPrefix.MatchString(p) {
		return true
	}
	for _, exactOrPrefix := range []string{
		"/graphql",
		"/auth",
		"/ws",
		"/health",
		"/healthz",
		"/ready",
		"/readyz",
		"/metrics",
		"/rpc",
		"/trpc",
		"/oauth",
		"/webhook",
		"/webhooks",
	} {
		if p == exactOrPrefix || strings.HasPrefix(p, exactOrPrefix+"/") {
			return true
		}
	}
	return false
}

// AnalyzeContractDrift detects alignment, HTTP method mismatches, broken frontend API calls,
// and unused backend routes between Frontend TS/JS callers and Backend HTTP route nodes in a Code Knowledge Graph.
func AnalyzeContractDrift(g *CodeGraphSummary, rootPath string) ContractDriftReport {
	report := ContractDriftReport{
		CoveragePercent:  100,
		HealthGrade:      "A",
		MethodMismatches: []ContractLink{},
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
		if isProtectedCodegraphPath(effectiveRoot) {
			effectiveRoot = ""
		}
	}

	nodeByID := make(map[string]GraphNode, len(g.Nodes))
	for _, n := range g.Nodes {
		nodeByID[n.ID] = n
	}

	// 1. Collect all non-UI backend HTTP route nodes.
	allHTTPRoutes := make([]contractBackendRoute, 0)
	hasRecognizedAPIRoutes := false
	for _, n := range g.Nodes {
		br, ok := contractParseBackendRoute(n)
		if !ok {
			continue
		}
		if contractIsRecognizedAPIPath(br.normPath) {
			hasRecognizedAPIRoutes = true
		}
		allHTTPRoutes = append(allHTTPRoutes, br)
	}

	backendRoutes := make([]contractBackendRoute, 0, len(allHTTPRoutes))
	backendByNodeID := make(map[string]contractBackendRoute, len(allHTTPRoutes))
	for _, br := range allHTTPRoutes {
		if hasRecognizedAPIRoutes && !contractIsRecognizedAPIPath(br.normPath) {
			// Skip non-API static/root handlers when the repository defines recognized API routes
			// (/api/, /v1/, /v2/, /graphql, /auth/, /ws, /health, etc.).
			continue
		}
		if !hasRecognizedAPIRoutes && (br.normPath == "/" || br.normPath == "") {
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
			if relFile == "" || isTestFile(relFile) || config.IsProtectedPath(relFile) {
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
		if relFile == "" || isTestFile(relFile) || config.IsProtectedPath(relFile) {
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
	var trunc contractTruncation
	allCalls := len(frontendCalls)
	frontendCalls = contractCapCalls(frontendCalls, len(backendRoutes))
	trunc.skippedCalls = allCalls - len(frontendCalls)

	// 3. Match every Frontend API call against normalized backend route templates.
	matchedBackendIDs := make(map[string]bool, len(backendRoutes))
	type matchKey struct {
		frontendFile string
		callRoute    string
		backendID    string
	}
	seenMatches := make(map[matchKey]bool)

	for _, call := range frontendCalls {
		matches, mismatched, dropped := contractMatchRoutes(call, backendRoutes)
		trunc.dropRoutes(dropped)
		if len(matches) == 0 && len(mismatched) > 0 {
			// Path matched backend route(s), but HTTP verb does not match!
			availMethods := make([]string, 0, len(mismatched))
			availRoutes := make([]string, 0, len(mismatched))
			seenM := make(map[string]bool, len(mismatched))
			for _, br := range mismatched {
				if !seenM[br.method] {
					seenM[br.method] = true
					availMethods = append(availMethods, br.method)
				}
				availRoutes = appendUnique(availRoutes, br.displayRoute)
			}
			first := mismatched[0]
			report.MethodMismatches = append(report.MethodMismatches, ContractLink{
				Status:        "method_mismatch",
				Method:        call.method,
				BackendMethod: strings.Join(availMethods, ", "),
				Route:         call.normPath,
				FrontendFile:  call.frontendFile,
				FrontendLine:  call.line,
				BackendRoute:  strings.Join(availRoutes, ", "),
				BackendFile:   first.file,
				BackendLine:   first.line,
				Handler:       first.handler,
				QueryParams:   append([]string(nil), call.queryParams...),
				ResponseType:  call.responseType,
				Detail: fmt.Sprintf(
					"HTTP-Methoden-Konflikt: Frontend ruft %s %s in %s auf, Backend registriert jedoch nur %s (%s).",
					call.method, call.normPath, call.frontendFile, strings.Join(availMethods, "/"), first.file,
				),
			})
			continue
		}

		if len(matches) == 0 {
			report.BrokenCalls = append(report.BrokenCalls, ContractLink{
				Status:       "broken_frontend_call",
				Method:       call.method,
				Route:        call.normPath,
				FrontendFile: call.frontendFile,
				FrontendLine: call.line,
				QueryParams:  append([]string(nil), call.queryParams...),
				ResponseType: call.responseType,
				Detail:       fmt.Sprintf("Frontend-Aufruf %s in %s passt zu keiner registrierten Backend-Route.", call.normPath, call.frontendFile),
			})
			continue
		}

		for _, br := range matches {
			matchedBackendIDs[br.nodeID] = true
			if len(report.MatchedContracts) >= contractMaxLinks {
				trunc.droppedLinks++
				continue
			}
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
				Status:        "matched",
				Method:        br.method,
				BackendMethod: br.method,
				Route:         call.normPath,
				FrontendFile:  call.frontendFile,
				FrontendLine:  call.line,
				BackendRoute:  br.displayRoute,
				BackendFile:   br.file,
				BackendLine:   br.line,
				Handler:       br.handler,
				QueryParams:   append([]string(nil), call.queryParams...),
				ResponseType:  call.responseType,
				Detail:        fmt.Sprintf("Vertrag aktiv: %s → %s (%s)", call.frontendFile, br.displayRoute, br.file),
			})
		}
	}

	// 4. Identify unused backend routes (0 matched frontend callers).
	for _, br := range backendRoutes {
		if matchedBackendIDs[br.nodeID] {
			continue
		}
		if trunc.unanalysed(br.nodeID) {
			report.NotAnalyzedRoutes = append(report.NotAnalyzedRoutes, ContractLink{
				Status:        "not_analyzed",
				Method:        br.method,
				BackendMethod: br.method,
				Route:         br.rawPath,
				BackendRoute:  br.displayRoute,
				BackendFile:   br.file,
				BackendLine:   br.line,
				Handler:       br.handler,
				Detail:        fmt.Sprintf("Backend-Route %s wurde wegen eines Analyse-Limits nicht vollständig abgeglichen.", br.displayRoute),
			})
			continue
		}
		report.UnusedRoutes = append(report.UnusedRoutes, ContractLink{
			Status:        "unused_backend_route",
			Method:        br.method,
			BackendMethod: br.method,
			Route:         br.rawPath,
			BackendRoute:  br.displayRoute,
			BackendFile:   br.file,
			BackendLine:   br.line,
			Handler:       br.handler,
			Detail:        fmt.Sprintf("Backend-Route %s hat keinen erkannten Frontend-Aufrufer.", br.displayRoute),
		})
	}

	sort.Slice(report.MethodMismatches, func(i, j int) bool {
		if report.MethodMismatches[i].FrontendFile != report.MethodMismatches[j].FrontendFile {
			return report.MethodMismatches[i].FrontendFile < report.MethodMismatches[j].FrontendFile
		}
		if report.MethodMismatches[i].Route != report.MethodMismatches[j].Route {
			return report.MethodMismatches[i].Route < report.MethodMismatches[j].Route
		}
		return report.MethodMismatches[i].Method < report.MethodMismatches[j].Method
	})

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
	report.MethodMismatchCount = len(report.MethodMismatches)
	report.BrokenCallCount = len(report.BrokenCalls)
	report.UnusedRouteCount = len(report.UnusedRoutes)
	report.NotAnalyzedRouteCount = len(report.NotAnalyzedRoutes)
	report.TruncationNote = trunc.note(report.NotAnalyzedRouteCount)
	report.Truncated = report.TruncationNote != ""

	if report.TotalBackendRoutes == 0 {
		report.CoveragePercent = 100
	} else {
		report.CoveragePercent = (len(matchedBackendIDs) * 100) / report.TotalBackendRoutes
	}

	report.HealthGrade = contractComputeHealthGrade(report.BrokenCallCount+report.MethodMismatchCount, report.CoveragePercent)
	report.Summary = contractBuildSummary(report, len(matchedBackendIDs))
	if report.Truncated {
		report.Summary += " " + report.TruncationNote
	}

	return report
}

func contractParseBackendRoute(n GraphNode) (contractBackendRoute, bool) {
	if n.Kind != "route" {
		return contractBackendRoute{}, false
	}
	if config.IsProtectedPath(n.ID) || config.IsProtectedPath(n.File) {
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
	if !packerIsSafeRelPath(relPath) || config.IsProtectedPath(rootPath) || config.IsProtectedPath(relPath) {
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
	if config.IsProtectedPath(relCheck) || config.IsProtectedPath(absFile) {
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
	if config.IsProtectedPath(realRel) || config.IsProtectedPath(realFile) {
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
	seenIdx := make(map[seenKey]int)
	out := make([]contractFrontendCall, 0)
	inBlockComment := false

	appendURL := func(rawCandidate, method string, lineIdx int) {
		norm := contractNormalizeFrontendAPIURL(rawCandidate)
		if norm == "" {
			return
		}
		qParams := contractExtractFrontendQueryParams(rawCandidate, lines, lineIdx)
		respType := contractInferResponseType(lines, lineIdx)
		reqType := contractInferRequestType(lines, lineIdx)

		k := seenKey{norm: norm, method: method}
		if existingIdx, exists := seenIdx[k]; exists {
			// Merge newly discovered query params or DTO hints if the earlier occurrence missed them.
			for _, qp := range qParams {
				out[existingIdx].queryParams = appendUnique(out[existingIdx].queryParams, qp)
			}
			if out[existingIdx].responseType == "" && respType != "" {
				out[existingIdx].responseType = respType
			}
			if out[existingIdx].requestType == "" && reqType != "" {
				out[existingIdx].requestType = reqType
			}
			return
		}
		seenIdx[k] = len(out)
		out = append(out, contractFrontendCall{
			frontendFile: relFile,
			line:         lineIdx + 1,
			method:       method,
			rawURL:       rawCandidate,
			normPath:     norm,
			queryParams:  qParams,
			responseType: respType,
			requestType:  reqType,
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

		// Skip URL prefix checks like req.url.startsWith('/api/') and backend JS/TS route registrations.
		if strings.Contains(trimmed, ".startsWith(") || isTSBackendRouteLine(trimmed) {
			continue
		}

		method := contractInferLineMethod(lines, i)

		// Extract /api/... literals via both parser regex and extended template-literal matcher.
		for _, m := range reTSAPIURL.FindAllStringSubmatch(trimmed, -1) {
			if len(m) > 1 {
				appendURL(m[1], method, i)
			}
		}
		for _, m := range reContractAPIURL.FindAllStringSubmatch(trimmed, -1) {
			if len(m) > 1 {
				appendURL(m[1], method, i)
			}
		}
		// Also extract non-/api/ API endpoints (/v1/, /v2/, /graphql, /auth/, /ws, /health) when in an HTTP/WS client call.
		if (method != "" || contractHasClientCallContext(lines, i)) && !strings.Contains(trimmed, "path:") {
			for _, m := range reContractExtendedAPIURL.FindAllStringSubmatch(trimmed, -1) {
				if len(m) > 1 {
					appendURL(m[1], method, i)
				}
			}
		}
	}

	return out
}

func contractHasClientCallContext(lines []string, idx int) bool {
	lo := max(0, idx-2)
	for i := idx; i >= lo; i-- {
		if reTSHTTPClientHint.MatchString(lines[i]) {
			return true
		}
	}
	return false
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
	// Also check up to 2 lines ahead for fetch('/api/...', {\n method: 'POST' }).
	hi := min(len(lines)-1, idx+2)
	for i := idx + 1; i <= hi; i++ {
		if m := reContractFetchMethod.FindStringSubmatch(lines[i]); len(m) > 1 {
			return strings.ToUpper(m[1])
		}
	}
	return ""
}

func contractExtractFrontendQueryParams(rawURL string, lines []string, idx int) []string {
	var params []string
	// 1. Inline URL query keys: /api/orders?search=foo&limit=${n}
	for _, m := range reContractInlineQueryParam.FindAllStringSubmatch(rawURL, -1) {
		if len(m) > 1 {
			params = appendUnique(params, m[1])
		}
	}

	// 2. Surrounding window for buildQuery({...}), params: {...}, URLSearchParams / HttpParams.set(...)
	lo := max(0, idx-4)
	hi := min(len(lines)-1, idx+3)
	window := strings.Join(lines[lo:hi+1], "\n")

	for _, m := range reContractQueryObjCall.FindAllStringSubmatch(window, -1) {
		if len(m) > 1 {
			for _, km := range reContractObjKey.FindAllStringSubmatch(m[1], -1) {
				if len(km) > 1 && !isJSKeywordOrLiteral(km[1]) {
					params = appendUnique(params, km[1])
				}
			}
		}
	}
	for _, m := range reContractParamsSetCall.FindAllStringSubmatch(window, -1) {
		if len(m) > 1 {
			params = appendUnique(params, m[1])
		}
	}

	sort.Strings(params)
	return params
}

func isJSKeywordOrLiteral(s string) bool {
	switch s {
	case "true", "false", "null", "undefined", "this", "const", "let", "var", "return", "new", "typeof", "void":
		return true
	default:
		return false
	}
}

func contractInferResponseType(lines []string, idx int) string {
	// 1. Check current line and up to 2 preceding lines for http.get<MyDTO>(...) or axios.post<Resp>(...)
	lo := max(0, idx-2)
	for i := idx; i >= lo; i-- {
		seg := lines[i]
		if loc := reContractHTTPGenericStart.FindStringIndex(seg); loc != nil {
			if genericType := extractBalancedAngleContent(seg[loc[1]-1:]); genericType != "" {
				return genericType
			}
		}
	}
	// 2. Fallback: check enclosing method signature up to 4 lines above for `: Observable<MyDTO>` or `: Promise<MyDTO>`
	loSig := max(0, idx-4)
	for i := idx - 1; i >= loSig; i-- {
		if m := reContractReturnTypeHint.FindStringSubmatch(lines[i]); len(m) > 1 {
			t := strings.TrimSpace(m[1])
			if t != "" && t != "any" && t != "unknown" && t != "void" && t != "Response" {
				return t
			}
		}
	}
	return ""
}

func contractInferRequestType(lines []string, idx int) string {
	seg := lines[idx]
	m := reContractPayloadVar.FindStringSubmatch(seg)
	if len(m) <= 1 {
		return ""
	}
	payloadVar := m[1]
	if isJSKeywordOrLiteral(payloadVar) {
		return ""
	}
	// Look up typed parameter declaration in enclosing method signature (up to 6 lines above).
	lo := max(0, idx-6)
	for i := idx; i >= lo; i-- {
		for _, pm := range reContractParamDecl.FindAllStringSubmatch(lines[i], -1) {
			if len(pm) > 2 && pm[1] == payloadVar {
				t := strings.TrimSpace(pm[2])
				if t != "" && t != "any" && t != "unknown" {
					return t
				}
			}
		}
	}
	return ""
}

func extractBalancedAngleContent(s string) string {
	if len(s) < 2 || s[0] != '<' {
		return ""
	}
	depth := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '<':
			depth++
		case '>':
			depth--
			if depth == 0 {
				inner := strings.TrimSpace(s[1:i])
				if inner == "" || inner == "any" || inner == "unknown" || inner == "void" || len(inner) > 120 {
					return ""
				}
				return inner
			}
		}
	}
	return ""
}

func contractNormalizeFrontendAPIURL(raw string) string {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, "/") {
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

	// Reject bare "/api", "/v1", "/auth" or malformed paths.
	if s == "" || s == "/" || s == "/api" || s == "/auth" || !contractIsRecognizedAPIPath(s) {
		return ""
	}
	if reContractVersionPrefix.MatchString(s) && !strings.Contains(s[1:], "/") {
		// Reject bare "/v1" without a resource segment.
		return ""
	}
	if strings.ContainsAny(s, " \t\r\n()[]*\"'<>") {
		return ""
	}
	return s
}

// contractMatchRoutes separates true matches from HTTP method mismatches.
// When the frontend explicitly specifies an HTTP verb (e.g. DELETE) and the backend only
// registers another verb (e.g. GET) on that path, matched is nil and mismatched holds the path-matched routes.
// dropped lists candidate routes cut off by maxRouteFallbackMatches (never analysed for this call).
func contractMatchRoutes(call contractFrontendCall, backendRoutes []contractBackendRoute) (matched, mismatched, dropped []contractBackendRoute) {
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
		return nil, nil, nil
	}
	// Same bound as the graph's route links: one call can match thousands of generated routes.
	capped := func(rs []contractBackendRoute) []contractBackendRoute {
		if len(rs) > maxRouteFallbackMatches {
			dropped = rs[maxRouteFallbackMatches:]
			return rs[:maxRouteFallbackMatches]
		}
		return rs
	}

	// If an explicit HTTP method was detected on the frontend call, enforce HTTP verb compatibility!
	if call.method != "" {
		methodFiltered := make([]contractBackendRoute, 0, len(candidates))
		for _, br := range candidates {
			if br.method == call.method || br.method == "ANY" || br.method == "" {
				methodFiltered = append(methodFiltered, br)
			}
		}
		if len(methodFiltered) > 0 {
			matched = capped(methodFiltered)
			return matched, nil, dropped
		}
		// Never treat a wrong HTTP verb as matched! Report as explicit method_mismatch.
		mismatched = capped(candidates)
		return nil, mismatched, dropped
	}

	matched = capped(candidates)
	return matched, nil, dropped
}

// contractTruncation counts the work a matching cap dropped; zero value means nothing was cut off.
type contractTruncation struct {
	skippedCalls  int             // calls past contractMaxMatchPairs, never matched
	droppedRoutes map[string]bool // route node IDs cut by maxRouteFallbackMatches
	droppedLinks  int             // caller links past contractMaxLinks
}

func (t *contractTruncation) dropRoutes(rs []contractBackendRoute) {
	for _, br := range rs {
		if t.droppedRoutes == nil {
			t.droppedRoutes = map[string]bool{}
		}
		t.droppedRoutes[br.nodeID] = true
	}
}

// unanalysed reports whether an unmatched route may have callers the caps kept from being matched.
func (t *contractTruncation) unanalysed(routeID string) bool {
	return t.skippedCalls > 0 || t.droppedRoutes[routeID]
}

func (t *contractTruncation) note(notAnalysed int) string {
	var parts []string
	if t.skippedCalls > 0 {
		parts = append(parts, fmt.Sprintf("%d Frontend-Aufrufe nicht abgeglichen (Limit %d Aufruf×Route-Paare)", t.skippedCalls, contractMaxMatchPairs))
	}
	if len(t.droppedRoutes) > 0 {
		parts = append(parts, fmt.Sprintf("%d Routen-Kandidaten über dem Limit von %d Treffern pro Aufruf übersprungen", len(t.droppedRoutes), maxRouteFallbackMatches))
	}
	if t.droppedLinks > 0 {
		parts = append(parts, fmt.Sprintf("%d Aufrufer-Verknüpfungen über dem Limit von %d nicht aufgeführt", t.droppedLinks, contractMaxLinks))
	}
	if len(parts) == 0 {
		return ""
	}
	msg := "Analyse gekürzt: " + strings.Join(parts, "; ") + "."
	if notAnalysed > 0 {
		msg += fmt.Sprintf(" %d Backend-Routen ohne erkannten Aufrufer sind als „nicht analysiert“ markiert statt „ungenutzt“.", notAnalysed)
	}
	return msg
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
	if r.MethodMismatchCount > 0 {
		return fmt.Sprintf(
			"API-Vertragsstatus Note %s (%d%% Backend-Abdeckung: %d/%d Routen genutzt): %d verknüpfte Verträge, %d Methoden-Konflikte, %d defekte Frontend-Aufrufe, %d ungenutzte Backend-Routen.",
			r.HealthGrade,
			r.CoveragePercent,
			coveredBackendRoutes,
			r.TotalBackendRoutes,
			r.MatchedCount,
			r.MethodMismatchCount,
			r.BrokenCallCount,
			r.UnusedRouteCount,
		)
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
