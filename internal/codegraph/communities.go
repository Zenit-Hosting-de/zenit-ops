package codegraph

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

const (
	communityMaxIterations = 25
	communityMaxTopNodes   = 5
	communityMaxBridges    = 12
	communityMaxMisplaced  = 20
	misplacedMinEdges      = 2
	misplacedMinAffinity   = 0.65
)

type communityEdge struct {
	fromIdx int
	toIdx   int
	weight  float64
}

type communityDetectionState struct {
	report      CommunityReport
	nodeToComm  map[string]string // nodeID -> GraphCommunity.ID
	commLabels  map[string]string // GraphCommunity.ID -> GraphCommunity.Label
	commDomSubs map[string]string // GraphCommunity.ID -> GraphCommunity.DominantSub
}

// DetectCommunities runs deterministic weighted label propagation (modularity-guided LPAm)
// over code/file/package/route nodes to discover emergent architectural communities,
// compute Newman-Girvan modularity Q, locate bridge nodes, and detect misplaced files.
func DetectCommunities(g *CodeGraphSummary) CommunityReport {
	return detectCommunitiesInternal(g).report
}

func detectCommunitiesInternal(g *CodeGraphSummary) communityDetectionState {
	state := communityDetectionState{
		report: CommunityReport{
			Modularity:     0,
			CommunityCount: 0,
			Communities:    []GraphCommunity{},
			BridgeNodes:    []GraphNode{},
			MisplacedFiles: []MisplacedFile{},
			Summary:        "Keine auswertbaren Code-Knoten für Community-Erkennung vorhanden.",
		},
		nodeToComm:  make(map[string]string),
		commLabels:  make(map[string]string),
		commDomSubs: make(map[string]string),
	}

	if g == nil || len(g.Nodes) == 0 {
		return state
	}

	// 1. Collect eligible nodes in fixed sorted order for full determinism.
	eligible := make([]GraphNode, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		if isCommunityEligibleKind(n.Kind) {
			eligible = append(eligible, n)
		}
	}
	if len(eligible) == 0 {
		return state
	}

	sort.Slice(eligible, func(i, j int) bool {
		return eligible[i].ID < eligible[j].ID
	})

	nCount := len(eligible)
	idToIdx := make(map[string]int, nCount)
	for i, n := range eligible {
		idToIdx[n.ID] = i
	}

	// 2. Build undirected weighted adjacency graph and keep eligible directed edges for metrics.
	adj := make([]map[int]float64, nCount)
	for i := range adj {
		adj[i] = make(map[int]float64)
	}
	deg := make([]float64, nCount)
	directedEdges := make([]communityEdge, 0, len(g.Edges))
	incidentEdges := make([][]int, nCount) // indices into directedEdges

	twoM := 0.0
	for _, e := range g.Edges {
		if e.From == e.To {
			continue
		}
		w, ok := communityEdgeWeight(e.Relation)
		if !ok {
			continue
		}
		u, okU := idToIdx[e.From]
		v, okV := idToIdx[e.To]
		if !okU || !okV {
			continue
		}
		adj[u][v] += w
		adj[v][u] += w
		deg[u] += w
		deg[v] += w
		twoM += 2.0 * w

		eIdx := len(directedEdges)
		directedEdges = append(directedEdges, communityEdge{fromIdx: u, toIdx: v, weight: w})
		incidentEdges[u] = append(incidentEdges[u], eIdx)
		incidentEdges[v] = append(incidentEdges[v], eIdx)
	}

	// 3. Deterministic Weighted Label Propagation (modularity-guided LPAm, up to 25 iterations).
	labels := make([]int, nCount)
	commDeg := make([]float64, nCount)
	for i := 0; i < nCount; i++ {
		labels[i] = i
		commDeg[i] = deg[i]
	}

	if twoM > 0 {
		for iter := 0; iter < communityMaxIterations; iter++ {
			changed := false
			for u := 0; u < nCount; u++ {
				if len(adj[u]) == 0 {
					continue
				}

				oldLbl := labels[u]
				commDeg[oldLbl] -= deg[u]

				labelWeights := make(map[int]float64, len(adj[u])+1)
				for v, w := range adj[u] {
					labelWeights[labels[v]] += w
				}
				if _, exists := labelWeights[oldLbl]; !exists {
					labelWeights[oldLbl] = 0
				}

				bestLbl := oldLbl
				bestGain := -math.MaxFloat64

				// Evaluate every candidate community in deterministic ascending label ID order.
				candLabels := make([]int, 0, len(labelWeights)+1)
				for lbl := range labelWeights {
					candLabels = append(candLabels, lbl)
				}
				if _, exists := labelWeights[u]; !exists && commDeg[u] == 0 {
					candLabels = append(candLabels, u)
				}
				sort.Ints(candLabels)

				for _, lbl := range candLabels {
					wToComm := labelWeights[lbl]
					gain := wToComm - (deg[u]*commDeg[lbl])/twoM
					if gain > bestGain+1e-12 || (math.Abs(gain-bestGain) <= 1e-12 && lbl < bestLbl) {
						bestGain = gain
						bestLbl = lbl
					}
				}

				labels[u] = bestLbl
				commDeg[bestLbl] += deg[u]
				if bestLbl != oldLbl {
					changed = true
				}
			}
			if !changed {
				break
			}
		}
	}

	// 4. Compute Newman-Girvan Modularity Q = (1/(2m)) * sum_{i,j in same comm} (A_ij - k_i*k_j/(2m)).
	modularity := 0.0
	if twoM > 0 {
		commInternalWeight := make(map[int]float64)
		commTotalDeg := make(map[int]float64)
		for u := 0; u < nCount; u++ {
			c := labels[u]
			commTotalDeg[c] += deg[u]
			for v, w := range adj[u] {
				if labels[v] == c {
					commInternalWeight[c] += w
				}
			}
		}
		for c, totK := range commTotalDeg {
			inW := commInternalWeight[c]
			fracDeg := totK / twoM
			modularity += (inW / twoM) - (fracDeg * fracDeg)
		}
	}
	state.report.Modularity = roundFloat(modularity, 4)

	// 5. Group nodes by final community label.
	rawGroups := make(map[int][]int)
	for u := 0; u < nCount; u++ {
		rawGroups[labels[u]] = append(rawGroups[labels[u]], u)
	}

	type groupSummary struct {
		rawLabel      int
		members       []int
		dominantSub   string
		internalEdges int
		externalEdges int
		firstMemberID string
	}

	multiGroups := make([]groupSummary, 0, len(rawGroups))
	allGroups := make([]groupSummary, 0, len(rawGroups))

	// One pass over edges instead of one pass per group (groups x edges on large graphs).
	internalByLabel := make(map[int]int)
	externalByLabel := make(map[int]int)
	for _, ce := range directedEdges {
		lf, lt := labels[ce.fromIdx], labels[ce.toIdx]
		if lf == lt {
			internalByLabel[lf]++
		} else {
			externalByLabel[lf]++
			externalByLabel[lt]++
		}
	}

	buildGroupSummary := func(rawLbl int, members []int) groupSummary {
		domSub := pickDominantSubsystem(eligible, members)
		internal := internalByLabel[rawLbl]
		external := externalByLabel[rawLbl]

		firstID := eligible[members[0]].ID
		for _, m := range members[1:] {
			if eligible[m].ID < firstID {
				firstID = eligible[m].ID
			}
		}

		return groupSummary{
			rawLabel:      rawLbl,
			members:       members,
			dominantSub:   domSub,
			internalEdges: internal,
			externalEdges: external,
			firstMemberID: firstID,
		}
	}

	for rawLbl, members := range rawGroups {
		gs := buildGroupSummary(rawLbl, members)
		allGroups = append(allGroups, gs)
		if len(members) >= 2 {
			multiGroups = append(multiGroups, gs)
		}
	}

	selectedGroups := multiGroups
	if len(selectedGroups) == 0 {
		// Singleton fallback for tiny or edgeless graphs.
		selectedGroups = allGroups
	}

	sort.Slice(selectedGroups, func(i, j int) bool {
		if len(selectedGroups[i].members) != len(selectedGroups[j].members) {
			return len(selectedGroups[i].members) > len(selectedGroups[j].members)
		}
		if selectedGroups[i].internalEdges != selectedGroups[j].internalEdges {
			return selectedGroups[i].internalEdges > selectedGroups[j].internalEdges
		}
		if selectedGroups[i].dominantSub != selectedGroups[j].dominantSub {
			return selectedGroups[i].dominantSub < selectedGroups[j].dominantSub
		}
		return selectedGroups[i].firstMemberID < selectedGroups[j].firstMemberID
	})

	// 6. Count cross-community edges per node for bridge detection.
	crossEdgesCount := make([]int, nCount)
	for _, ce := range directedEdges {
		if labels[ce.fromIdx] != labels[ce.toIdx] {
			crossEdgesCount[ce.fromIdx]++
			crossEdgesCount[ce.toIdx]++
		}
	}

	// 7. Build GraphCommunity structs, index mappings, and collect misplaced files.
	communities := make([]GraphCommunity, 0, len(selectedGroups))
	rawLabelToComm := make(map[int]GraphCommunity, len(selectedGroups))

	for i, gs := range selectedGroups {
		commID := fmt.Sprintf("comm-%d", i+1)
		commLabel := fmt.Sprintf("%s (%d)", gs.dominantSub, len(gs.members))

		memberNodes := make([]GraphNode, 0, len(gs.members))
		subSet := make(map[string]struct{})
		bridgeIdxs := make([]int, 0)

		for _, m := range gs.members {
			node := eligible[m]
			memberNodes = append(memberNodes, node)
			if s := strings.TrimSpace(node.Subsystem); s != "" {
				subSet[s] = struct{}{}
			}
			if crossEdgesCount[m] >= 2 {
				bridgeIdxs = append(bridgeIdxs, m)
			}
			state.nodeToComm[node.ID] = commID
		}

		sortNodesByAuthority(memberNodes)
		topCount := len(memberNodes)
		if topCount > communityMaxTopNodes {
			topCount = communityMaxTopNodes
		}
		topNodes := make([]string, 0, topCount)
		for k := 0; k < topCount; k++ {
			topNodes = append(topNodes, memberNodes[k].ID)
		}

		sort.Slice(bridgeIdxs, func(a, b int) bool {
			ia, ib := bridgeIdxs[a], bridgeIdxs[b]
			if crossEdgesCount[ia] != crossEdgesCount[ib] {
				return crossEdgesCount[ia] > crossEdgesCount[ib]
			}
			if eligible[ia].PageRank != eligible[ib].PageRank {
				return eligible[ia].PageRank > eligible[ib].PageRank
			}
			if eligible[ia].Degree != eligible[ib].Degree {
				return eligible[ia].Degree > eligible[ib].Degree
			}
			return eligible[ia].ID < eligible[ib].ID
		})
		bridgeIDs := make([]string, 0, len(bridgeIdxs))
		for _, bIdx := range bridgeIdxs {
			bridgeIDs = append(bridgeIDs, eligible[bIdx].ID)
		}

		subsystems := make([]string, 0, len(subSet))
		for s := range subSet {
			subsystems = append(subsystems, s)
		}
		sort.Strings(subsystems)

		cohesion := 0.0
		if total := gs.internalEdges + gs.externalEdges; total > 0 {
			cohesion = roundFloat(float64(gs.internalEdges)/float64(total), 4)
		}

		gc := GraphCommunity{
			ID:            commID,
			Label:         commLabel,
			DominantSub:   gs.dominantSub,
			NodeCount:     len(gs.members),
			InternalEdges: gs.internalEdges,
			ExternalEdges: gs.externalEdges,
			Cohesion:      cohesion,
			TopNodes:      topNodes,
			BridgeNodes:   bridgeIDs,
			Subsystems:    subsystems,
		}
		communities = append(communities, gc)
		rawLabelToComm[gs.rawLabel] = gc
		state.commLabels[commID] = commLabel
		state.commDomSubs[commID] = gs.dominantSub
	}

	// 8. Global top bridge nodes (capped at 12).
	allBridgeIdxs := make([]int, 0)
	for u := 0; u < nCount; u++ {
		if crossEdgesCount[u] >= 2 {
			allBridgeIdxs = append(allBridgeIdxs, u)
		}
	}
	sort.Slice(allBridgeIdxs, func(a, b int) bool {
		ia, ib := allBridgeIdxs[a], allBridgeIdxs[b]
		if crossEdgesCount[ia] != crossEdgesCount[ib] {
			return crossEdgesCount[ia] > crossEdgesCount[ib]
		}
		if eligible[ia].PageRank != eligible[ib].PageRank {
			return eligible[ia].PageRank > eligible[ib].PageRank
		}
		if eligible[ia].Degree != eligible[ib].Degree {
			return eligible[ia].Degree > eligible[ib].Degree
		}
		return eligible[ia].ID < eligible[ib].ID
	})
	if len(allBridgeIdxs) > communityMaxBridges {
		allBridgeIdxs = allBridgeIdxs[:communityMaxBridges]
	}
	globalBridges := make([]GraphNode, 0, len(allBridgeIdxs))
	for _, bIdx := range allBridgeIdxs {
		globalBridges = append(globalBridges, eligible[bIdx])
	}

	// 9. Detect misplaced files (file nodes whose community dominant subsystem differs and >=65% edges point there).
	type misplacedEntry struct {
		item       MisplacedFile
		totalEdges int
	}
	misplacedEntries := make([]misplacedEntry, 0)
	for u := 0; u < nCount; u++ {
		node := eligible[u]
		if !strings.EqualFold(node.Kind, "file") {
			continue
		}
		if isTestFilePath(node.File) || isTestFilePath(node.ID) {
			continue
		}
		curSub := strings.TrimSpace(node.Subsystem)
		if isIgnoredMisplacedSubsystem(curSub) {
			continue
		}
		comm, ok := rawLabelToComm[labels[u]]
		if !ok || comm.NodeCount < 2 {
			continue
		}
		domSub := strings.TrimSpace(comm.DominantSub)
		if isIgnoredMisplacedSubsystem(domSub) || strings.EqualFold(domSub, curSub) {
			continue
		}

		inc := incidentEdges[u]
		totalEdges := len(inc)
		if totalEdges < misplacedMinEdges {
			continue
		}
		targetEdges := 0
		for _, eIdx := range inc {
			ce := directedEdges[eIdx]
			otherIdx := ce.toIdx
			if otherIdx == u {
				otherIdx = ce.fromIdx
			}
			if strings.EqualFold(strings.TrimSpace(eligible[otherIdx].Subsystem), domSub) {
				targetEdges++
			}
		}

		affinity := float64(targetEdges) / float64(totalEdges)
		if affinity < misplacedMinAffinity {
			continue
		}

		filePath := node.File
		if filePath == "" {
			filePath = node.ID
		}
		reason := fmt.Sprintf(
			"%.0f%% der Abhängigkeiten (%d/%d Kanten) zeigen in Subsystem %q (Community %s) statt %q.",
			affinity*100.0, targetEdges, totalEdges, domSub, comm.ID, curSub,
		)
		misplacedEntries = append(misplacedEntries, misplacedEntry{
			item: MisplacedFile{
				NodeID:             node.ID,
				File:               filePath,
				CurrentSubsystem:   curSub,
				SuggestedSubsystem: domSub,
				CommunityID:        comm.ID,
				ExternalAffinity:   roundFloat(affinity, 4),
				Reason:             reason,
			},
			totalEdges: totalEdges,
		})
	}

	sort.Slice(misplacedEntries, func(i, j int) bool {
		if misplacedEntries[i].item.ExternalAffinity != misplacedEntries[j].item.ExternalAffinity {
			return misplacedEntries[i].item.ExternalAffinity > misplacedEntries[j].item.ExternalAffinity
		}
		if misplacedEntries[i].totalEdges != misplacedEntries[j].totalEdges {
			return misplacedEntries[i].totalEdges > misplacedEntries[j].totalEdges
		}
		return misplacedEntries[i].item.NodeID < misplacedEntries[j].item.NodeID
	})
	if len(misplacedEntries) > communityMaxMisplaced {
		misplacedEntries = misplacedEntries[:communityMaxMisplaced]
	}
	misplaced := make([]MisplacedFile, 0, len(misplacedEntries))
	for _, entry := range misplacedEntries {
		misplaced = append(misplaced, entry.item)
	}

	state.report.Communities = communities
	state.report.CommunityCount = len(communities)
	state.report.BridgeNodes = globalBridges
	state.report.MisplacedFiles = misplaced
	state.report.Summary = buildCommunitySummary(state.report)

	return state
}

func isCommunityEligibleKind(kind string) bool {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "file", "package", "route":
		return true
	default:
		return false
	}
}

func communityEdgeWeight(relation string) (float64, bool) {
	switch strings.ToUpper(strings.TrimSpace(relation)) {
	case "IMPORTS":
		return 3.0, true
	case "CALLS":
		return 2.5, true
	case "INJECTS":
		return 2.5, true
	case "ROUTES_TO":
		return 2.0, true
	case "USES_TYPE":
		return 1.5, true
	case "CO_CHANGES_WITH":
		return 2.0, true
	case "REFERENCES":
		return 1.0, true
	default:
		return 0, false
	}
}

func isIgnoredMisplacedSubsystem(sub string) bool {
	s := strings.ToLower(strings.TrimSpace(sub))
	return s == "" || s == "root" || s == "docs"
}

func pickDominantSubsystem(nodes []GraphNode, members []int) string {
	counts := make(map[string]int)
	authority := make(map[string]float64)
	for _, m := range members {
		sub := strings.TrimSpace(nodes[m].Subsystem)
		if sub == "" {
			continue
		}
		counts[sub]++
		authority[sub] += nodes[m].PageRank + float64(nodes[m].Degree)*0.001
	}
	if len(counts) == 0 {
		return "root"
	}

	bestSub := ""
	bestCnt := -1
	bestAuth := -1.0
	for sub, cnt := range counts {
		auth := authority[sub]
		if cnt > bestCnt ||
			(cnt == bestCnt && auth > bestAuth+1e-12) ||
			(cnt == bestCnt && math.Abs(auth-bestAuth) <= 1e-12 && sub < bestSub) {
			bestSub = sub
			bestCnt = cnt
			bestAuth = auth
		}
	}
	return bestSub
}

func buildCommunitySummary(report CommunityReport) string {
	if report.CommunityCount == 0 {
		return "Keine zusammenhängenden Communities im Code-Graph erkannt."
	}
	qual := "schwach"
	switch {
	case report.Modularity >= 0.45:
		qual = "stark modular"
	case report.Modularity >= 0.25:
		qual = "gut strukturiert"
	case report.Modularity >= 0.10:
		qual = "moderat gekoppelt"
	}
	return fmt.Sprintf(
		"%d Communities erkannt (Modularität Q=%.2f, %s), %d Brücken-Knoten, %d potenziell falsch platzierte Dateien.",
		report.CommunityCount,
		report.Modularity,
		qual,
		len(report.BridgeNodes),
		len(report.MisplacedFiles),
	)
}
