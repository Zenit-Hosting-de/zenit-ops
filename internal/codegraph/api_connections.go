package codegraph

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// APIGroupSummary aggregates API connection status per route prefix/domain (e.g. "/api/workspaces").
type APIGroupSummary struct {
	Group               string `json:"group"`
	TotalEndpoints      int    `json:"totalEndpoints"`
	MatchedCount        int    `json:"matchedCount"`
	MethodMismatchCount int    `json:"methodMismatchCount"`
	BrokenCallCount     int    `json:"brokenCallCount"`
	UnusedRouteCount    int    `json:"unusedRouteCount"`
	CallerCount         int    `json:"callerCount"`
}

// APIConnectionSummary summarizes overall API connection health, coverage, cross-repo flows, and domain groups.
type APIConnectionSummary struct {
	TotalEndpoints       int               `json:"totalEndpoints"`
	TotalBackendRoutes   int               `json:"totalBackendRoutes"`
	TotalFrontendCalls   int               `json:"totalFrontendCalls"`
	MatchedCount         int               `json:"matchedCount"`
	MethodMismatchCount  int               `json:"methodMismatchCount"`
	BrokenCallCount      int               `json:"brokenCallCount"`
	UnusedRouteCount     int               `json:"unusedRouteCount"`
	NotAnalyzedCount     int               `json:"notAnalyzedCount,omitempty"`
	CrossRepoConnections int               `json:"crossRepoConnections"`
	CoveragePercent      int               `json:"coveragePercent"` // 0-100
	HealthGrade          string            `json:"healthGrade"`     // A-F
	Groups               []APIGroupSummary `json:"groups"`
	Summary              string            `json:"summary"`
}

// APICallerInfo describes a single frontend/client call site invoking an API endpoint.
type APICallerInfo struct {
	Layer        string   `json:"layer,omitempty"`
	File         string   `json:"file"`
	Line         int      `json:"line,omitempty"`
	Method       string   `json:"method,omitempty"`
	RawURL       string   `json:"rawUrl,omitempty"`
	QueryParams  []string `json:"queryParams,omitempty"`
	ResponseType string   `json:"responseType,omitempty"`
	RequestType  string   `json:"requestType,omitempty"`
	Status       string   `json:"status"` // "matched", "method_mismatch", "broken_call"
	Note         string   `json:"note,omitempty"`
}

// APIEndpointConnection models one backend HTTP endpoint (or unresolved broken frontend endpoint)
// together with all its frontend callers, parameter alignment, and mismatch diagnostics.
type APIEndpointConnection struct {
	ID                 string          `json:"id"`
	Method             string          `json:"method"`
	Path               string          `json:"path"`
	NormPath           string          `json:"normPath"`
	Group              string          `json:"group"`
	Status             string          `json:"status"` // "matched", "method_mismatch", "broken_call", "unused_route", "not_analyzed"
	BackendLayer       string          `json:"backendLayer,omitempty"`
	BackendFile        string          `json:"backendFile,omitempty"`
	BackendLine        int             `json:"backendLine,omitempty"`
	BackendHandler     string          `json:"backendHandler,omitempty"`
	BackendQueryParams []string        `json:"backendQueryParams,omitempty"`
	FrontendCallers    []APICallerInfo `json:"frontendCallers"`
	MismatchDetails    []string        `json:"mismatchDetails"`
	GraphNodeID        string          `json:"graphNodeId,omitempty"`
}

// APIConnectionMap provides deep endpoint-level API intelligence plus a dedicated 3-tier
// API Flow Subgraph (Frontend Component/Service -> API Endpoint -> Backend Handler) ready for canvas rendering.
type APIConnectionMap struct {
	Summary    APIConnectionSummary    `json:"summary"`
	Endpoints  []APIEndpointConnection `json:"endpoints"`
	GraphNodes []GraphNode             `json:"graphNodes"`
	GraphEdges []GraphEdge             `json:"graphEdges"`
	// Truncated is set only when an analysis cap dropped calls, route candidates or caller links.
	Truncated      bool   `json:"truncated,omitempty"`
	TruncationNote string `json:"truncationNote,omitempty"`
}

var (
	reBackendGoQueryGet   = regexp.MustCompile(`(?:\.Query\(\)|(?:\b(?:q|query|params|vals|values|u|qs)))\.(?:Get|Has)\(\s*["']([A-Za-z_][A-Za-z0-9_-]*)["']\s*\)`)
	reBackendGoFormVal    = regexp.MustCompile(`\.FormValue\(\s*["']([A-Za-z_][A-Za-z0-9_-]*)["']\s*\)`)
	reBackendGoFrameworkQ = regexp.MustCompile(`\.(?:Query|QueryParam|DefaultQuery)\(\s*["']([A-Za-z_][A-Za-z0-9_-]*)["']`)
	reBackendJSReqQuery   = regexp.MustCompile(`\b(?:req|request)\.query\.([A-Za-z_][A-Za-z0-9_-]*)`)
	reBackendJSReqQueryBr = regexp.MustCompile(`\b(?:req|request)\.query\[\s*['"]([A-Za-z_][A-Za-z0-9_-]*)['"]\s*\]`)
	reBackendJSDestructQ  = regexp.MustCompile(`(?:const|let|var)\s*\{([^}]{1,200})\}\s*=\s*(?:req|request|c\.req)\.query\b`)
	reBackendNestQueryDec = regexp.MustCompile(`@Query\(\s*['"]([A-Za-z_][A-Za-z0-9_-]*)['"]\s*\)`)
	reBackendHonoQuery    = regexp.MustCompile(`\.req\.query\(\s*['"]([A-Za-z_][A-Za-z0-9_-]*)['"]\s*\)`)
	reBackendPyQueryGet   = regexp.MustCompile(`\b(?:request\.args|request\.query_params)\.get\(\s*['"]([A-Za-z_][A-Za-z0-9_-]*)['"]`)
	reBackendPyFastAPIQ   = regexp.MustCompile(`\b([A-Za-z_][A-Za-z0-9_]*)\s*:\s*[^=\n,)]{1,60}=\s*Query\(`)
)

type apiLayerInput struct {
	layerID  string
	rootPath string
	graph    *CodeGraphSummary
}

func emptyAPIConnectionMap() APIConnectionMap {
	return APIConnectionMap{
		Summary: APIConnectionSummary{
			CoveragePercent: 100,
			HealthGrade:     "A",
			Groups:          []APIGroupSummary{},
			Summary:         "Keine Backend-API-Routen oder Frontend-API-Aufrufe erkannt (Note A, 100% Abdeckung).",
		},
		Endpoints:  []APIEndpointConnection{},
		GraphNodes: []GraphNode{},
		GraphEdges: []GraphEdge{},
	}
}

// AnalyzeAPIConnections builds a complete endpoint-by-endpoint API connection map and 3-tier
// API flow subgraph for a single repository's Code Knowledge Graph.
func AnalyzeAPIConnections(g *CodeGraphSummary, rootPath string) APIConnectionMap {
	if g == nil || len(g.Nodes) == 0 {
		return emptyAPIConnectionMap()
	}
	effectiveRoot := strings.TrimSpace(rootPath)
	if effectiveRoot == "" {
		effectiveRoot = strings.TrimSpace(g.RootPath)
	}
	return analyzeAPIConnectionsInternal([]apiLayerInput{
		{
			layerID:  strings.TrimSpace(g.LayerID),
			rootPath: effectiveRoot,
			graph:    g,
		},
	}, g, false)
}

// AnalyzeFederatedAPIConnections matches frontend/client callers across ALL layers/projects
// against backend HTTP routes in ANY other layer/project, revealing cross-project API flows,
// verb/query mismatches, unused endpoints, and a clean 3-tier visualization subgraph.
func AnalyzeFederatedAPIConnections(fed *FederatedGraphSummary) APIConnectionMap {
	if fed == nil {
		return emptyAPIConnectionMap()
	}
	if len(fed.Layers) == 0 {
		if fed.Unified == nil || len(fed.Unified.Nodes) == 0 {
			return emptyAPIConnectionMap()
		}
		return analyzeAPIConnectionsInternal([]apiLayerInput{
			{
				layerID:  "",
				rootPath: fed.Unified.RootPath,
				graph:    fed.Unified,
			},
		}, fed.Unified, true)
	}

	inputs := make([]apiLayerInput, 0, len(fed.Layers))
	for i := range fed.Layers {
		lg := &fed.Layers[i]
		inputs = append(inputs, apiLayerInput{
			layerID:  lg.LayerID,
			rootPath: lg.RootPath,
			graph:    lg,
		})
	}
	return analyzeAPIConnectionsInternal(inputs, fed.Unified, true)
}

func analyzeAPIConnectionsInternal(layers []apiLayerInput, unifiedGraph *CodeGraphSummary, isFederated bool) APIConnectionMap {
	result := emptyAPIConnectionMap()
	if len(layers) == 0 {
		return result
	}

	// 1. Collect all backend HTTP routes across all provided layers.
	allRoutes := make([]contractBackendRoute, 0)
	hasRecognizedAPIRoutes := false
	layerRootByID := make(map[string]string, len(layers))
	layerGraphByID := make(map[string]*CodeGraphSummary, len(layers))

	for _, layer := range layers {
		cleanRoot := cleanSafeRoot(layer.rootPath)
		layerRootByID[layer.layerID] = cleanRoot
		layerGraphByID[layer.layerID] = layer.graph
		if layer.graph == nil {
			continue
		}
		for _, n := range layer.graph.Nodes {
			br, ok := contractParseBackendRoute(n)
			if !ok {
				continue
			}
			routeLayer := layer.layerID
			if routeLayer == "" {
				if lPrefix, _ := splitNamespacedNodeID(n.ID); lPrefix != "" {
					routeLayer = lPrefix
				}
			}
			br.layer = routeLayer
			if isFederated && layer.layerID != "" && !strings.Contains(br.nodeID, "::") {
				br.nodeID = namespaceNodeID(layer.layerID, n.ID)
			}
			if contractIsRecognizedAPIPath(br.normPath) {
				hasRecognizedAPIRoutes = true
			}
			allRoutes = append(allRoutes, br)
		}
	}

	backendRoutes := make([]contractBackendRoute, 0, len(allRoutes))
	backendByNodeID := make(map[string]contractBackendRoute, len(allRoutes))
	for _, br := range allRoutes {
		if hasRecognizedAPIRoutes && !contractIsRecognizedAPIPath(br.normPath) {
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
		if backendRoutes[i].layer != backendRoutes[j].layer {
			return backendRoutes[i].layer < backendRoutes[j].layer
		}
		return backendRoutes[i].nodeID < backendRoutes[j].nodeID
	})

	// 2. Collect frontend API calls across all layers (direct file scan + graph edges fallback).
	type callKey struct {
		layer    string
		file     string
		normPath string
		method   string
	}
	callMap := make(map[callKey]contractFrontendCall)
	hasDirectScan := make(map[string]bool)

	addCall := func(c contractFrontendCall) {
		if c.frontendFile == "" || c.normPath == "" {
			return
		}
		k := callKey{layer: c.layer, file: c.frontendFile, normPath: c.normPath, method: c.method}
		if existing, exists := callMap[k]; exists {
			for _, qp := range c.queryParams {
				existing.queryParams = appendUnique(existing.queryParams, qp)
			}
			if existing.responseType == "" && c.responseType != "" {
				existing.responseType = c.responseType
			}
			if existing.requestType == "" && c.requestType != "" {
				existing.requestType = c.requestType
			}
			if existing.line == 0 && c.line > 0 {
				existing.line = c.line
			}
			callMap[k] = existing
			return
		}
		callMap[k] = c
	}

	// Source B: direct scan of TS/JS frontend files in each layer's rootPath.
	for _, layer := range layers {
		cleanRoot := layerRootByID[layer.layerID]
		if cleanRoot == "" || layer.graph == nil {
			continue
		}
		for _, n := range layer.graph.Nodes {
			if !contractIsFrontendFileNode(n) {
				continue
			}
			relFile := contractNodeFilePath(n)
			if relFile == "" || isTestFile(relFile) || config.IsProtectedPath(relFile) {
				continue
			}
			raw, ok := contractReadSafeFile(cleanRoot, relFile)
			if !ok {
				continue
			}
			callerLayer := layer.layerID
			if callerLayer == "" {
				if lPrefix, _ := splitNamespacedNodeID(n.ID); lPrefix != "" {
					callerLayer = lPrefix
				}
			}
			hasDirectScan[callerLayer+"\x00"+relFile] = true
			for _, c := range contractExtractFrontendCalls(relFile, raw) {
				c.layer = callerLayer
				addCall(c)
			}
		}
	}

	// Source A: graph edges fallback (covers synthetic graphs or layers without disk access).
	scanGraphEdges := func(g *CodeGraphSummary, defaultLayer string) {
		if g == nil {
			return
		}
		nodeByID := make(map[string]GraphNode, len(g.Nodes))
		for _, n := range g.Nodes {
			nodeByID[n.ID] = n
		}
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
			callerLayer := defaultLayer
			if callerLayer == "" {
				if lPrefix, _ := splitNamespacedNodeID(fromNode.ID); lPrefix != "" {
					callerLayer = lPrefix
				}
			}
			targetID := e.To
			if isFederated && defaultLayer != "" && !strings.Contains(targetID, "::") {
				targetID = namespaceNodeID(defaultLayer, targetID)
			}
			br, okRoute := backendByNodeID[targetID]
			if !okRoute {
				continue
			}
			if hasDirectScan[callerLayer+"\x00"+relFile] {
				covered := false
				for k := range callMap {
					if k.layer == callerLayer && k.file == relFile && contractPathsMatch(k.normPath, br) {
						covered = true
						break
					}
				}
				if covered {
					continue
				}
			}
			addCall(contractFrontendCall{
				frontendFile: relFile,
				layer:        callerLayer,
				method:       br.method,
				rawURL:       br.rawPath,
				normPath:     br.normPath,
			})
		}
	}

	for _, layer := range layers {
		scanGraphEdges(layer.graph, layer.layerID)
	}
	if isFederated && unifiedGraph != nil {
		scanGraphEdges(unifiedGraph, "")
	}

	// Deduplicate untyped calls when an explicitly typed call exists for the same (layer, file, normPath).
	typedPairs := make(map[string]bool)
	for k := range callMap {
		if k.method != "" {
			typedPairs[k.layer+"\x00"+k.file+"\x00"+k.normPath] = true
		}
	}
	frontendCalls := make([]contractFrontendCall, 0, len(callMap))
	for k, c := range callMap {
		if k.method == "" && typedPairs[k.layer+"\x00"+k.file+"\x00"+k.normPath] {
			continue
		}
		frontendCalls = append(frontendCalls, c)
	}
	sort.Slice(frontendCalls, func(i, j int) bool {
		if frontendCalls[i].layer != frontendCalls[j].layer {
			return frontendCalls[i].layer < frontendCalls[j].layer
		}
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

	// 3. Extract backend handler query parameters once per backend route (caching file reads).
	srcCache := &apiSrcCache{
		files:     map[string]*apiSrcFile{},
		goPkgs:    map[*CodeGraphSummary]map[string][]string{},
		pkgBodies: map[apiPkgHandlerKey]string{},
	}
	backendQueryParams := make(map[string][]string, len(backendRoutes))
	for _, br := range backendRoutes {
		cleanRoot := layerRootByID[br.layer]
		if cleanRoot == "" || br.file == "" {
			continue
		}
		lg := layerGraphByID[br.layer]
		qParams := extractBackendHandlerQueryParams(cleanRoot, br.file, br.line, br.handler, lg, srcCache)
		if len(qParams) > 0 {
			backendQueryParams[br.nodeID] = qParams
		}
	}

	// 4. Initialize endpoint connection records for every backend route.
	endpointsByRouteID := make(map[string]*APIEndpointConnection, len(backendRoutes))
	endpointOrder := make([]string, 0, len(backendRoutes))
	for _, br := range backendRoutes {
		ep := &APIEndpointConnection{
			ID:                 br.nodeID,
			Method:             br.method,
			Path:               br.rawPath,
			NormPath:           br.normPath,
			Group:              extractAPIGroup(br.normPath),
			Status:             "unused_route",
			BackendLayer:       br.layer,
			BackendFile:        br.file,
			BackendLine:        br.line,
			BackendHandler:     br.handler,
			BackendQueryParams: backendQueryParams[br.nodeID],
			FrontendCallers:    []APICallerInfo{},
			MismatchDetails:    []string{},
			GraphNodeID:        br.nodeID,
		}
		endpointsByRouteID[br.nodeID] = ep
		endpointOrder = append(endpointOrder, br.nodeID)
	}

	// Track matched routes, method mismatches (possibly virtual when the backend route also has a valid matched caller), and broken calls.
	matchedBackendIDs := make(map[string]bool, len(backendRoutes))
	mismatchedBackendCalls := make(map[string][]contractFrontendCall) // routeID -> mismatched callers
	brokenByKey := make(map[string]*APIEndpointConnection)
	brokenOrder := make([]string, 0)
	crossRepoCount := 0
	seenCrossRepo := make(map[string]bool)
	links := 0 // matched + method-mismatch callers recorded, bounded by contractMaxLinks

	recordCrossRepo := func(callerLayer, callerFile, backendLayer, endpointID string) {
		if callerLayer == "" || backendLayer == "" || callerLayer == backendLayer {
			return
		}
		key := callerLayer + "\x00" + callerFile + "\x00" + backendLayer + "\x00" + endpointID
		if !seenCrossRepo[key] {
			seenCrossRepo[key] = true
			crossRepoCount++
		}
	}

	for _, call := range frontendCalls {
		matches, mismatched, dropped := contractMatchRoutes(call, backendRoutes)
		trunc.dropRoutes(dropped)
		switch {
		case len(matches) > 0:
			for _, br := range matches {
				matchedBackendIDs[br.nodeID] = true
				ep := endpointsByRouteID[br.nodeID]
				ep.Status = "matched"
				if links >= contractMaxLinks {
					trunc.droppedLinks++
					continue
				}
				links++

				caller := APICallerInfo{
					Layer:        call.layer,
					File:         call.frontendFile,
					Line:         call.line,
					Method:       call.method,
					RawURL:       call.rawURL,
					QueryParams:  append([]string(nil), call.queryParams...),
					ResponseType: call.responseType,
					RequestType:  call.requestType,
					Status:       "matched",
				}
				if caller.Method == "" {
					caller.Method = br.method
				}

				// Static query parameter alignment check (e.g. frontend sends ?search= while backend reads ?q=).
				if len(ep.BackendQueryParams) > 0 && len(caller.QueryParams) > 0 {
					beSet := make(map[string]bool, len(ep.BackendQueryParams))
					for _, bp := range ep.BackendQueryParams {
						beSet[bp] = true
					}
					var unknownParams []string
					for _, fp := range caller.QueryParams {
						if !beSet[fp] {
							unknownParams = append(unknownParams, fp)
						}
					}
					if len(unknownParams) > 0 {
						msg := fmt.Sprintf(
							"Query-Parameter-Konflikt: %s sendet %s, Backend (%s) liest %s",
							caller.File,
							strings.Join(unknownParams, ", "),
							br.handlerOrFile(),
							strings.Join(ep.BackendQueryParams, ", "),
						)
						caller.Note = msg
						ep.MismatchDetails = appendUnique(ep.MismatchDetails, msg)
					}
				}

				ep.FrontendCallers = append(ep.FrontendCallers, caller)
				recordCrossRepo(call.layer, call.frontendFile, br.layer, ep.ID)
			}

		case len(mismatched) > 0:
			// Attach to the first path-matched backend route (keeping deterministic ownership).
			primary := mismatched[0]
			mismatchedBackendCalls[primary.nodeID] = append(mismatchedBackendCalls[primary.nodeID], call)
			recordCrossRepo(call.layer, call.frontendFile, primary.layer, primary.nodeID)

		default:
			verb := call.method
			if verb == "" {
				verb = "ANY"
			}
			bKey := "broken:" + verb + " " + call.normPath
			ep, exists := brokenByKey[bKey]
			if !exists {
				ep = &APIEndpointConnection{
					ID:              bKey,
					Method:          verb,
					Path:            call.normPath,
					NormPath:        call.normPath,
					Group:           extractAPIGroup(call.normPath),
					Status:          "broken_call",
					FrontendCallers: []APICallerInfo{},
					MismatchDetails: []string{
						fmt.Sprintf("Keine registrierte Backend-Route für %s %s gefunden.", verb, call.normPath),
					},
					GraphNodeID: bKey,
				}
				brokenByKey[bKey] = ep
				brokenOrder = append(brokenOrder, bKey)
			}
			ep.FrontendCallers = append(ep.FrontendCallers, APICallerInfo{
				Layer:        call.layer,
				File:         call.frontendFile,
				Line:         call.line,
				Method:       verb,
				RawURL:       call.rawURL,
				QueryParams:  append([]string(nil), call.queryParams...),
				ResponseType: call.responseType,
				RequestType:  call.requestType,
				Status:       "broken_call",
				Note:         fmt.Sprintf("Backend-Route für %s %s fehlt.", verb, call.normPath),
			})
		}
	}

	// Reconcile HTTP verb mismatches:
	// - If the path-matched backend route has NO valid matched callers, mark that endpoint as "method_mismatch".
	// - If the backend route ALSO has valid matched callers, emit a dedicated "method_mismatch" endpoint entry
	//   for the conflicting verb so both the working contract and the broken verb are clearly visible!
	virtualMismatches := make([]*APIEndpointConnection, 0)
	for _, routeID := range endpointOrder {
		badCalls := mismatchedBackendCalls[routeID]
		if len(badCalls) == 0 {
			continue
		}
		ep := endpointsByRouteID[routeID]
		if !matchedBackendIDs[routeID] {
			ep.Status = "method_mismatch"
			for _, call := range badCalls {
				if links >= contractMaxLinks {
					trunc.droppedLinks++
					continue
				}
				links++
				msg := fmt.Sprintf("HTTP-Methoden-Konflikt: Frontend (%s) ruft %s auf, Backend definiert nur %s %s.",
					call.frontendFile, call.method, ep.Method, ep.Path)
				ep.MismatchDetails = appendUnique(ep.MismatchDetails, msg)
				ep.FrontendCallers = append(ep.FrontendCallers, APICallerInfo{
					Layer:        call.layer,
					File:         call.frontendFile,
					Line:         call.line,
					Method:       call.method,
					RawURL:       call.rawURL,
					QueryParams:  append([]string(nil), call.queryParams...),
					ResponseType: call.responseType,
					RequestType:  call.requestType,
					Status:       "method_mismatch",
					Note:         msg,
				})
			}
		} else {
			byVerb := make(map[string]*APIEndpointConnection)
			verbOrder := make([]string, 0)
			for _, call := range badCalls {
				if links >= contractMaxLinks {
					trunc.droppedLinks++
					continue
				}
				links++
				vKey := fmt.Sprintf("mismatch:%s %s", call.method, call.normPath)
				if ep.BackendLayer != "" {
					vKey = ep.BackendLayer + "::" + vKey
				}
				vep, ok := byVerb[vKey]
				if !ok {
					vep = &APIEndpointConnection{
						ID:                 vKey,
						Method:             call.method,
						Path:               call.normPath,
						NormPath:           call.normPath,
						Group:              ep.Group,
						Status:             "method_mismatch",
						BackendLayer:       ep.BackendLayer,
						BackendFile:        ep.BackendFile,
						BackendLine:        ep.BackendLine,
						BackendHandler:     ep.BackendHandler,
						BackendQueryParams: append([]string(nil), ep.BackendQueryParams...),
						FrontendCallers:    []APICallerInfo{},
						MismatchDetails:    []string{},
						GraphNodeID:        ep.GraphNodeID,
					}
					byVerb[vKey] = vep
					verbOrder = append(verbOrder, vKey)
				}
				msg := fmt.Sprintf("HTTP-Methoden-Konflikt: Frontend (%s) ruft %s auf, Backend definiert nur %s %s.",
					call.frontendFile, call.method, ep.Method, ep.Path)
				vep.MismatchDetails = appendUnique(vep.MismatchDetails, msg)
				vep.FrontendCallers = append(vep.FrontendCallers, APICallerInfo{
					Layer:        call.layer,
					File:         call.frontendFile,
					Line:         call.line,
					Method:       call.method,
					RawURL:       call.rawURL,
					QueryParams:  append([]string(nil), call.queryParams...),
					ResponseType: call.responseType,
					RequestType:  call.requestType,
					Status:       "method_mismatch",
					Note:         msg,
				})
			}
			for _, vKey := range verbOrder {
				virtualMismatches = append(virtualMismatches, byVerb[vKey])
			}
		}
	}

	notAnalyzed := 0
	for _, id := range endpointOrder {
		if ep := endpointsByRouteID[id]; ep.Status == "unused_route" && trunc.unanalysed(id) {
			ep.Status = "not_analyzed"
			ep.MismatchDetails = append(ep.MismatchDetails, "Wegen eines Analyse-Limits nicht vollständig abgeglichen – möglicherweise doch genutzt.")
			notAnalyzed++
		}
	}
	truncationNote := trunc.note(notAnalyzed)

	// 5. Assemble sorted Endpoints slice and domain Group summaries.
	endpoints := make([]APIEndpointConnection, 0, len(endpointOrder)+len(virtualMismatches)+len(brokenOrder))
	for _, id := range endpointOrder {
		ep := endpointsByRouteID[id]
		sortAPICallers(ep.FrontendCallers)
		endpoints = append(endpoints, *ep)
	}
	for _, vep := range virtualMismatches {
		sortAPICallers(vep.FrontendCallers)
		endpoints = append(endpoints, *vep)
	}
	for _, bKey := range brokenOrder {
		bep := brokenByKey[bKey]
		sortAPICallers(bep.FrontendCallers)
		endpoints = append(endpoints, *bep)
	}

	sort.Slice(endpoints, func(i, j int) bool {
		ri, rj := apiEndpointStatusRank(endpoints[i].Status), apiEndpointStatusRank(endpoints[j].Status)
		if ri != rj {
			return ri < rj
		}
		if endpoints[i].Group != endpoints[j].Group {
			return endpoints[i].Group < endpoints[j].Group
		}
		if endpoints[i].NormPath != endpoints[j].NormPath {
			return endpoints[i].NormPath < endpoints[j].NormPath
		}
		if endpoints[i].Method != endpoints[j].Method {
			return endpoints[i].Method < endpoints[j].Method
		}
		return endpoints[i].ID < endpoints[j].ID
	})

	groupMap := make(map[string]*APIGroupSummary)
	matchedEndpoints := 0
	methodMismatchEndpoints := 0
	brokenEndpoints := 0
	unusedEndpoints := 0

	for _, ep := range endpoints {
		grp, exists := groupMap[ep.Group]
		if !exists {
			grp = &APIGroupSummary{Group: ep.Group}
			groupMap[ep.Group] = grp
		}
		grp.TotalEndpoints++
		grp.CallerCount += len(ep.FrontendCallers)
		switch ep.Status {
		case "matched":
			matchedEndpoints++
			grp.MatchedCount++
		case "method_mismatch":
			methodMismatchEndpoints++
			grp.MethodMismatchCount++
		case "broken_call":
			brokenEndpoints++
			grp.BrokenCallCount++
		case "unused_route":
			unusedEndpoints++
			grp.UnusedRouteCount++
		}
	}

	groups := make([]APIGroupSummary, 0, len(groupMap))
	for _, grp := range groupMap {
		groups = append(groups, *grp)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].TotalEndpoints != groups[j].TotalEndpoints {
			return groups[i].TotalEndpoints > groups[j].TotalEndpoints
		}
		return groups[i].Group < groups[j].Group
	})

	coverage := 100
	if len(backendRoutes) > 0 {
		coverage = (len(matchedBackendIDs) * 100) / len(backendRoutes)
	}
	healthGrade := contractComputeHealthGrade(brokenEndpoints+methodMismatchEndpoints, coverage)

	summaryText := fmt.Sprintf(
		"API-Verbindungs-Map Note %s (%d%% Abdeckung: %d/%d Backend-Routen genutzt): %d gematcht, %d Methoden-Konflikte, %d defekte Aufrufe, %d ungenutzt über %d Gruppen.",
		healthGrade, coverage, len(matchedBackendIDs), len(backendRoutes),
		matchedEndpoints, methodMismatchEndpoints, brokenEndpoints, unusedEndpoints, len(groups),
	)
	if len(endpoints) == 0 {
		summaryText = "Keine Backend-API-Routen oder Frontend-API-Aufrufe erkannt (Note A, 100% Abdeckung)."
	} else if crossRepoCount > 0 {
		summaryText = fmt.Sprintf("%s Cross-Projekt-Verbindungen: %d.", summaryText, crossRepoCount)
	}
	if truncationNote != "" {
		summaryText += " " + truncationNote
	}

	// 6. Build dedicated 3-tier API Flow Subgraph:
	//    Frontend Component --(IMPORTS/INJECTS/CALLS)--> Frontend Service --(CALLS/METHOD_MISMATCH/BROKEN_CALL)--> API Endpoint --(HANDLED_BY)--> Backend Handler
	graphNodes, graphEdges := buildAPIFlowSubgraph(endpoints, unifiedGraph, layers, isFederated)

	return APIConnectionMap{
		Summary: APIConnectionSummary{
			TotalEndpoints:       len(endpoints),
			TotalBackendRoutes:   len(backendRoutes),
			TotalFrontendCalls:   len(frontendCalls),
			MatchedCount:         matchedEndpoints,
			MethodMismatchCount:  methodMismatchEndpoints,
			BrokenCallCount:      brokenEndpoints,
			UnusedRouteCount:     unusedEndpoints,
			NotAnalyzedCount:     notAnalyzed,
			CrossRepoConnections: crossRepoCount,
			CoveragePercent:      coverage,
			HealthGrade:          healthGrade,
			Groups:               groups,
			Summary:              summaryText,
		},
		Endpoints:      endpoints,
		GraphNodes:     graphNodes,
		GraphEdges:     graphEdges,
		Truncated:      truncationNote != "",
		TruncationNote: truncationNote,
	}
}

func (br contractBackendRoute) handlerOrFile() string {
	if br.handler != "" {
		return br.handler
	}
	return br.file
}

func cleanSafeRoot(rootPath string) string {
	r := strings.TrimSpace(rootPath)
	if r == "" {
		return ""
	}
	r = filepath.Clean(r)
	if isProtectedCodegraphPath(r) {
		return ""
	}
	return r
}

func splitNamespacedNodeID(id string) (layer, raw string) {
	if idx := strings.Index(id, "::"); idx > 0 {
		return id[:idx], id[idx+2:]
	}
	return "", id
}

func extractAPIGroup(normPath string) string {
	segs := contractSplitSegments(normPath)
	if len(segs) == 0 {
		return "/"
	}
	first := strings.ToLower(segs[0])
	if first == "api" && len(segs) >= 2 {
		if reContractVersionPrefix.MatchString("/"+segs[1]) && len(segs) >= 3 {
			return "/api/" + segs[1] + "/" + segs[2]
		}
		return "/api/" + segs[1]
	}
	if reContractVersionPrefix.MatchString("/"+first) && len(segs) >= 2 {
		return "/" + segs[0] + "/" + segs[1]
	}
	return "/" + segs[0]
}

func apiEndpointStatusRank(status string) int {
	switch status {
	case "broken_call":
		return 0
	case "method_mismatch":
		return 1
	case "matched":
		return 2
	case "unused_route":
		return 3
	case "not_analyzed":
		return 4
	default:
		return 4
	}
}

func sortAPICallers(callers []APICallerInfo) {
	sort.Slice(callers, func(i, j int) bool {
		if callers[i].Layer != callers[j].Layer {
			return callers[i].Layer < callers[j].Layer
		}
		if callers[i].File != callers[j].File {
			return callers[i].File < callers[j].File
		}
		if callers[i].Line != callers[j].Line {
			return callers[i].Line < callers[j].Line
		}
		return callers[i].Method < callers[j].Method
	})
}

// apiSrcCache holds per-analysis parsed backend files and handler lookups: generated repos register
// thousands of routes per file, and rescanning the file (and its package) per route was quadratic.
type apiSrcCache struct {
	files     map[string]*apiSrcFile                    // rootPath + "\x00" + rel; nil when unreadable
	goPkgs    map[*CodeGraphSummary]map[string][]string // package dir -> non-test Go files in graph order
	pkgBodies map[apiPkgHandlerKey]string               // handler body found in a sibling file of the package
}

type apiPkgHandlerKey struct {
	g             *CodeGraphSummary
	dir, function string
}

type apiSrcFile struct {
	lines    []string
	tokLines map[string][]int  // identifier -> ascending indices of the lines containing it
	bodies   map[string]string // handler name -> body, "" when not declared in this file
}

func isAPIIdentRune(r rune) bool {
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func newAPISrcFile(raw []byte) *apiSrcFile {
	f := &apiSrcFile{lines: strings.Split(string(raw), "\n"), tokLines: map[string][]int{}, bodies: map[string]string{}}
	for i, line := range f.lines {
		for _, tok := range strings.FieldsFunc(line, func(r rune) bool { return !isAPIIdentRune(r) }) {
			if idx := f.tokLines[tok]; len(idx) == 0 || idx[len(idx)-1] != i {
				f.tokLines[tok] = append(idx, i)
			}
		}
	}
	return f
}

func (f *apiSrcFile) handlerBody(name, ext string) string {
	body, ok := f.bodies[name]
	if !ok {
		body = extractHandlerBodySnippet(f, name, ext)
		f.bodies[name] = body
	}
	return body
}

// extractBackendHandlerQueryParams inspects the backend handler function body (in Go, TS/JS, or Python)
// to extract statically accessed query parameter keys (e.g. `r.URL.Query().Get("q")`, `req.query.search`).
func extractBackendHandlerQueryParams(
	rootPath string,
	backendFile string,
	backendLine int,
	handlerName string,
	g *CodeGraphSummary,
	cache *apiSrcCache,
) []string {
	readCached := func(rel string) *apiSrcFile {
		key := rootPath + "\x00" + rel
		if cached, ok := cache.files[key]; ok {
			return cached
		}
		var f *apiSrcFile
		if raw, ok := contractReadSafeFile(rootPath, rel); ok {
			f = newAPISrcFile(raw)
		}
		cache.files[key] = f
		return f
	}

	src := readCached(backendFile)
	if src == nil {
		return nil
	}

	shortHandler := handlerName
	if dot := strings.LastIndexByte(shortHandler, '.'); dot >= 0 {
		shortHandler = shortHandler[dot+1:]
	}
	shortHandler = strings.TrimSpace(shortHandler)

	ext := strings.ToLower(path.Ext(backendFile))
	body := ""
	if shortHandler != "" {
		body = src.handlerBody(shortHandler, ext)
		// For Go, the route registration file often references a handler method in another file of the same package.
		if body == "" && ext == ".go" && g != nil {
			pkgFiles, ok := cache.goPkgs[g]
			if !ok {
				pkgFiles = map[string][]string{}
				for _, n := range g.Nodes {
					if n.Kind == "file" && n.Language == "go" && n.File != "" && !isTestFile(n.File) {
						pkgFiles[path.Dir(n.File)] = append(pkgFiles[path.Dir(n.File)], n.File)
					}
				}
				cache.goPkgs[g] = pkgFiles
			}
			// backendFile does not declare the handler (body is empty), so the first declaring
			// sibling is the same for every route of the package.
			key := apiPkgHandlerKey{g: g, dir: path.Dir(backendFile), function: shortHandler}
			found, cached := cache.pkgBodies[key]
			for _, rel := range pkgFiles[key.dir] {
				if cached || found != "" {
					break
				}
				if other := readCached(rel); other != nil && rel != backendFile {
					found = other.handlerBody(shortHandler, ext)
				}
			}
			cache.pkgBodies[key] = found
			body = found
		}
	}
	if body == "" && backendLine > 0 {
		// Inline anonymous handler fallback (e.g. app.get('/api/x', (req, res) => { ... })).
		body = extractInlineRouteSnippet(src.lines, backendLine)
	}
	if body == "" {
		return nil
	}

	var params []string
	switch ext {
	case ".go":
		for _, m := range reBackendGoQueryGet.FindAllStringSubmatch(body, -1) {
			if len(m) > 1 {
				params = appendUnique(params, m[1])
			}
		}
		for _, m := range reBackendGoFormVal.FindAllStringSubmatch(body, -1) {
			if len(m) > 1 {
				params = appendUnique(params, m[1])
			}
		}
		for _, m := range reBackendGoFrameworkQ.FindAllStringSubmatch(body, -1) {
			if len(m) > 1 {
				params = appendUnique(params, m[1])
			}
		}
	case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs":
		for _, m := range reBackendJSReqQuery.FindAllStringSubmatch(body, -1) {
			if len(m) > 1 {
				params = appendUnique(params, m[1])
			}
		}
		for _, m := range reBackendJSReqQueryBr.FindAllStringSubmatch(body, -1) {
			if len(m) > 1 {
				params = appendUnique(params, m[1])
			}
		}
		for _, m := range reBackendJSDestructQ.FindAllStringSubmatch(body, -1) {
			if len(m) > 1 {
				for _, part := range strings.Split(m[1], ",") {
					p := strings.TrimSpace(part)
					if colon := strings.IndexByte(p, ':'); colon > 0 {
						p = strings.TrimSpace(p[:colon])
					}
					if eq := strings.IndexByte(p, '='); eq > 0 {
						p = strings.TrimSpace(p[:eq])
					}
					if p != "" && !strings.HasPrefix(p, "...") {
						params = appendUnique(params, p)
					}
				}
			}
		}
		for _, m := range reBackendNestQueryDec.FindAllStringSubmatch(body, -1) {
			if len(m) > 1 {
				params = appendUnique(params, m[1])
			}
		}
		for _, m := range reBackendHonoQuery.FindAllStringSubmatch(body, -1) {
			if len(m) > 1 {
				params = appendUnique(params, m[1])
			}
		}
	case ".py":
		for _, m := range reBackendPyQueryGet.FindAllStringSubmatch(body, -1) {
			if len(m) > 1 {
				params = appendUnique(params, m[1])
			}
		}
		for _, m := range reBackendPyFastAPIQ.FindAllStringSubmatch(body, -1) {
			if len(m) > 1 {
				params = appendUnique(params, m[1])
			}
		}
	}

	sort.Strings(params)
	return params
}

func extractHandlerBodySnippet(src *apiSrcFile, handlerName, ext string) string {
	lines := src.lines
	// The patterns below put non-identifier characters (or line start) around the name, so only
	// lines holding it as a whole token can match; a name that is no identifier declares nothing.
	if strings.IndexFunc(handlerName, func(r rune) bool { return !isAPIIdentRune(r) }) >= 0 {
		return ""
	}
	candidates := src.tokLines[handlerName]
	if len(candidates) == 0 {
		return ""
	}
	escaped := regexp.QuoteMeta(handlerName)
	var declRe *regexp.Regexp
	switch ext {
	case ".go":
		declRe = regexp.MustCompile(`^\s*func\s+(?:\([^)]*\)\s*)?` + escaped + `\s*\(`)
	case ".py":
		declRe = regexp.MustCompile(`^(\s*)(?:async\s+)?def\s+` + escaped + `\s*\(`)
	default:
		declRe = regexp.MustCompile(`^\s*(?:export\s+)?(?:public\s+|private\s+|protected\s+)?(?:async\s+)?(?:function\s+)?` + escaped + `\s*(?:<[^>]*>)?\s*\(|^\s*(?:export\s+)?(?:const|let|var)\s+` + escaped + `\s*=`)
	}

	startIdx := -1
	pyIndent := 0
	for _, i := range candidates {
		if m := declRe.FindStringSubmatch(lines[i]); m != nil {
			startIdx = i
			if ext == ".py" && len(m) > 1 {
				pyIndent = len(m[1])
			}
			break
		}
	}
	if startIdx < 0 {
		return ""
	}

	if ext == ".py" {
		endIdx := min(len(lines), startIdx+80)
		for i := startIdx + 1; i < endIdx; i++ {
			trimmed := strings.TrimSpace(lines[i])
			if trimmed == "" || strings.HasPrefix(trimmed, "#") {
				continue
			}
			indent := len(lines[i]) - len(strings.TrimLeft(lines[i], " \t"))
			if indent <= pyIndent {
				return strings.Join(lines[startIdx:i], "\n")
			}
		}
		return strings.Join(lines[startIdx:endIdx], "\n")
	}

	// Brace-delimited Go / JS / TS function extraction (capped at 120 lines).
	depth := 0
	opened := false
	endIdx := min(len(lines), startIdx+120)
	for i := startIdx; i < endIdx; i++ {
		for _, ch := range lines[i] {
			if ch == '{' {
				depth++
				opened = true
			} else if ch == '}' {
				depth--
			}
		}
		if opened && depth <= 0 {
			return strings.Join(lines[startIdx:i+1], "\n")
		}
	}
	return strings.Join(lines[startIdx:endIdx], "\n")
}

func extractInlineRouteSnippet(lines []string, startLine int) string {
	if startLine <= 0 || startLine > len(lines) {
		return ""
	}
	startIdx := startLine - 1
	endIdx := min(len(lines), startIdx+35)
	depth := 0
	opened := false
	for i := startIdx; i < endIdx; i++ {
		for _, ch := range lines[i] {
			if ch == '{' {
				depth++
				opened = true
			} else if ch == '}' {
				depth--
			}
		}
		if opened && depth <= 0 {
			return strings.Join(lines[startIdx:i+1], "\n")
		}
	}
	return strings.Join(lines[startIdx:endIdx], "\n")
}

// buildAPIFlowSubgraph produces a clean, directed 3-tier subgraph ready for canvas visualization:
// Tier 1 (Frontend Components / Services) -> Tier 2 (API Endpoints) -> Tier 3 (Backend Handlers).
func buildAPIFlowSubgraph(
	endpoints []APIEndpointConnection,
	unified *CodeGraphSummary,
	layers []apiLayerInput,
	isFederated bool,
) ([]GraphNode, []GraphEdge) {
	if len(endpoints) == 0 {
		return []GraphNode{}, []GraphEdge{}
	}

	// Build full node lookup and incoming/outgoing adjacency from unified (or single) graph
	// so we can include 1-hop upstream Frontend Components and 1-hop downstream Backend Services.
	sourceNodes := make(map[string]GraphNode)
	incomingByID := make(map[string][]GraphEdge)
	if unified != nil {
		for _, n := range unified.Nodes {
			sourceNodes[n.ID] = n
		}
		for _, e := range unified.Edges {
			incomingByID[e.To] = append(incomingByID[e.To], e)
		}
	} else {
		for _, layer := range layers {
			if layer.graph == nil {
				continue
			}
			for _, n := range layer.graph.Nodes {
				id := n.ID
				if isFederated && layer.layerID != "" && !strings.Contains(id, "::") {
					id = namespaceNodeID(layer.layerID, id)
				}
				cp := n
				cp.ID = id
				sourceNodes[id] = cp
			}
			for _, e := range layer.graph.Edges {
				fromID, toID := e.From, e.To
				if isFederated && layer.layerID != "" {
					if !strings.Contains(fromID, "::") {
						fromID = namespaceNodeID(layer.layerID, fromID)
					}
					if !strings.Contains(toID, "::") {
						toID = namespaceNodeID(layer.layerID, toID)
					}
				}
				incomingByID[toID] = append(incomingByID[toID], GraphEdge{
					From:       fromID,
					To:         toID,
					Relation:   e.Relation,
					Confidence: e.Confidence,
					Weight:     e.Weight,
				})
			}
		}
	}

	nodeMap := make(map[string]GraphNode)
	type edgeKey struct{ from, to, rel string }
	edgeMap := make(map[edgeKey]GraphEdge)

	ensureNode := func(n GraphNode) {
		if n.ID == "" {
			return
		}
		if _, exists := nodeMap[n.ID]; !exists {
			n.InDegree = 0
			n.OutDegree = 0
			n.Degree = 0
			nodeMap[n.ID] = n
		}
	}

	addSubEdge := func(from, to, rel, conf string) {
		if from == "" || to == "" || from == to {
			return
		}
		if _, ok := nodeMap[from]; !ok {
			return
		}
		if _, ok := nodeMap[to]; !ok {
			return
		}
		k := edgeKey{from: from, to: to, rel: rel}
		if _, exists := edgeMap[k]; !exists {
			edgeMap[k] = GraphEdge{
				From:       from,
				To:         to,
				Relation:   rel,
				Confidence: conf,
			}
		}
	}

	expandedServices := make(map[string]bool)

	for _, ep := range endpoints {
		// Tier 2: API Endpoint node
		epNodeID := ep.ID
		epLabel := strings.TrimSpace(ep.Method + " " + ep.Path)
		epSub := "api:" + ep.Group
		if ep.BackendLayer != "" {
			epSub = ep.BackendLayer + "/api:" + ep.Group
		}
		var epSymbols []string
		if ep.BackendHandler != "" {
			epSymbols = append(epSymbols, ep.BackendHandler)
		}
		epSymbols = append(epSymbols, "status:"+ep.Status)

		if orig, ok := sourceNodes[ep.GraphNodeID]; ok && ep.ID == ep.GraphNodeID {
			cp := orig
			cp.ID = epNodeID
			cp.Label = epLabel
			cp.Kind = "route"
			cp.Subsystem = epSub
			cp.Symbols = epSymbols
			ensureNode(cp)
		} else {
			ensureNode(GraphNode{
				ID:        epNodeID,
				Label:     epLabel,
				Kind:      "route",
				File:      ep.BackendFile,
				Line:      ep.BackendLine,
				Subsystem: epSub,
				Symbols:   epSymbols,
			})
		}

		// Tier 3: Backend Handler File node
		if ep.BackendFile != "" {
			beNodeID := ep.BackendFile
			if isFederated && ep.BackendLayer != "" && !strings.Contains(beNodeID, "::") {
				beNodeID = namespaceNodeID(ep.BackendLayer, ep.BackendFile)
			}
			if orig, ok := sourceNodes[beNodeID]; ok {
				ensureNode(orig)
			} else {
				beSub := computeSubsystem(ep.BackendFile)
				if ep.BackendLayer != "" {
					beSub = ep.BackendLayer + "/" + beSub
				}
				ensureNode(GraphNode{
					ID:        beNodeID,
					Label:     path.Base(ep.BackendFile),
					Kind:      "file",
					File:      ep.BackendFile,
					Line:      ep.BackendLine,
					Subsystem: beSub,
				})
			}
			addSubEdge(epNodeID, beNodeID, "HANDLED_BY", "EXTRACTED")
		}

		// Tier 1: Frontend Caller Services + 1-hop upstream UI Components
		for _, caller := range ep.FrontendCallers {
			if caller.File == "" {
				continue
			}
			feNodeID := caller.File
			if isFederated && caller.Layer != "" && !strings.Contains(feNodeID, "::") {
				feNodeID = namespaceNodeID(caller.Layer, caller.File)
			}
			if orig, ok := sourceNodes[feNodeID]; ok {
				ensureNode(orig)
			} else {
				feSub := computeSubsystem(caller.File)
				if caller.Layer != "" {
					feSub = caller.Layer + "/" + feSub
				}
				ensureNode(GraphNode{
					ID:        feNodeID,
					Label:     path.Base(caller.File),
					Kind:      "file",
					Language:  "typescript",
					File:      caller.File,
					Line:      caller.Line,
					Subsystem: feSub,
				})
			}

			edgeRel := "CALLS"
			edgeConf := "EXTRACTED"
			switch caller.Status {
			case "method_mismatch":
				edgeRel = "METHOD_MISMATCH"
				edgeConf = "EXTRACTED"
			case "broken_call":
				edgeRel = "BROKEN_CALL"
				edgeConf = "EXTRACTED"
			}
			addSubEdge(feNodeID, epNodeID, edgeRel, edgeConf)

			// Include up to 5 upstream Frontend Components/Modules using this Frontend Service (Tier 1a -> Tier 1b).
			if !expandedServices[feNodeID] {
				expandedServices[feNodeID] = true
				addedComp := 0
				for _, inc := range incomingByID[feNodeID] {
					if addedComp >= 5 {
						break
					}
					if inc.Relation != "IMPORTS" && inc.Relation != "INJECTS" && inc.Relation != "CALLS" {
						continue
					}
					compNode, ok := sourceNodes[inc.From]
					if !ok || compNode.Kind != "file" || isTestFile(compNode.File) {
						continue
					}
					ensureNode(compNode)
					addSubEdge(compNode.ID, feNodeID, inc.Relation, inc.Confidence)
					addedComp++
				}
			}
		}
	}

	edges := make([]GraphEdge, 0, len(edgeMap))
	for _, e := range edgeMap {
		edges = append(edges, e)
		fn := nodeMap[e.From]
		fn.OutDegree++
		fn.Degree = fn.InDegree + fn.OutDegree
		nodeMap[e.From] = fn

		tn := nodeMap[e.To]
		tn.InDegree++
		tn.Degree = tn.InDegree + tn.OutDegree
		nodeMap[e.To] = tn
	}
	sortGraphEdges(edges)

	nodes := make([]GraphNode, 0, len(nodeMap))
	for _, n := range nodeMap {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool {
		if nodes[i].Degree != nodes[j].Degree {
			return nodes[i].Degree > nodes[j].Degree
		}
		return nodes[i].ID < nodes[j].ID
	})

	return nodes, edges
}
