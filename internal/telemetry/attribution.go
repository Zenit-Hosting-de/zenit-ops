package telemetry

import (
	"sort"
	"strings"
)

// PurposeUsage aggregates token and cost consumption by logical task purpose.
type PurposeUsage struct {
	Purpose      string  `json:"purpose"`
	Label        string  `json:"label"`
	Runs         int     `json:"runs"`
	InputTokens  int64   `json:"inputTokens"`
	OutputTokens int64   `json:"outputTokens"`
	CacheTokens  int64   `json:"cacheTokens"`
	TotalTokens  int64   `json:"totalTokens"`
	CostUSD      float64 `json:"costUsd"`
	SharePct     float64 `json:"sharePct"`
}

// AgentUsage aggregates token and cost consumption per agent (with optional layer ID).
type AgentUsage struct {
	AgentName   string  `json:"agentName"`
	LayerID     string  `json:"layerId,omitempty"`
	Runs        int     `json:"runs"`
	TotalTokens int64   `json:"totalTokens"`
	CostUSD     float64 `json:"costUsd"`
	SharePct    float64 `json:"sharePct"`
}

// WorkspaceUsage aggregates token and cost consumption per workspace.
type WorkspaceUsage struct {
	WorkspaceID string  `json:"workspaceId"`
	Runs        int     `json:"runs"`
	TotalTokens int64   `json:"totalTokens"`
	CostUSD     float64 `json:"costUsd"`
	SharePct    float64 `json:"sharePct"`
}

// NormalizePurpose canonicalizes a raw purpose string into one of the known
// attribution buckets (or "other" for empty/unrecognized values).
func NormalizePurpose(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "-", "_")
	s = strings.ReplaceAll(s, " ", "_")

	switch s {
	case "pipeline", "multi_repo_pipeline", "layer", "layer_pipeline":
		return "pipeline"
	case "chat", "mission_control", "mission_control_chat", "interactive", "master":
		return "chat"
	case "round", "dev_round", "entwicklung", "entwicklungs_runde":
		return "round"
	case "verifier", "verify", "review", "code_review":
		return "verifier"
	case "ci_debug", "ci", "github_ci", "github_ci_debug":
		return "ci_debug"
	case "k8s_debug", "k8s", "kubernetes", "pod_debug":
		return "k8s_debug"
	case "release_notes", "release", "changelog":
		return "release_notes"
	case "handoff", "context_handoff", "handoff_fortsetzung":
		return "handoff"
	case "task", "kanban", "kanban_task", "kanban_aufgabe":
		return "task"
	case "subagent", "sub_agent", "delegated", "delegated_subagent", "worker":
		return "subagent"
	case "orchestrator_plan", "orchestrator", "plan", "planning", "task_decomposition":
		return "orchestrator_plan"
	case "pipeline_verifier", "post_pipeline_verifier", "verifier_gate":
		return "pipeline_verifier"
	case "scheduled", "schedule", "cron", "scheduled_job", "automation":
		return "scheduled"
	default:
		return "other"
	}
}

// PurposeLabel returns the German human-friendly label for a purpose key.
func PurposeLabel(purpose string) string {
	switch NormalizePurpose(purpose) {
	case "pipeline":
		return "Multi-Repo Pipeline"
	case "chat":
		return "Mission Control Chat"
	case "round":
		return "Entwicklungs-Runde"
	case "verifier":
		return "Verifier / Review"
	case "ci_debug":
		return "GitHub CI-Debug"
	case "k8s_debug":
		return "Kubernetes Pod-Debug"
	case "release_notes":
		return "Release-Notes"
	case "handoff":
		return "Handoff-Fortsetzung"
	case "task":
		return "Kanban-Aufgabe"
	case "subagent":
		return "Subagent"
	case "orchestrator_plan":
		return "Orchestrator-Planung"
	case "pipeline_verifier":
		return "Pipeline-Verifier"
	case "scheduled":
		return "Geplanter Job"
	default:
		return "Sonstiges"
	}
}

// ComputeAttribution aggregates all persisted usage records by purpose, agent, and workspace,
// and returns the top 10 most token-intensive runs sorted descending by TotalTokens.
func (t *Tracker) ComputeAttribution() (byPurpose []PurposeUsage, byAgent []AgentUsage, byWorkspace []WorkspaceUsage, topRuns []UsageRecord) {
	byPurpose = []PurposeUsage{}
	byAgent = []AgentUsage{}
	byWorkspace = []WorkspaceUsage{}
	topRuns = []UsageRecord{}

	if t == nil {
		return byPurpose, byAgent, byWorkspace, topRuns
	}

	t.mu.RLock()
	defer t.mu.RUnlock()

	if len(t.records) == 0 {
		return byPurpose, byAgent, byWorkspace, topRuns
	}

	purposeMap := make(map[string]*PurposeUsage)
	agentMap := make(map[string]*AgentUsage)
	wsMap := make(map[string]*WorkspaceUsage)

	var grandTotalTokens int64
	allRuns := make([]UsageRecord, len(t.records))

	for i, r := range t.records {
		tot := effectiveTotalTokens(r)
		if r.TotalTokens == 0 && tot > 0 {
			r.TotalTokens = tot
		}
		allRuns[i] = r
		grandTotalTokens += tot

		// Purpose bucket
		purposeKey := NormalizePurpose(r.Purpose)
		pAgg, ok := purposeMap[purposeKey]
		if !ok {
			pAgg = &PurposeUsage{
				Purpose: purposeKey,
				Label:   PurposeLabel(purposeKey),
			}
			purposeMap[purposeKey] = pAgg
		}
		pAgg.Runs++
		pAgg.InputTokens += r.InputTokens
		pAgg.OutputTokens += r.OutputTokens
		pAgg.CacheTokens += r.CacheReadTokens + r.CacheWriteTokens
		pAgg.TotalTokens += tot
		pAgg.CostUSD += r.CostUSD

		// Agent bucket
		agentName := strings.TrimSpace(r.AgentName)
		layerID := strings.TrimSpace(r.LayerID)
		if agentName == "" {
			if layerID != "" {
				agentName = "pipeline:" + layerID
			} else if strings.TrimSpace(r.Provider) != "" {
				agentName = strings.TrimSpace(r.Provider)
			} else {
				agentName = "unknown"
			}
		}
		aAgg, ok := agentMap[agentName]
		if !ok {
			aAgg = &AgentUsage{
				AgentName: agentName,
				LayerID:   layerID,
			}
			agentMap[agentName] = aAgg
		} else if aAgg.LayerID == "" && layerID != "" {
			aAgg.LayerID = layerID
		}
		aAgg.Runs++
		aAgg.TotalTokens += tot
		aAgg.CostUSD += r.CostUSD

		// Workspace bucket
		wsID := strings.TrimSpace(r.WorkspaceID)
		if wsID == "" {
			wsID = "unknown"
		}
		wAgg, ok := wsMap[wsID]
		if !ok {
			wAgg = &WorkspaceUsage{
				WorkspaceID: wsID,
			}
			wsMap[wsID] = wAgg
		}
		wAgg.Runs++
		wAgg.TotalTokens += tot
		wAgg.CostUSD += r.CostUSD
	}

	byPurpose = make([]PurposeUsage, 0, len(purposeMap))
	for _, p := range purposeMap {
		p.CostUSD = roundUSD(p.CostUSD)
		p.SharePct = computeSharePct(p.TotalTokens, grandTotalTokens)
		byPurpose = append(byPurpose, *p)
	}
	sort.Slice(byPurpose, func(i, j int) bool {
		if byPurpose[i].TotalTokens != byPurpose[j].TotalTokens {
			return byPurpose[i].TotalTokens > byPurpose[j].TotalTokens
		}
		if byPurpose[i].CostUSD != byPurpose[j].CostUSD {
			return byPurpose[i].CostUSD > byPurpose[j].CostUSD
		}
		return byPurpose[i].Purpose < byPurpose[j].Purpose
	})

	byAgent = make([]AgentUsage, 0, len(agentMap))
	for _, a := range agentMap {
		a.CostUSD = roundUSD(a.CostUSD)
		a.SharePct = computeSharePct(a.TotalTokens, grandTotalTokens)
		byAgent = append(byAgent, *a)
	}
	sort.Slice(byAgent, func(i, j int) bool {
		if byAgent[i].TotalTokens != byAgent[j].TotalTokens {
			return byAgent[i].TotalTokens > byAgent[j].TotalTokens
		}
		if byAgent[i].CostUSD != byAgent[j].CostUSD {
			return byAgent[i].CostUSD > byAgent[j].CostUSD
		}
		return byAgent[i].AgentName < byAgent[j].AgentName
	})

	byWorkspace = make([]WorkspaceUsage, 0, len(wsMap))
	for _, w := range wsMap {
		w.CostUSD = roundUSD(w.CostUSD)
		w.SharePct = computeSharePct(w.TotalTokens, grandTotalTokens)
		byWorkspace = append(byWorkspace, *w)
	}
	sort.Slice(byWorkspace, func(i, j int) bool {
		if byWorkspace[i].TotalTokens != byWorkspace[j].TotalTokens {
			return byWorkspace[i].TotalTokens > byWorkspace[j].TotalTokens
		}
		if byWorkspace[i].CostUSD != byWorkspace[j].CostUSD {
			return byWorkspace[i].CostUSD > byWorkspace[j].CostUSD
		}
		return byWorkspace[i].WorkspaceID < byWorkspace[j].WorkspaceID
	})

	sort.Slice(allRuns, func(i, j int) bool {
		if allRuns[i].TotalTokens != allRuns[j].TotalTokens {
			return allRuns[i].TotalTokens > allRuns[j].TotalTokens
		}
		if allRuns[i].CostUSD != allRuns[j].CostUSD {
			return allRuns[i].CostUSD > allRuns[j].CostUSD
		}
		return allRuns[i].Timestamp.After(allRuns[j].Timestamp)
	})
	limit := 10
	if len(allRuns) < limit {
		limit = len(allRuns)
	}
	topRuns = make([]UsageRecord, limit)
	copy(topRuns, allRuns[:limit])

	return byPurpose, byAgent, byWorkspace, topRuns
}

func effectiveTotalTokens(r UsageRecord) int64 {
	if r.TotalTokens > 0 {
		return r.TotalTokens
	}
	return r.InputTokens + r.OutputTokens + r.CacheReadTokens + r.CacheWriteTokens
}

func computeSharePct(part, total int64) float64 {
	if total <= 0 || part <= 0 {
		return 0
	}
	return round1((float64(part) / float64(total)) * 100.0)
}
