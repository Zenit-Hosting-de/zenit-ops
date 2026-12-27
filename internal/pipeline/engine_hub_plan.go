package pipeline

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"
)

type hubDispatchTaskEntry struct {
	Subagent           string
	SubtaskPrompt      string
	AcceptanceCriteria []string
	FocusFiles         []string
	AffectedRoutes     []string
	AffectedTests      []string
	DependsOn          []string
	Skip               bool
	SkipReason         string
}

type hubDispatchPlanPayload struct {
	Rationale string
	Tasks     map[string]hubDispatchTaskEntry
}

type jsonObjectCandidate struct {
	raw    string
	fenced bool
}

func extractHubDispatchHasTasks(raw string) bool {
	candidates := extractJSONObjectCandidates(raw)
	for _, cand := range candidates {
		if payload, ok := parseHubDispatchPayload(cand.raw, nil); ok && len(payload.Tasks) > 0 {
			return true
		}
	}
	return false
}

// parseHubDispatchPlan robustly extracts and normalizes a Steuerer Hub JSON dispatch plan
// from raw agent output. It tolerates surrounding prose, trailing STATUS/SUMMARY markers,
// multiple Markdown code fences, and common top-level/per-task schema aliases.
func parseHubDispatchPlan(raw string, base *OrchestratorPlan) *OrchestratorPlan {
	if base == nil || strings.TrimSpace(raw) == "" {
		return nil
	}

	knownExact := make(map[string]string, len(base.Tasks))
	knownFold := make(map[string]string, len(base.Tasks))
	for id := range base.Tasks {
		knownExact[id] = id
		knownFold[strings.ToLower(strings.TrimSpace(id))] = id
	}
	resolveLayerID := func(rawID string) (string, bool) {
		trimmed := strings.TrimSpace(rawID)
		if trimmed == "" {
			return "", false
		}
		if id, ok := knownExact[trimmed]; ok {
			return id, true
		}
		if id, ok := knownFold[strings.ToLower(trimmed)]; ok {
			return id, true
		}
		return "", false
	}

	candidates := extractJSONObjectCandidates(raw)
	if len(candidates) == 0 {
		return nil
	}

	var best *hubDispatchPlanPayload
	bestMatched := -1
	bestFenced := false

	for _, cand := range candidates {
		payload, ok := parseHubDispatchPayload(cand.raw, knownFold)
		if !ok || len(payload.Tasks) == 0 {
			continue
		}
		matched := 0
		for rawID := range payload.Tasks {
			if _, exists := resolveLayerID(rawID); exists {
				matched++
			}
		}
		if len(base.Tasks) > 0 && matched == 0 {
			continue
		}
		if best == nil ||
			matched > bestMatched ||
			(matched == bestMatched && cand.fenced && !bestFenced) ||
			(matched == bestMatched && cand.fenced == bestFenced) {
			best = payload
			bestMatched = matched
			bestFenced = cand.fenced
		}
	}
	if best == nil {
		return nil
	}

	merged := *base
	merged.Tasks = make(map[string]PlannedLayerTask, len(base.Tasks))
	for id, baseTask := range base.Tasks {
		merged.Tasks[id] = baseTask
	}

	for rawID, override := range best.Tasks {
		id, ok := resolveLayerID(rawID)
		if !ok {
			continue
		}
		t := merged.Tasks[id]
		if override.Subagent != "" {
			t.Subagent = override.Subagent
		}
		if override.SubtaskPrompt != "" {
			t.SubtaskPrompt = override.SubtaskPrompt
		}
		if len(override.AcceptanceCriteria) > 0 {
			t.AcceptanceCriteria = append([]string(nil), override.AcceptanceCriteria...)
		}
		if len(override.FocusFiles) > 0 {
			t.FocusFiles = append([]string(nil), override.FocusFiles...)
		}
		if len(override.AffectedRoutes) > 0 {
			t.AffectedRoutes = append([]string(nil), override.AffectedRoutes...)
		}
		if len(override.AffectedTests) > 0 {
			t.AffectedTests = append([]string(nil), override.AffectedTests...)
		}
		if len(override.DependsOn) > 0 {
			deps := make([]string, 0, len(override.DependsOn))
			for _, dep := range override.DependsOn {
				if canonicalDep, found := resolveLayerID(dep); found {
					deps = append(deps, canonicalDep)
				} else if trimmedDep := strings.TrimSpace(dep); trimmedDep != "" {
					deps = append(deps, trimmedDep)
				}
			}
			if len(deps) > 0 {
				t.DependsOn = deps
			}
		}
		t.Skip = override.Skip
		t.SkipReason = override.SkipReason
		merged.Tasks[id] = t
	}

	if strings.TrimSpace(best.Rationale) != "" {
		merged.Rationale = strings.TrimSpace(best.Rationale)
	}

	selected := make([]string, 0, len(base.SelectedLayers))
	for _, id := range base.SelectedLayers {
		if !merged.Tasks[id].Skip {
			selected = append(selected, id)
		}
	}
	if len(selected) > 0 {
		merged.SelectedLayers = selected
	}
	return &merged
}

func extractJSONObjectCandidates(raw string) []jsonObjectCandidate {
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	seen := make(map[string]struct{})
	var out []jsonObjectCandidate
	add := func(s string, fenced bool) {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" || !json.Valid([]byte(trimmed)) {
			return
		}
		if _, dup := seen[trimmed]; dup {
			return
		}
		seen[trimmed] = struct{}{}
		out = append(out, jsonObjectCandidate{raw: trimmed, fenced: fenced})
	}

	for _, block := range extractFencedCodeBlocks(normalized) {
		trimmed := strings.TrimSpace(block)
		if strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") && json.Valid([]byte(trimmed)) {
			add(trimmed, true)
			continue
		}
		for _, obj := range scanBalancedJSONObjects(block) {
			add(obj, true)
		}
	}

	for _, obj := range scanBalancedJSONObjects(normalized) {
		add(obj, false)
	}
	return out
}

func extractFencedCodeBlocks(text string) []string {
	lines := strings.Split(text, "\n")
	var blocks []string
	inFence := false
	fenceTicks := 0
	var current []string

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inFence {
			if ticks := leadingBacktickCount(trimmed); ticks >= 3 {
				inFence = true
				fenceTicks = ticks
				current = current[:0]
			}
			continue
		}
		if ticks := leadingBacktickCount(trimmed); ticks >= fenceTicks && strings.TrimSpace(trimmed[ticks:]) == "" {
			blocks = append(blocks, strings.Join(current, "\n"))
			inFence = false
			fenceTicks = 0
			current = current[:0]
			continue
		}
		current = append(current, line)
	}
	return blocks
}

func leadingBacktickCount(s string) int {
	n := 0
	for n < len(s) && s[n] == '`' {
		n++
	}
	return n
}

func scanBalancedJSONObjects(text string) []string {
	var out []string
	for i := 0; i < len(text); i++ {
		if text[i] != '{' {
			continue
		}
		end, ok := findMatchingJSONBrace(text, i)
		if !ok {
			continue
		}
		candidate := strings.TrimSpace(text[i : end+1])
		if json.Valid([]byte(candidate)) {
			out = append(out, candidate)
			i = end
		}
	}
	return out
}

func findMatchingJSONBrace(text string, start int) (int, bool) {
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(text); i++ {
		ch := text[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if ch == '\\' {
				escaped = true
				continue
			}
			if ch == '"' {
				inString = false
			}
			continue
		}
		switch ch {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return -1, false
}

func parseHubDispatchPayload(jsonStr string, knownFold map[string]string) (*hubDispatchPlanPayload, bool) {
	var topObj map[string]json.RawMessage
	if err := json.Unmarshal([]byte(jsonStr), &topObj); err != nil || len(topObj) == 0 {
		return nil, false
	}

	rationale := extractJSONStringField(topObj, "rationale", "reasoning", "summary", "reason", "notes")
	containerKeys := []string{"tasks", "layers", "delegations", "spokes", "dispatch", "assignments", "targets", "repos", "repositories"}
	wrapperKeys := []string{"plan", "dispatchPlan", "dispatch_plan", "distribution", "distributionPlan", "distribution_plan"}

	// 1. Check wrapper keys like "plan": { "tasks": ... } or "plan": { "backend": ... } or "plan": [...]
	if rawWrapper, ok := lookupRawJSONCI(topObj, wrapperKeys...); ok {
		var wrapperObj map[string]json.RawMessage
		if err := json.Unmarshal(rawWrapper, &wrapperObj); err == nil && len(wrapperObj) > 0 {
			if rationale == "" {
				rationale = extractJSONStringField(wrapperObj, "rationale", "reasoning", "summary", "reason", "notes")
			}
			if rawNested, hasNested := lookupRawJSONCI(wrapperObj, containerKeys...); hasNested {
				if tasks := parseHubTaskCollection(rawNested); len(tasks) > 0 {
					return &hubDispatchPlanPayload{Rationale: rationale, Tasks: tasks}, true
				}
			}
		}
		if tasks := parseHubTaskCollection(rawWrapper); len(tasks) > 0 {
			return &hubDispatchPlanPayload{Rationale: rationale, Tasks: tasks}, true
		}
	}

	// 2. Check direct container keys like "tasks", "layers", "delegations", etc.
	if rawContainer, ok := lookupRawJSONCI(topObj, containerKeys...); ok {
		if tasks := parseHubTaskCollection(rawContainer); len(tasks) > 0 {
			return &hubDispatchPlanPayload{Rationale: rationale, Tasks: tasks}, true
		}
	}

	// 3. Fallback: top-level object directly maps known layer IDs to task entries.
	if len(knownFold) > 0 {
		directTasks := make(map[string]hubDispatchTaskEntry)
		for k, v := range topObj {
			if _, isKnown := knownFold[strings.ToLower(strings.TrimSpace(k))]; !isKnown {
				continue
			}
			if entry, ok := parseHubTaskEntry(v); ok {
				directTasks[strings.TrimSpace(k)] = entry
			}
		}
		if len(directTasks) > 0 {
			return &hubDispatchPlanPayload{Rationale: rationale, Tasks: directTasks}, true
		}
	}

	return nil, false
}

func parseHubTaskCollection(raw json.RawMessage) map[string]hubDispatchTaskEntry {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}

	tasks := make(map[string]hubDispatchTaskEntry)
	switch trimmed[0] {
	case '{':
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &obj); err != nil {
			return nil
		}
		for k, v := range obj {
			key := strings.TrimSpace(k)
			if key == "" {
				continue
			}
			vTrim := bytes.TrimSpace(v)
			if len(vTrim) == 0 {
				continue
			}
			// Ignore metadata strings inside a flat plan wrapper (e.g. rationale/summary/mode).
			if vTrim[0] != '{' && isHubPlanMetaKey(key) {
				continue
			}
			if entry, ok := parseHubTaskEntry(vTrim); ok {
				tasks[key] = entry
			}
		}
	case '[':
		var arr []json.RawMessage
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			return nil
		}
		for _, elem := range arr {
			var obj map[string]json.RawMessage
			if err := json.Unmarshal(elem, &obj); err != nil || len(obj) == 0 {
				continue
			}
			layerID := extractJSONStringField(obj, "layerId", "layer_id", "layer", "id", "target", "targetLayer", "target_layer", "spoke", "repo", "repository", "name")
			if layerID == "" {
				continue
			}
			if entry, ok := parseHubTaskEntry(elem); ok {
				tasks[layerID] = entry
			}
		}
	}
	return tasks
}

func isHubPlanMetaKey(key string) bool {
	switch strings.ToLower(strings.TrimSpace(key)) {
	case "rationale", "reasoning", "summary", "reason", "notes", "mode", "status", "version":
		return true
	default:
		return false
	}
}

func parseHubTaskEntry(raw json.RawMessage) (hubDispatchTaskEntry, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return hubDispatchTaskEntry{}, false
	}
	if trimmed[0] == '"' {
		var prompt string
		if err := json.Unmarshal(trimmed, &prompt); err != nil {
			return hubDispatchTaskEntry{}, false
		}
		prompt = strings.TrimSpace(prompt)
		if prompt == "" {
			return hubDispatchTaskEntry{}, false
		}
		return hubDispatchTaskEntry{SubtaskPrompt: prompt}, true
	}
	if trimmed[0] != '{' {
		return hubDispatchTaskEntry{}, false
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return hubDispatchTaskEntry{}, false
	}

	entry := hubDispatchTaskEntry{
		Subagent:           extractJSONStringField(obj, "subagent", "agent", "agentProfile", "agent_profile", "profile"),
		SubtaskPrompt:      extractJSONStringField(obj, "subtaskPrompt", "subtask_prompt", "prompt", "task", "instruction", "instructions", "description", "objective", "goal"),
		AcceptanceCriteria: extractJSONStringSliceField(obj, "acceptanceCriteria", "acceptance_criteria", "acceptance", "criteria", "checks", "verification"),
		FocusFiles:         extractJSONStringSliceField(obj, "focusFiles", "focus_files", "files", "targetFiles", "target_files", "paths", "relevantFiles", "relevant_files"),
		AffectedRoutes:     extractJSONStringSliceField(obj, "affectedRoutes", "affected_routes", "routes", "endpoints"),
		AffectedTests:      extractJSONStringSliceField(obj, "affectedTests", "affected_tests", "tests", "testFiles", "test_files"),
		DependsOn:          extractJSONStringSliceField(obj, "dependsOn", "depends_on", "dependencies", "after", "requires"),
		Skip:               extractJSONBoolField(obj, "skip", "skipped", "ignore", "disabled"),
		SkipReason:         extractJSONStringField(obj, "skipReason", "skip_reason"),
	}
	if !entry.Skip {
		status := strings.ToLower(extractJSONStringField(obj, "status", "action"))
		if status == "skip" || status == "skipped" {
			entry.Skip = true
		}
	}
	if entry.Skip && entry.SkipReason == "" {
		entry.SkipReason = extractJSONStringField(obj, "reason")
	}
	return entry, true
}

func lookupRawJSONCI(obj map[string]json.RawMessage, keys ...string) (json.RawMessage, bool) {
	for _, k := range keys {
		if v, ok := obj[k]; ok {
			return v, true
		}
	}
	for _, k := range keys {
		for actualKey, v := range obj {
			if strings.EqualFold(actualKey, k) {
				return v, true
			}
		}
	}
	return nil, false
}

func extractJSONStringField(obj map[string]json.RawMessage, keys ...string) string {
	raw, ok := lookupRawJSONCI(obj, keys...)
	if !ok {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return ""
	}
	return strings.TrimSpace(s)
}

func extractJSONBoolField(obj map[string]json.RawMessage, keys ...string) bool {
	raw, ok := lookupRawJSONCI(obj, keys...)
	if !ok {
		return false
	}
	var b bool
	if err := json.Unmarshal(raw, &b); err == nil {
		return b
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return strings.EqualFold(strings.TrimSpace(s), "true")
	}
	return false
}

func extractJSONStringSliceField(obj map[string]json.RawMessage, keys ...string) []string {
	raw, ok := lookupRawJSONCI(obj, keys...)
	if !ok {
		return nil
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil
	}
	var slice []string
	if err := json.Unmarshal(trimmed, &slice); err == nil {
		out := make([]string, 0, len(slice))
		for _, item := range slice {
			if s := strings.TrimSpace(item); s != "" {
				out = append(out, s)
			}
		}
		return out
	}
	var single string
	if err := json.Unmarshal(trimmed, &single); err == nil {
		if s := strings.TrimSpace(single); s != "" {
			return []string{s}
		}
	}
	return nil
}

func hubEdgeStatusForLayer(le *LayerExecution) string {
	if le == nil {
		return "pending"
	}
	switch le.Status {
	case StateSkipped:
		return "skipped"
	case StateDone:
		return "done"
	case StateRunning, StateHookRunning, StateQueued, StatePlanning:
		return "active"
	case StateAwaitingApproval:
		return "awaiting_approval"
	case StateWaitingUpstream:
		return "waiting"
	case StateBlocked, StateNeedsReview:
		return "blocked"
	case StateFailed, StateFailedHook, StateAborted:
		return "failed"
	default:
		return "pending"
	}
}

func buildSteuererHubViewLocked(rt *runRuntime) *SteuererHubView {
	if rt == nil || rt.run == nil || len(rt.run.Layers) == 0 {
		return nil
	}

	// Deterministic ordered layer IDs: LayerOrder first, then any extra map keys sorted.
	orderedIDs := make([]string, 0, len(rt.run.Layers))
	seenOrder := make(map[string]bool, len(rt.run.Layers))
	for _, id := range rt.run.LayerOrder {
		if _, ok := rt.run.Layers[id]; ok && !seenOrder[id] {
			orderedIDs = append(orderedIDs, id)
			seenOrder[id] = true
		}
	}
	if len(seenOrder) < len(rt.run.Layers) {
		var extra []string
		for id := range rt.run.Layers {
			if !seenOrder[id] {
				extra = append(extra, id)
			}
		}
		sort.Strings(extra)
		orderedIDs = append(orderedIDs, extra...)
	}

	hubID := ""
	for _, id := range orderedIDs {
		le := rt.run.Layers[id]
		cfg := rt.layerConfigs[id]
		if (le != nil && isOrchestratorRole(le.Role)) || isOrchestratorRole(cfg.Role) {
			hubID = id
			break
		}
	}
	if hubID == "" {
		return nil
	}

	parseWarning := strings.TrimSpace(rt.hubParseWarning)
	if parseWarning == "" && rt.run.HubView != nil {
		parseWarning = strings.TrimSpace(rt.run.HubView.ParseWarning)
	}
	rationale := ""
	if rt.run.Plan != nil {
		rationale = strings.TrimSpace(rt.run.Plan.Rationale)
	}

	view := &SteuererHubView{
		HubLayerID:    hubID,
		PlanRationale: rationale,
		ParseWarning:  parseWarning,
		Nodes:         make([]SteuererHubNode, 0, len(orderedIDs)),
		Edges:         make([]SteuererHubEdge, 0, len(orderedIDs)*2),
	}

	// 1. Nodes
	for _, id := range orderedIDs {
		le := rt.run.Layers[id]
		if le == nil {
			continue
		}
		name := le.LayerName
		if name == "" {
			name = id
		}
		skippedReason := ""
		if le.Status == StateSkipped {
			if rt.run.Plan != nil {
				if task, ok := rt.run.Plan.Tasks[id]; ok {
					skippedReason = strings.TrimSpace(task.SkipReason)
				}
			}
			if skippedReason == "" {
				for i := len(rt.run.History) - 1; i >= 0; i-- {
					h := rt.run.History[i]
					if h.LayerID == id && h.State == StateSkipped && strings.TrimSpace(h.Message) != "" {
						skippedReason = strings.TrimSpace(h.Message)
						break
					}
				}
			}
		}
		view.Nodes = append(view.Nodes, SteuererHubNode{
			ID:            id,
			Name:          name,
			Role:          le.Role,
			Status:        string(le.Status),
			Access:        le.Access,
			SkippedReason: skippedReason,
		})
	}

	seenEdge := make(map[string]bool)
	addEdge := func(from, to, kind, status string) {
		if from == "" || to == "" || from == to {
			return
		}
		key := from + "->" + to + "|" + kind + "|" + status
		if seenEdge[key] {
			return
		}
		seenEdge[key] = true
		view.Edges = append(view.Edges, SteuererHubEdge{
			From:   from,
			To:     to,
			Kind:   kind,
			Status: status,
		})
	}

	// 2. Dispatch edges (Hub -> Spokes)
	hubCfg := rt.layerConfigs[hubID]
	dispatchTargets := make([]string, 0, len(hubCfg.Triggers))
	dispatchSeen := make(map[string]bool)
	for _, target := range hubCfg.Triggers {
		if target != hubID && rt.run.Layers[target] != nil && !dispatchSeen[target] {
			dispatchSeen[target] = true
			dispatchTargets = append(dispatchTargets, target)
		}
	}
	if len(dispatchTargets) == 0 {
		for _, id := range orderedIDs {
			if id == hubID {
				continue
			}
			if containsStr(rt.expectedParents[id], hubID) && !dispatchSeen[id] {
				dispatchSeen[id] = true
				dispatchTargets = append(dispatchTargets, id)
			}
		}
	}
	for _, target := range dispatchTargets {
		addEdge(hubID, target, "dispatch", hubEdgeStatusForLayer(rt.run.Layers[target]))
	}

	// 3. Explicit direct spoke-to-spoke edges (e.g. frontend -> zenit-ui)
	for _, id := range orderedIDs {
		if id == hubID {
			continue
		}
		cfg := rt.layerConfigs[id]
		for _, target := range cfg.CanRequest {
			if target == hubID || target == id || rt.run.Layers[target] == nil {
				continue
			}
			status := "allowed"
			if ap := rt.run.PendingApprovals[target]; ap != nil && ap.FromLayer == id {
				status = "awaiting_approval"
			} else {
				for _, fr := range rt.resumeStack {
					if fr.CallerLayerID == id && fr.TargetLayerID == target {
						status = "active"
						break
					}
				}
				if status == "allowed" {
					for _, q := range rt.pendingUpstreamQueue[target] {
						if q.Frame.CallerLayerID == id {
							status = "queued"
							break
						}
					}
				}
			}
			addEdge(id, target, "direct", status)
		}
		for _, target := range cfg.Triggers {
			if target == hubID || target == id || rt.run.Layers[target] == nil {
				continue
			}
			addEdge(id, target, "direct", hubEdgeStatusForLayer(rt.run.Layers[target]))
		}
	}

	// 4. Active mediation requests (resumeStack + PendingApprovals involving Hub)
	for _, fr := range rt.resumeStack {
		if fr.CallerLayerID == hubID || fr.TargetLayerID == hubID {
			status := "active"
			if ap := rt.run.PendingApprovals[fr.TargetLayerID]; ap != nil && ap.FromLayer == fr.CallerLayerID {
				status = "awaiting_approval"
			}
			addEdge(fr.CallerLayerID, fr.TargetLayerID, "mediation", status)
		}
	}
	if len(rt.run.PendingApprovals) > 0 {
		apKeys := make([]string, 0, len(rt.run.PendingApprovals))
		for k := range rt.run.PendingApprovals {
			apKeys = append(apKeys, k)
		}
		sort.Strings(apKeys)
		for _, k := range apKeys {
			ap := rt.run.PendingApprovals[k]
			if ap != nil && (ap.FromLayer == hubID || ap.TargetLayer == hubID) {
				addEdge(ap.FromLayer, ap.TargetLayer, "mediation", "awaiting_approval")
			}
		}
	}

	// 5. Queued mediation requests from rt.pendingUpstreamQueue
	if len(rt.pendingUpstreamQueue) > 0 {
		qKeys := make([]string, 0, len(rt.pendingUpstreamQueue))
		for k := range rt.pendingUpstreamQueue {
			qKeys = append(qKeys, k)
		}
		sort.Strings(qKeys)
		for _, targetID := range qKeys {
			for _, item := range rt.pendingUpstreamQueue[targetID] {
				view.QueuedMediations = append(view.QueuedMediations, QueuedMediation{
					FromLayerID:   item.Frame.CallerLayerID,
					TargetLayerID: item.Frame.TargetLayerID,
					Request:       item.Frame.Request,
				})
				addEdge(item.Frame.CallerLayerID, item.Frame.TargetLayerID, "mediation", "queued")
			}
		}
	}

	return view
}
