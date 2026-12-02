package codegraph

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

const (
	intelDigestFileName   = "intel_digest.json"
	defaultIntelInterval  = 60 * time.Second
	maxUntestedHotspots   = 10
	maxIntelAlertNodes    = 10
	intelDupMinSimilarity = 0.78
	intelDupLimit         = 5
	intelBriefMaxTokens   = 800
)

type cachedIntelEntry struct {
	generatedAt time.Time
	report      BackgroundIntelReport
}

type intelLoopState struct {
	mu      sync.Mutex
	running bool
	cancel  context.CancelFunc
	done    chan struct{}
}

// SetMemoryStore attaches (or detaches when mem is nil) a Long-Term Memory store on Engine
// so background intelligence sweeps can autonomously sync architectural knowledge.
func (e *Engine) SetMemoryStore(mem *memory.Store) {
	if e == nil {
		return
	}
	e.memMu.Lock()
	e.memStore = mem
	e.memMu.Unlock()
}

func (e *Engine) loadMemoryStore() *memory.Store {
	if e == nil {
		return nil
	}
	e.memMu.RLock()
	mem := e.memStore
	e.memMu.RUnlock()
	return mem
}

func emptyBackgroundIntelReport(rootPath string) BackgroundIntelReport {
	return BackgroundIntelReport{
		RootPath:         rootPath,
		UntestedHotspots: []GraphNode{},
		Alerts:           []BackgroundAlert{},
	}
}

func cloneBackgroundIntelReport(r BackgroundIntelReport) BackgroundIntelReport {
	out := r
	if len(r.UntestedHotspots) > 0 {
		out.UntestedHotspots = make([]GraphNode, len(r.UntestedHotspots))
		copy(out.UntestedHotspots, r.UntestedHotspots)
	} else {
		out.UntestedHotspots = []GraphNode{}
	}

	if len(r.Alerts) > 0 {
		out.Alerts = make([]BackgroundAlert, len(r.Alerts))
		for i, a := range r.Alerts {
			cp := a
			if len(a.Nodes) > 0 {
				cp.Nodes = make([]string, len(a.Nodes))
				copy(cp.Nodes, a.Nodes)
			}
			out.Alerts[i] = cp
		}
	} else {
		out.Alerts = []BackgroundAlert{}
	}
	return out
}

func (e *Engine) intelSweepLock(canonicalRoot string) *sync.Mutex {
	e.intelMu.Lock()
	defer e.intelMu.Unlock()
	if e.intelLocks == nil {
		e.intelLocks = make(map[string]*sync.Mutex)
	}
	if existing, ok := e.intelLocks[canonicalRoot]; ok && existing != nil {
		return existing
	}
	mu := &sync.Mutex{}
	e.intelLocks[canonicalRoot] = mu
	return mu
}

func (e *Engine) intelLoopHandle() *intelLoopState {
	return &e.intelLoop
}

func (e *Engine) loadCachedIntel(canonicalRoot string) (cachedIntelEntry, bool) {
	if e == nil || canonicalRoot == "" {
		return cachedIntelEntry{}, false
	}
	e.intelMu.RLock()
	entry, ok := e.intelCache[canonicalRoot]
	e.intelMu.RUnlock()
	if !ok {
		return cachedIntelEntry{}, false
	}
	return entry, true
}

func (e *Engine) storeCachedIntel(canonicalRoot string, generatedAt time.Time, report BackgroundIntelReport) {
	if e == nil || canonicalRoot == "" {
		return
	}
	e.intelMu.Lock()
	if e.intelCache == nil {
		e.intelCache = make(map[string]cachedIntelEntry)
	}
	e.intelCache[canonicalRoot] = cachedIntelEntry{
		generatedAt: generatedAt,
		report:      cloneBackgroundIntelReport(report),
	}
	e.intelMu.Unlock()
}

func normalizeIntelRoot(rootPath string) (cleanRoot string, key string, err error) {
	trimmed := strings.TrimSpace(rootPath)
	if trimmed == "" {
		return "", "", errors.New("rootPath must not be empty")
	}
	if isProtectedCodegraphPath(trimmed) {
		return "", "", config.ErrProtectedPath
	}
	cleanRoot, key, err = normalizeEngineRoot(trimmed)
	if err != nil {
		return "", "", err
	}
	dir := filepath.Join(cleanRoot, graphDirName)
	target := filepath.Join(dir, intelDigestFileName)
	if config.IsProtectedPath(dir) || config.IsProtectedPath(target) {
		return "", "", config.ErrProtectedPath
	}
	return cleanRoot, key, nil
}

// RunBackgroundIntelSweep executes a unified background intelligence pass over rootPath,
// aggregating architecture analytics, community modularity, guardrail compliance, API contract
// drift, history deltas, untested hotspots, and proactive German alerts.
// Results are cached in-memory and atomically persisted to .zenit-graph/intel_digest.json.
func (e *Engine) RunBackgroundIntelSweep(rootPath string) (BackgroundIntelReport, error) {
	if e == nil {
		return emptyBackgroundIntelReport(""), errors.New("graph engine must not be nil")
	}

	cleanRoot, key, err := normalizeIntelRoot(rootPath)
	if err != nil {
		return emptyBackgroundIntelReport(""), err
	}

	g, idx, err := e.GetIndexed(cleanRoot)
	if err != nil {
		return emptyBackgroundIntelReport(cleanRoot), err
	}
	if g == nil {
		return emptyBackgroundIntelReport(cleanRoot), errors.New("graph summary is nil")
	}

	sweepMu := e.intelSweepLock(key)
	sweepMu.Lock()
	defer sweepMu.Unlock()

	start := time.Now()
	now := start.UTC()

	// 1. Architecture analytics (reuse precomputed analytics or compute fresh).
	analytics := g.Analytics
	if analytics == nil {
		analytics = AnalyzeArchitecture(g, nil, nil)
	}
	healthScore := 100
	healthGrade := "A"
	if analytics != nil {
		healthScore = analytics.HealthScore
		healthGrade = strings.TrimSpace(analytics.HealthGrade)
		if healthGrade == "" {
			healthGrade = analyticsHealthGrade(healthScore)
		}
	}

	// 2. Emergent communities & Newman-Girvan modularity.
	communities := DetectCommunities(g)

	// 3. Declarative architectural guardrails.
	guard := EvaluateArchRules(cleanRoot, g, nil)

	// 4. Frontend<->Backend API contract drift.
	contract := AnalyzeContractDrift(g, cleanRoot)

	// 5. Temporal architecture history snapshot (best-effort, deduplicated, respects protected path guard)
	// and delta over the last 5 checkpoints.
	recordHistoryPointBestEffort(cleanRoot, g)
	history := LoadHistory(cleanRoot, 5)

	// 6. Untested high-centrality / high-churn file hotspots.
	untestedHotspots := findUntestedHotspots(g, idx)

	// 7. High-severity duplicate clone radar (>= 78% similarity, top 5 pairs).
	dups := detectDuplicatesBestEffort(g, cleanRoot)

	// 8. Proactive German alerts (including high-severity duplicate clone radar).
	alerts := buildBackgroundAlerts(now, analytics, guard, contract, history.Delta, untestedHotspots)
	if dupAlert, ok := buildDuplicateBackgroundAlert(now, dups); ok {
		alerts = append(alerts, dupAlert)
		sortBackgroundAlerts(alerts)
	}

	totalSweeps := 1
	if prev, ok := e.loadCachedIntel(key); ok && prev.report.TotalSweeps > 0 {
		totalSweeps = prev.report.TotalSweeps + 1
	}

	elapsedMs := time.Since(start).Milliseconds()

	report := BackgroundIntelReport{
		RootPath:         cleanRoot,
		UpdatedAt:        now,
		SweepDurationMs:  elapsedMs,
		TotalSweeps:      totalSweeps,
		HealthScore:      healthScore,
		HealthGrade:      healthGrade,
		Modularity:       communities.Modularity,
		GuardCompliance:  guard.ComplianceScore,
		ContractCoverage: contract.CoveragePercent,
		UntestedHotspots: untestedHotspots,
		Alerts:           alerts,
		Summary: buildBackgroundIntelSummary(
			totalSweeps,
			healthScore,
			healthGrade,
			guard.ComplianceScore,
			contract.CoveragePercent,
			communities.Modularity,
			untestedHotspots,
			alerts,
		),
	}

	e.storeCachedIntel(key, g.GeneratedAt, report)
	persistIntelDigestBestEffort(cleanRoot, report)

	pre := &PrecomputedIntelContext{
		Analytics:        analytics,
		Communities:      &communities,
		Contracts:        &contract,
		Guard:            &guard,
		UntestedHotspots: untestedHotspots,
		HasUntested:      true,
	}
	wsID := e.resolveWorkspaceIDForRoot(cleanRoot, key)

	// 9. Zero-config .zenit-graph/agent-brief.md atomic refresh (skips protected paths, reuses precomputed sweep data).
	refreshAgentBriefBestEffort(g, idx, cleanRoot, pre)

	// 10. Autonomous idempotent Long-Term Memory auto-learning for registered workspaces (reuses precomputed sweep data).
	e.syncWorkspaceMemoryBestEffort(g, idx, cleanRoot, wsID, pre)

	e.publishCriticalIntelAlerts(cleanRoot, wsID, report)

	return cloneBackgroundIntelReport(report), nil
}

// GetBackgroundIntel returns the cached BackgroundIntelReport in O(1) when !forceRefresh and
// the hot graph's GeneratedAt matches the cached sweep timestamp; otherwise triggers a fresh sweep.
func (e *Engine) GetBackgroundIntel(rootPath string, forceRefresh bool) (BackgroundIntelReport, error) {
	if e == nil {
		return emptyBackgroundIntelReport(""), errors.New("graph engine must not be nil")
	}

	cleanRoot, key, err := normalizeIntelRoot(rootPath)
	if err != nil {
		return emptyBackgroundIntelReport(""), err
	}

	if !forceRefresh {
		g, err := e.Get(cleanRoot)
		if err != nil {
			return emptyBackgroundIntelReport(cleanRoot), err
		}
		if g != nil {
			if cached, ok := e.loadCachedIntel(key); ok && cached.generatedAt.Equal(g.GeneratedAt) {
				return cloneBackgroundIntelReport(cached.report), nil
			}
		}
	}

	return e.RunBackgroundIntelSweep(cleanRoot)
}

// StartBackgroundIntelLoop launches a cancelable background goroutine (default interval 60s)
// that sweeps active workspaces from collectWatchTargets() only when a repository's graph
// GeneratedAt changed since its last sweep, ensuring zero wasted CPU when idle.
func (e *Engine) StartBackgroundIntelLoop(ctx context.Context, interval time.Duration) {
	if e == nil {
		return
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if ctx.Err() != nil {
		return
	}
	if interval <= 0 {
		interval = defaultIntelInterval
	}

	state := e.intelLoopHandle()
	state.mu.Lock()
	if state.running {
		state.mu.Unlock()
		return
	}
	loopCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	state.running = true
	state.cancel = cancel
	state.done = done
	state.mu.Unlock()

	go func() {
		defer func() {
			cancel()
			state.mu.Lock()
			state.running = false
			state.cancel = nil
			state.mu.Unlock()
			close(done)
		}()

		e.intelLoopTick(loopCtx)

		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-loopCtx.Done():
				return
			case <-ticker.C:
				e.intelLoopTick(loopCtx)
			}
		}
	}()
}

// waitBackgroundIntelLoop waits for the background intel loop (if started) to exit.
func (e *Engine) waitBackgroundIntelLoop() {
	if e == nil {
		return
	}
	state := e.intelLoopHandle()
	state.mu.Lock()
	done := state.done
	state.mu.Unlock()
	if done != nil {
		<-done
	}
}

func (e *Engine) intelLoopTick(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}

	targets := e.collectWatchTargets()
	for _, target := range targets {
		if ctx.Err() != nil {
			return
		}

		g, err := e.Get(target.repoPath)
		if err != nil || g == nil {
			continue
		}
		if cached, ok := e.loadCachedIntel(target.key); ok && cached.generatedAt.Equal(g.GeneratedAt) {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		_, _ = e.RunBackgroundIntelSweep(target.repoPath)
	}
}

func findUntestedHotspots(g *CodeGraphSummary, idx *GraphIndex) []GraphNode {
	if g == nil || len(g.Nodes) == 0 {
		return []GraphNode{}
	}

	untested := make([]GraphNode, 0)
	for _, n := range g.Nodes {
		if !strings.EqualFold(n.Kind, "file") {
			continue
		}

		filePath := n.File
		if filePath == "" {
			filePath = n.ID
		}
		if isTestFilePath(filePath) || isTestFilePath(n.ID) {
			continue
		}

		deg := n.Degree
		if deg == 0 && idx != nil {
			deg = len(idx.Incoming(n.ID)) + len(idx.Outgoing(n.ID))
		}
		if deg < 4 && n.CommitCount < 2 {
			continue
		}

		hasTest := false
		if idx != nil {
			for _, edge := range idx.Incoming(n.ID) {
				if strings.EqualFold(edge.Relation, "TESTS") {
					hasTest = true
					break
				}
			}
		}
		if hasTest {
			continue
		}

		untested = append(untested, n)
	}

	sortNodesByAuthority(untested)
	if len(untested) > maxUntestedHotspots {
		untested = untested[:maxUntestedHotspots]
	}
	return untested
}

func buildBackgroundAlerts(
	now time.Time,
	analytics *GraphAnalytics,
	guard ArchGuardReport,
	contract ContractDriftReport,
	delta GraphHistoryDelta,
	untestedHotspots []GraphNode,
) []BackgroundAlert {
	alerts := make([]BackgroundAlert, 0, 5)

	// 1. Critical alert for broken Frontend->Backend API calls or HTTP method mismatches.
	if contract.BrokenCallCount > 0 || contract.MethodMismatchCount > 0 {
		totalIssues := contract.BrokenCallCount + contract.MethodMismatchCount
		nodes := make([]string, 0, min(maxIntelAlertNodes, len(contract.BrokenCalls)+len(contract.MethodMismatches)))
		seen := make(map[string]struct{})
		examples := make([]string, 0, 3)
		for _, bc := range append(append([]ContractLink(nil), contract.BrokenCalls...), contract.MethodMismatches...) {
			ref := strings.TrimSpace(bc.FrontendFile)
			if ref == "" {
				ref = strings.TrimSpace(bc.Route)
			}
			if ref != "" {
				if _, dup := seen[ref]; !dup && len(nodes) < maxIntelAlertNodes {
					seen[ref] = struct{}{}
					nodes = append(nodes, ref)
				}
			}
			if len(examples) < 3 {
				ex := strings.TrimSpace(bc.Route)
				if bc.Method != "" {
					ex = bc.Method + " " + ex
				}
				if bc.FrontendFile != "" {
					ex = fmt.Sprintf("%s (%s)", ex, bc.FrontendFile)
				}
				if ex != "" {
					examples = append(examples, ex)
				}
			}
		}
		detail := fmt.Sprintf("API-Contract-Abdeckung liegt bei %d%% (%d gebrochene Aufrufe, %d Methoden-Konflikte).",
			contract.CoveragePercent, contract.BrokenCallCount, contract.MethodMismatchCount)
		if contract.MethodMismatchCount == 0 {
			detail = fmt.Sprintf("API-Contract-Abdeckung liegt bei %d%% (%d gebrochene Aufrufe).",
				contract.CoveragePercent, contract.BrokenCallCount)
		}
		if len(examples) > 0 {
			detail = fmt.Sprintf("%s Betroffen: %s.", detail, strings.Join(examples, ", "))
		}
		title := fmt.Sprintf("%d gebrochene API-Vertragsaufrufe erkannt", contract.BrokenCallCount)
		if contract.BrokenCallCount == 0 {
			title = fmt.Sprintf("%d HTTP-Methoden-Konflikt(e) bei API-Verträgen erkannt", contract.MethodMismatchCount)
		} else if contract.MethodMismatchCount > 0 {
			title = fmt.Sprintf("%d API-Vertragsprobleme (%d defekt, %d Methoden-Konflikte)", totalIssues, contract.BrokenCallCount, contract.MethodMismatchCount)
		}
		alerts = append(alerts, BackgroundAlert{
			ID:         "contract-drift-broken-calls",
			Severity:   "critical",
			Category:   "contract_drift",
			Title:      title,
			Detail:     detail,
			Nodes:      nodes,
			DetectedAt: now,
		})
	}

	// 2. Critical alert for architectural guardrail violations.
	if guard.CriticalCount > 0 {
		nodes := make([]string, 0, maxIntelAlertNodes)
		seen := make(map[string]struct{})
		examples := make([]string, 0, 2)
		for _, v := range guard.Violations {
			if !strings.EqualFold(v.Severity, "critical") {
				continue
			}
			for _, candidate := range []string{v.From, v.To} {
				candidate = strings.TrimSpace(candidate)
				if candidate == "" {
					continue
				}
				if _, dup := seen[candidate]; !dup && len(nodes) < maxIntelAlertNodes {
					seen[candidate] = struct{}{}
					nodes = append(nodes, candidate)
				}
			}
			if len(examples) < 2 && strings.TrimSpace(v.Message) != "" {
				examples = append(examples, strings.TrimSpace(v.Message))
			}
		}
		detail := fmt.Sprintf("Architektur-Guard-Compliance liegt bei %d%% (Note %s, %d kritische Verstöße).",
			guard.ComplianceScore, guard.Grade, guard.CriticalCount)
		if len(examples) > 0 {
			detail = fmt.Sprintf("%s %s", detail, strings.Join(examples, " "))
		}
		alerts = append(alerts, BackgroundAlert{
			ID:         "guardrail-critical-violations",
			Severity:   "critical",
			Category:   "guardrail",
			Title:      fmt.Sprintf("%d kritische Architektur-Regelverstöße", guard.CriticalCount),
			Detail:     detail,
			Nodes:      nodes,
			DetectedAt: now,
		})
	}

	// 3. Critical or Warning alert for dependency cycles.
	if analytics != nil && analytics.CycleCount > 0 {
		sev := "warning"
		if analytics.CycleCount >= 3 {
			sev = "critical"
		}
		nodes := make([]string, 0, maxIntelAlertNodes)
		seen := make(map[string]struct{})
		firstChain := ""
		for _, c := range analytics.Cycles {
			if strings.EqualFold(c.Severity, "high") {
				sev = "critical"
			}
			if firstChain == "" {
				if strings.TrimSpace(c.Summary) != "" {
					firstChain = strings.TrimSpace(c.Summary)
				} else if len(c.Nodes) > 0 {
					firstChain = strings.Join(c.Nodes, " → ")
				}
			}
			for _, nid := range c.Nodes {
				nid = strings.TrimSpace(nid)
				if nid == "" {
					continue
				}
				if _, dup := seen[nid]; !dup && len(nodes) < maxIntelAlertNodes {
					seen[nid] = struct{}{}
					nodes = append(nodes, nid)
				}
			}
		}
		detail := fmt.Sprintf("%d zirkuläre Modul-Abhängigkeit(en) im Code-Graph gefunden.", analytics.CycleCount)
		if firstChain != "" {
			detail = fmt.Sprintf("%s Beispiel: %s", detail, firstChain)
		}
		alerts = append(alerts, BackgroundAlert{
			ID:         "dependency-cycles",
			Severity:   sev,
			Category:   "cycle",
			Title:      fmt.Sprintf("%d zirkuläre Abhängigkeiten erkannt", analytics.CycleCount),
			Detail:     detail,
			Nodes:      nodes,
			DetectedAt: now,
		})
	}

	// 4. Warning alert for sharp architecture health score regression.
	if delta.HasBaseline && delta.HealthDelta <= -5 {
		var nodes []string
		if len(delta.NewHubs) > 0 {
			limit := min(maxIntelAlertNodes, len(delta.NewHubs))
			nodes = make([]string, limit)
			copy(nodes, delta.NewHubs[:limit])
		}
		detail := fmt.Sprintf("Der Architektur-Health-Score ist seit dem letzten Checkpoint um %d Punkte gefallen.", -delta.HealthDelta)
		if strings.TrimSpace(delta.Summary) != "" {
			detail = fmt.Sprintf("%s %s", detail, strings.TrimSpace(delta.Summary))
		}
		alerts = append(alerts, BackgroundAlert{
			ID:         "health-score-drop",
			Severity:   "warning",
			Category:   "health_drop",
			Title:      fmt.Sprintf("Architektur-Health um %d Punkte gefallen", -delta.HealthDelta),
			Detail:     detail,
			Nodes:      nodes,
			DetectedAt: now,
		})
	}

	// 5. Warning or Info alert when >= 3 untested high-impact hotspots exist.
	if len(untestedHotspots) >= 3 {
		sev := "info"
		if len(untestedHotspots) >= 5 {
			sev = "warning"
		}
		nodes := make([]string, 0, min(maxIntelAlertNodes, len(untestedHotspots)))
		topNames := make([]string, 0, 3)
		for _, n := range untestedHotspots {
			if len(nodes) < maxIntelAlertNodes {
				nodes = append(nodes, n.ID)
			}
			if len(topNames) < 3 {
				name := n.File
				if name == "" {
					name = n.ID
				}
				topNames = append(topNames, name)
			}
		}
		detail := fmt.Sprintf("%d zentrale Dateien mit hohem Kopplungs- oder Änderungsgrad besitzen keine TESTS-Kante (Top: %s).",
			len(untestedHotspots), strings.Join(topNames, ", "))
		alerts = append(alerts, BackgroundAlert{
			ID:         "untested-hotspots",
			Severity:   sev,
			Category:   "untested_hotspot",
			Title:      fmt.Sprintf("%d ungetestete Architektur-Hotspots", len(untestedHotspots)),
			Detail:     detail,
			Nodes:      nodes,
			DetectedAt: now,
		})
	}

	sortBackgroundAlerts(alerts)

	return alerts
}

func sortBackgroundAlerts(alerts []BackgroundAlert) {
	sort.Slice(alerts, func(i, j int) bool {
		ri := archSeverityRank(alerts[i].Severity)
		rj := archSeverityRank(alerts[j].Severity)
		if ri != rj {
			return ri < rj
		}
		return alerts[i].ID < alerts[j].ID
	})
}

func detectDuplicatesBestEffort(g *CodeGraphSummary, cleanRoot string) DuplicateReport {
	if g == nil || cleanRoot == "" || isProtectedCodegraphPath(cleanRoot) {
		return DuplicateReport{Pairs: []DuplicatePair{}}
	}
	return DetectDuplicates(g, cleanRoot, intelDupMinSimilarity, intelDupLimit)
}

func buildDuplicateBackgroundAlert(now time.Time, dups DuplicateReport) (BackgroundAlert, bool) {
	if len(dups.Pairs) == 0 {
		return BackgroundAlert{}, false
	}

	nodes := make([]string, 0, min(maxIntelAlertNodes, len(dups.Pairs)*2))
	seen := make(map[string]struct{}, len(dups.Pairs)*2)
	examples := make([]string, 0, min(3, len(dups.Pairs)))

	for _, pair := range dups.Pairs {
		if len(examples) < 3 {
			examples = append(examples, fmt.Sprintf("%s ↔ %s (%d%%)", pair.FileA, pair.FileB, pair.SimilarityPct))
		}
		for _, candidate := range []string{pair.FileA, pair.FileB} {
			candidate = strings.TrimSpace(candidate)
			if candidate == "" {
				continue
			}
			if _, dup := seen[candidate]; !dup && len(nodes) < maxIntelAlertNodes {
				seen[candidate] = struct{}{}
				nodes = append(nodes, candidate)
			}
		}
	}

	detail := fmt.Sprintf("%d hochgradig ähnliche Code-Duplikat-Paar(e) (≥%d%% Ähnlichkeit) erkannt.",
		len(dups.Pairs), int(intelDupMinSimilarity*100))
	if len(examples) > 0 {
		detail = fmt.Sprintf("%s Top-Klone: %s.", detail, strings.Join(examples, ", "))
	}

	return BackgroundAlert{
		ID:         "duplicate-code-clones",
		Severity:   "warning",
		Category:   "duplicate",
		Title:      fmt.Sprintf("%d hochgradige Code-Duplikat-Paare erkannt", len(dups.Pairs)),
		Detail:     detail,
		Nodes:      nodes,
		DetectedAt: now,
	}, true
}

func recordHistoryPointBestEffort(cleanRoot string, g *CodeGraphSummary) {
	if cleanRoot == "" || g == nil || isProtectedCodegraphPath(cleanRoot) {
		return
	}
	dir := filepath.Join(cleanRoot, graphDirName)
	target := filepath.Join(dir, historyFileName)
	if config.IsProtectedPath(dir) || config.IsProtectedPath(target) {
		return
	}
	_, _ = RecordHistoryPoint(cleanRoot, g)
}

func refreshAgentBriefBestEffort(g *CodeGraphSummary, idx *GraphIndex, cleanRoot string, pre *PrecomputedIntelContext) {
	if g == nil || cleanRoot == "" || isProtectedCodegraphPath(cleanRoot) {
		return
	}
	dir := filepath.Join(cleanRoot, graphDirName)
	target := filepath.Join(dir, "agent-brief.md")
	if config.IsProtectedPath(dir) || config.IsProtectedPath(target) {
		return
	}
	brief := GenerateAgentBriefWithContext(g, idx, cleanRoot, intelBriefMaxTokens, pre)
	_, _ = WriteAgentBriefFile(cleanRoot, brief)
}

func (e *Engine) syncWorkspaceMemoryBestEffort(g *CodeGraphSummary, idx *GraphIndex, cleanRoot, wsID string, pre *PrecomputedIntelContext) {
	if e == nil || g == nil || cleanRoot == "" || isProtectedCodegraphPath(cleanRoot) {
		return
	}
	memStore := e.loadMemoryStore()
	if memStore == nil || e.store == nil {
		return
	}
	if strings.TrimSpace(wsID) == "" {
		wsID = e.resolveWorkspaceIDForRoot(cleanRoot, "")
	}
	if wsID == "" {
		return
	}
	_, _ = SyncGraphToMemoryWithContext(g, idx, cleanRoot, wsID, memStore, pre)
}

func (e *Engine) resolveWorkspaceIDForRoot(cleanRoot, rootKey string) string {
	if e == nil || e.store == nil || cleanRoot == "" {
		return ""
	}
	if rootKey == "" {
		rootKey = canonicalPathKey(cleanRoot)
	}
	snap := e.store.Snapshot()
	for _, ws := range snap.Workspaces {
		if ws.Archived || strings.TrimSpace(ws.ID) == "" {
			continue
		}
		wsBase := resolveRepoPath("", ws.Path)
		if wsBase != "" {
			if _, wsKey, err := normalizeEngineRoot(wsBase); err == nil && wsKey == rootKey {
				return ws.ID
			}
			if canonicalPathKey(wsBase) == rootKey {
				return ws.ID
			}
		}
		for _, layer := range ws.Layers {
			layerPath := resolveRepoPath(wsBase, layer.Path)
			if layerPath == "" {
				continue
			}
			if _, layerKey, err := normalizeEngineRoot(layerPath); err == nil && layerKey == rootKey {
				return ws.ID
			}
			if canonicalPathKey(layerPath) == rootKey {
				return ws.ID
			}
		}
	}
	return ""
}

func buildBackgroundIntelSummary(
	totalSweeps int,
	healthScore int,
	healthGrade string,
	guardCompliance int,
	contractCoverage int,
	modularity float64,
	untestedHotspots []GraphNode,
	alerts []BackgroundAlert,
) string {
	criticalCnt := 0
	for _, a := range alerts {
		if a.Severity == "critical" {
			criticalCnt++
		}
	}

	switch {
	case criticalCnt > 0:
		return fmt.Sprintf(
			"Hintergrund-Analyse #%d: %d kritische Warnung(en) (%d gesamt) — Health %d/100 (%s), Guard %d%%, API-Contracts %d%%, Modularität %.2f.",
			totalSweeps, criticalCnt, len(alerts), healthScore, healthGrade, guardCompliance, contractCoverage, modularity,
		)
	case len(alerts) > 0:
		return fmt.Sprintf(
			"Hintergrund-Analyse #%d: %d Hinweis(e), %d ungetestete Hotspots — Health %d/100 (%s), Guard %d%%, API-Contracts %d%%, Modularität %.2f.",
			totalSweeps, len(alerts), len(untestedHotspots), healthScore, healthGrade, guardCompliance, contractCoverage, modularity,
		)
	default:
		return fmt.Sprintf(
			"Hintergrund-Analyse #%d: Architektur stabil — Health %d/100 (%s), Guard %d%%, API-Contracts %d%%, Modularität %.2f, %d ungetestete Hotspots.",
			totalSweeps, healthScore, healthGrade, guardCompliance, contractCoverage, modularity, len(untestedHotspots),
		)
	}
}

func persistIntelDigestBestEffort(cleanRoot string, report BackgroundIntelReport) {
	if cleanRoot == "" || isProtectedCodegraphPath(cleanRoot) {
		return
	}
	dir := filepath.Join(cleanRoot, graphDirName)
	target := filepath.Join(dir, intelDigestFileName)
	if config.IsProtectedPath(dir) || config.IsProtectedPath(target) {
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')
	_ = writeFileAtomic(target, data, 0o644)
}

func (e *Engine) publishCriticalIntelAlerts(cleanRoot, wsID string, report BackgroundIntelReport) {
	if e == nil || e.bus == nil {
		return
	}

	criticalTitles := make([]string, 0, len(report.Alerts))
	for _, a := range report.Alerts {
		if a.Severity == "critical" {
			criticalTitles = append(criticalTitles, a.Title)
		}
	}
	if len(criticalTitles) == 0 {
		return
	}

	preview := criticalTitles[0]
	if len(criticalTitles) > 1 {
		preview = fmt.Sprintf("%s (+%d weitere)", criticalTitles[0], len(criticalTitles)-1)
	}

	workspaceID := strings.TrimSpace(wsID)
	if workspaceID == "" {
		workspaceID = e.resolveWorkspaceIDForRoot(cleanRoot, "")
	}
	if workspaceID == "" {
		workspaceID = "global"
	}

	e.bus.Publish(bus.Event{
		WorkspaceID: workspaceID,
		Provider:    "zenit-ops",
		AgentName:   "graph-intel",
		Type:        bus.EventTask,
		Message: fmt.Sprintf("Graph-Intel (%s): %d kritische Architektur-Warnung(en) — %s",
			filepath.Base(cleanRoot), len(criticalTitles), preview),
		Data: map[string]any{
			"rootPath":         cleanRoot,
			"workspaceId":      workspaceID,
			"totalSweeps":      report.TotalSweeps,
			"criticalCount":    len(criticalTitles),
			"alertCount":       len(report.Alerts),
			"healthScore":      report.HealthScore,
			"healthGrade":      report.HealthGrade,
			"guardCompliance":  report.GuardCompliance,
			"contractCoverage": report.ContractCoverage,
			"modularity":       report.Modularity,
		},
	})
}
