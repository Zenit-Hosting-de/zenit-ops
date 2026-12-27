package pipeline

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

func int64FromMap(m map[string]any, key string) int64 {
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	switch n := v.(type) {
	case int64:
		return n
	case int:
		return int64(n)
	case float64:
		return int64(n)
	default:
		return 0
	}
}

func float64FromMap(m map[string]any, key string) float64 {
	v, ok := m[key]
	if !ok || v == nil {
		return 0
	}
	switch n := v.(type) {
	case float64:
		return n
	case int64:
		return float64(n)
	case int:
		return float64(n)
	default:
		return 0
	}
}

// isDeferredStepLine reports whether a provider adapter intentionally stripped per-step usage
// from line.Usage because it emits a cumulative aggregate UsageHint at session end.
func isDeferredStepLine(line providers.ParsedLine) bool {
	return line.Data != nil && line.Data["stepType"] != nil
}

func subtractLayerUsageLocked(rt *runRuntime, le *LayerExecution, inTok, outTok, cacheTok, totalTok int64, costUSD float64) {
	if rt == nil || rt.run == nil {
		return
	}
	if le != nil {
		le.InputTokens = maxInt64(0, le.InputTokens-inTok)
		le.OutputTokens = maxInt64(0, le.OutputTokens-outTok)
		le.CacheTokens = maxInt64(0, le.CacheTokens-cacheTok)
		le.TotalTokens = maxInt64(0, le.TotalTokens-totalTok)
		le.CostUSD -= costUSD
		if le.CostUSD < 0 {
			le.CostUSD = 0
		}
	}
	if costUSD > 0 {
		rt.runCostUSD -= costUSD
		if rt.runCostUSD < 0 {
			rt.runCostUSD = 0
		}
		rt.run.RunCostUSD = rt.runCostUSD
	}
	rt.run.TotalTokens = computeRunTotalTokensLocked(rt.run)
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func accumulateLayerUsageLocked(rt *runRuntime, le *LayerExecution, rec telemetry.UsageRecord) {
	if rt == nil || rt.run == nil {
		return
	}
	cacheTokens := rec.CacheReadTokens + rec.CacheWriteTokens
	totalTokens := rec.TotalTokens
	if totalTokens == 0 && (rec.InputTokens > 0 || rec.OutputTokens > 0 || cacheTokens > 0) {
		totalTokens = rec.InputTokens + rec.OutputTokens + cacheTokens
	}
	if le != nil {
		le.InputTokens += rec.InputTokens
		le.OutputTokens += rec.OutputTokens
		le.CacheTokens += cacheTokens
		le.TotalTokens += totalTokens
		le.CostUSD += rec.CostUSD
	}
	if rec.CostUSD > 0 {
		rt.runCostUSD += rec.CostUSD
		rt.run.RunCostUSD = rt.runCostUSD
	}
	rt.run.TotalTokens = computeRunTotalTokensLocked(rt.run)
}

func computeRunTotalTokensLocked(run *PipelineRun) int64 {
	if run == nil {
		return 0
	}
	var sum int64
	for _, le := range run.Layers {
		if le != nil {
			sum += le.TotalTokens
		}
	}
	if sum == 0 && run.TotalTokens > 0 {
		return run.TotalTokens
	}
	return sum
}

func computeRunDurationSec(run *PipelineRun, now time.Time) float64 {
	if run == nil || run.CreatedAt.IsZero() {
		return 0
	}
	end := now
	if !run.FinishedAt.IsZero() {
		end = run.FinishedAt
	}
	wallSec := end.Sub(run.CreatedAt).Seconds()
	if wallSec < 0 {
		wallSec = 0
	}

	var activeLayerSec float64
	for _, le := range run.Layers {
		if le == nil {
			continue
		}
		if le.RuntimeSec > 0 {
			activeLayerSec += le.RuntimeSec
			continue
		}
		if le.FinishedAt.IsZero() && !le.StartedAt.IsZero() &&
			(le.Status == StateRunning || le.Status == StateHookRunning || le.Status == StatePlanning) {
			if d := now.Sub(le.StartedAt).Seconds(); d > 0 {
				activeLayerSec += d
			}
		}
	}

	if activeLayerSec > 0 {
		wasPausedOrResumed := run.Status == RunBlocked || run.Status == RunAwaitingApproval
		if !wasPausedOrResumed {
			for _, rec := range run.History {
				if rec.State == StateBlocked || rec.State == StateNeedsReview || strings.Contains(rec.Message, "Pipeline-Resume") {
					wasPausedOrResumed = true
					break
				}
			}
		}
		if (wasPausedOrResumed && wallSec > activeLayerSec) || wallSec > activeLayerSec*1.5+60 {
			return activeLayerSec
		}
	}

	return wallSec
}

// refreshRunDerivedFieldsLocked updates rt.run's derived observability fields (TotalTokens, DurationSec,
// CostSummary, HubView). Caller must hold e.mu.Lock().
func refreshRunDerivedFieldsLocked(rt *runRuntime) {
	if rt == nil || rt.run == nil {
		return
	}
	if rt.runCostUSD > 0 || rt.run.RunCostUSD == 0 {
		rt.run.RunCostUSD = rt.runCostUSD
	}
	rt.run.TotalTokens = computeRunTotalTokensLocked(rt.run)
	rt.run.DurationSec = computeRunDurationSec(rt.run, time.Now().UTC())
	cs := SummarizeRunModels(rt.run)
	rt.run.CostSummary = &cs
	rt.run.HubView = buildSteuererHubViewLocked(rt)
}

// snapshotRunLocked clones rt.run and refreshes derived observability fields onto the clone without
// mutating rt.run, making it safe to call under e.mu.RLock() or e.mu.Lock().
func snapshotRunLocked(rt *runRuntime) *PipelineRun {
	if rt == nil || rt.run == nil {
		return nil
	}
	snap := cloneRun(rt.run)
	if rt.runCostUSD > 0 || snap.RunCostUSD == 0 {
		snap.RunCostUSD = rt.runCostUSD
	}
	snap.TotalTokens = computeRunTotalTokensLocked(snap)
	snap.DurationSec = computeRunDurationSec(snap, time.Now().UTC())
	cs := SummarizeRunModels(snap)
	snap.CostSummary = &cs
	snap.HubView = buildSteuererHubViewLocked(rt)
	return snap
}

func cloneLayerInputContext(v LayerInputContext) LayerInputContext {
	cp := v
	if v.PriorAnswers != nil {
		cp.PriorAnswers = append([]HumanAnswerRecord(nil), v.PriorAnswers...)
	}
	if v.Artifacts != nil {
		cp.Artifacts = make([]UpstreamArtifact, len(v.Artifacts))
		for i, art := range v.Artifacts {
			artCopy := art
			if art.ChangedAPIFiles != nil {
				artCopy.ChangedAPIFiles = append([]string(nil), art.ChangedAPIFiles...)
			}
			cp.Artifacts[i] = artCopy
		}
	}
	return cp
}

func clonePendingContextMap(src map[string]LayerInputContext) map[string]LayerInputContext {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]LayerInputContext, len(src))
	for k, v := range src {
		out[k] = cloneLayerInputContext(v)
	}
	return out
}

func clonePendingUpstreamQueue(src map[string][]queuedUpstreamRequest) map[string][]queuedUpstreamRequest {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string][]queuedUpstreamRequest, len(src))
	for k, list := range src {
		if len(list) == 0 {
			continue
		}
		copied := make([]queuedUpstreamRequest, len(list))
		for i, item := range list {
			copied[i] = queuedUpstreamRequest{
				Frame:   item.Frame,
				Context: cloneLayerInputContext(item.Context),
			}
		}
		out[k] = copied
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func cloneRun(src *PipelineRun) *PipelineRun {
	cp := *src
	cp.LayerOrder = append([]string(nil), src.LayerOrder...)
	cp.ActiveLayers = append([]string(nil), src.ActiveLayers...)
	if len(src.ProtectedBranches) > 0 {
		cp.ProtectedBranches = append([]string(nil), src.ProtectedBranches...)
	} else {
		cp.ProtectedBranches = nil
	}
	cp.Layers = make(map[string]*LayerExecution, len(src.Layers))
	for k, v := range src.Layers {
		if v == nil {
			continue
		}
		lcp := *v
		if v.ChangedAPIFiles != nil {
			lcp.ChangedAPIFiles = append([]string(nil), v.ChangedAPIFiles...)
		}
		if v.LiveChangedFiles != nil {
			lcp.LiveChangedFiles = append([]string(nil), v.LiveChangedFiles...)
		}
		if v.DependsOn != nil {
			lcp.DependsOn = append([]string(nil), v.DependsOn...)
		}
		if v.AcceptanceCriteria != nil {
			lcp.AcceptanceCriteria = append([]string(nil), v.AcceptanceCriteria...)
		}
		if v.ReviewFindings != nil {
			lcp.ReviewFindings = append([]reviewer.Finding(nil), v.ReviewFindings...)
		}
		if v.ReviewSafe != nil {
			s := *v.ReviewSafe
			lcp.ReviewSafe = &s
		}
		cp.Layers[k] = &lcp
	}
	if src.CostSummary != nil {
		cs := *src.CostSummary
		if src.CostSummary.Layers != nil {
			cs.Layers = append([]LayerModelSummary(nil), src.CostSummary.Layers...)
		}
		cp.CostSummary = &cs
	}
	if src.HubView != nil {
		hv := *src.HubView
		if src.HubView.Nodes != nil {
			hv.Nodes = append([]SteuererHubNode(nil), src.HubView.Nodes...)
		}
		if src.HubView.Edges != nil {
			hv.Edges = append([]SteuererHubEdge(nil), src.HubView.Edges...)
		}
		if src.HubView.QueuedMediations != nil {
			hv.QueuedMediations = append([]QueuedMediation(nil), src.HubView.QueuedMediations...)
		}
		cp.HubView = &hv
	}
	if src.Plan != nil {
		p := *src.Plan
		p.SelectedLayers = append([]string(nil), src.Plan.SelectedLayers...)
		if src.Plan.Tasks != nil {
			p.Tasks = make(map[string]PlannedLayerTask, len(src.Plan.Tasks))
			for tk, tv := range src.Plan.Tasks {
				tCopy := tv
				tCopy.AcceptanceCriteria = append([]string(nil), tv.AcceptanceCriteria...)
				tCopy.FocusFiles = append([]string(nil), tv.FocusFiles...)
				tCopy.AffectedRoutes = append([]string(nil), tv.AffectedRoutes...)
				tCopy.AffectedTests = append([]string(nil), tv.AffectedTests...)
				tCopy.DependsOn = append([]string(nil), tv.DependsOn...)
				p.Tasks[tk] = tCopy
			}
		}
		cp.Plan = &p
	}
	if src.Synthesis != nil {
		syn := *src.Synthesis
		syn.CompletedLayers = append([]string(nil), src.Synthesis.CompletedLayers...)
		syn.SkippedLayers = append([]string(nil), src.Synthesis.SkippedLayers...)
		syn.ContractLayers = append([]string(nil), src.Synthesis.ContractLayers...)
		cp.Synthesis = &syn
	}
	if src.PendingApproval != nil {
		ap := *src.PendingApproval
		cp.PendingApproval = &ap
	}
	if src.PendingApprovals != nil {
		cp.PendingApprovals = make(map[string]*PendingApproval, len(src.PendingApprovals))
		for k, v := range src.PendingApprovals {
			if v != nil {
				ap := *v
				cp.PendingApprovals[k] = &ap
			}
		}
	}
	if src.BlockedLayers != nil {
		cp.BlockedLayers = make(map[string]string, len(src.BlockedLayers))
		for k, v := range src.BlockedLayers {
			cp.BlockedLayers[k] = v
		}
	}
	cp.HumanAnswers = append([]HumanAnswerRecord(nil), src.HumanAnswers...)
	cp.History = append([]TransitionRecord(nil), src.History...)
	cp.DeployResults = append([]PipelineDeployLayerResult(nil), src.DeployResults...)
	if src.ResumeStack != nil {
		cp.ResumeStack = append([]resumeFrame(nil), src.ResumeStack...)
	}
	if src.VisitCount != nil {
		cp.VisitCount = make(map[string]int, len(src.VisitCount))
		for k, v := range src.VisitCount {
			cp.VisitCount[k] = v
		}
	}
	if src.PendingContext != nil {
		cp.PendingContext = clonePendingContextMap(src.PendingContext)
	}
	if src.PendingInputs != nil {
		cp.PendingInputs = make(map[string][]UpstreamArtifact, len(src.PendingInputs))
		for k, v := range src.PendingInputs {
			cp.PendingInputs[k] = append([]UpstreamArtifact(nil), v...)
		}
	}
	if src.PendingUpstreamQueue != nil {
		cp.PendingUpstreamQueue = clonePendingUpstreamQueue(src.PendingUpstreamQueue)
	}
	if src.ExpectedParents != nil {
		cp.ExpectedParents = make(map[string][]string, len(src.ExpectedParents))
		for k, v := range src.ExpectedParents {
			cp.ExpectedParents[k] = append([]string(nil), v...)
		}
	}
	if src.CompletedParents != nil {
		cp.CompletedParents = make(map[string][]string, len(src.CompletedParents))
		for k, v := range src.CompletedParents {
			cp.CompletedParents[k] = append([]string(nil), v...)
		}
	}
	return &cp
}

func containsStr(list []string, target string) bool {
	for _, s := range list {
		if s == target {
			return true
		}
	}
	return false
}

func truncateText(s string, maxLen int) string {
	return truncateRunes(s, maxLen, "\n... [gekürzt]")
}

func newPipelineID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "pipe-" + hex.EncodeToString(b[:])
}
