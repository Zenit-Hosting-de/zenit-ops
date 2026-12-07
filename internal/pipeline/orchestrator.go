package pipeline

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/providers"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/telemetry"
)

const (
	defaultLayerTimeoutSec    = 1200 // 20 minutes inactivity/stall watchdog (resets on any stream or file activity)
	defaultPlannerTimeoutSec  = 300  // 5 minutes inactivity/stall watchdog for orchestrator decomposition
	defaultVerifierTimeoutSec = 600  // 10 minutes inactivity/stall watchdog for post-run read-only verifier
	graphCacheTTL             = 30 * time.Second
	maxGraphCacheEntries      = 64
)

type cachedGraphEntry struct {
	graph     *codegraph.CodeGraphSummary
	fetchedAt time.Time
}

var (
	graphCacheMu sync.Mutex
	graphCache   = make(map[string]cachedGraphEntry)
)

// loadGraphCached avoids re-reading and unmarshaling .zenit-graph/graph.json from disk
// multiple times across pre-planning, prompt building, and multi-layer scheduling.
func loadGraphCached(dir string) (*codegraph.CodeGraphSummary, error) {
	cleanDir := filepath.Clean(strings.TrimSpace(dir))
	if cleanDir == "" || cleanDir == "." {
		return nil, os.ErrNotExist
	}
	now := time.Now()
	graphCacheMu.Lock()
	if entry, ok := graphCache[cleanDir]; ok && now.Sub(entry.fetchedAt) < graphCacheTTL && entry.graph != nil {
		g := entry.graph
		graphCacheMu.Unlock()
		return g, nil
	}
	graphCacheMu.Unlock()

	g, err := codegraph.LoadOrBuild(cleanDir)
	if err != nil || g == nil {
		return g, err
	}

	graphCacheMu.Lock()
	if len(graphCache) >= maxGraphCacheEntries {
		var oldestKey string
		var oldestTime time.Time
		for k, v := range graphCache {
			if oldestKey == "" || v.fetchedAt.Before(oldestTime) {
				oldestKey = k
				oldestTime = v.fetchedAt
			}
		}
		if oldestKey != "" {
			delete(graphCache, oldestKey)
		}
	}
	graphCache[cleanDir] = cachedGraphEntry{graph: g, fetchedAt: time.Now()}
	graphCacheMu.Unlock()
	return g, nil
}

// BuildGraphPrePlan builds a deterministic Zero-LLM execution plan across all configured
// workspace layers in parallel using codegraph.PlanTaskFromGraph (affected files, routes, tests, risk).
func BuildGraphPrePlan(ws config.Workspace, ticket string) *OrchestratorPlan {
	plan := &OrchestratorPlan{
		Mode:           "zero-llm",
		SelectedLayers: make([]string, 0, len(ws.Layers)),
		RiskLevel:      "low",
		Tasks:          make(map[string]PlannedLayerTask, len(ws.Layers)),
		GeneratedAt:    time.Now().UTC(),
	}

	hasConcrete := false
	for _, l := range ws.Layers {
		if !config.IsOrchestratorRole(l.Role) {
			hasConcrete = true
			break
		}
	}

	type prePlanResult struct {
		layerID     string
		task        PlannedLayerTask
		summaryPart string
		riskScore   int
		riskLevel   string
	}
	results := make([]prePlanResult, len(ws.Layers))
	var wg sync.WaitGroup
	for i, l := range ws.Layers {
		plan.SelectedLayers = append(plan.SelectedLayers, l.ID)
		wg.Add(1)
		go func(idx int, l config.LayerConfig) {
			defer wg.Done()
			layerDir := resolveLayerExecDir(ws, l)

			task := PlannedLayerTask{
				LayerID:   l.ID,
				Subagent:  strings.TrimSpace(l.AgentProfile),
				DependsOn: append([]string(nil), l.DependsOn...),
				RiskLevel: "low",
			}
			if task.Subagent == "" {
				if sp, ok := config.ResolveDefaultSubagentForRole(layerDir, l.Role); ok {
					task.Subagent = sp.ID
				} else if sp, ok := config.ResolveDefaultSubagentForRole(ws.Path, l.Role); ok {
					task.Subagent = sp.ID
				}
			}

			res := prePlanResult{layerID: l.ID, task: task}
			// Do not build a single-repo codegraph on the Hub/Orchestrator parent directory when concrete repos exist.
			if !(hasConcrete && config.IsOrchestratorRole(l.Role)) && layerDir != "" && !config.IsProtectedPath(layerDir) {
				if info, err := os.Stat(layerDir); err == nil && info.IsDir() {
					if g, err := loadGraphCached(layerDir); err == nil && g != nil && len(g.Nodes) > 0 {
						gp := codegraph.PlanTaskFromGraph(g, nil, layerDir, ticket, nil, 8)
						task.RiskLevel = gp.RiskLevel
						task.RiskScore = gp.RiskScore
						task.AffectedRoutes = append([]string(nil), gp.AffectedRoutes...)
						task.AffectedTests = append([]string(nil), gp.AffectedTests...)
						for _, st := range gp.Steps {
							if strings.TrimSpace(st.File) != "" {
								task.FocusFiles = append(task.FocusFiles, st.File)
							}
						}
						res.task = task
						res.riskScore = gp.RiskScore
						res.riskLevel = gp.RiskLevel
						if len(task.FocusFiles) > 0 {
							res.summaryPart = fmt.Sprintf("%s (%d Fokus-Dateien, Risiko %s)", l.Name, len(task.FocusFiles), gp.RiskLevel)
						}
					}
				}
			}
			results[idx] = res
		}(i, l)
	}
	wg.Wait()

	maxRisk := 0
	var summaryParts []string
	for _, r := range results {
		plan.Tasks[r.layerID] = r.task
		if r.riskScore > maxRisk {
			maxRisk = r.riskScore
			plan.RiskLevel = r.riskLevel
		}
		if r.summaryPart != "" {
			summaryParts = append(summaryParts, r.summaryPart)
		}
	}

	plan.RiskScore = maxRisk
	if len(summaryParts) > 0 {
		plan.Rationale = "Zero-LLM CodeGraph Pre-Plan: " + strings.Join(summaryParts, "; ")
	} else {
		plan.Rationale = "Standard Multi-Layer Ausführungsplan erstellt."
	}
	return plan
}

// runOrchestratorPlan executes the hybrid Organisator-Agent planning phase:
// 1. Deterministic Zero-LLM CodeGraph Pre-Plan across layers
// 2. Optional Master-Orchestrator LLM decomposition (when AutoPlan=true) returning focused per-layer subtask prompts.
func (e *Engine) runOrchestratorPlan(rt *runRuntime) *OrchestratorPlan {
	e.mu.RLock()
	ws := rt.workspace
	runID := rt.run.ID
	ticket := rt.run.Ticket
	autoPlan := rt.run.AutoPlan
	startLayer := rt.run.StartLayer
	runCtx := rt.ctx
	e.mu.RUnlock()

	prePlan := BuildGraphPrePlan(ws, ticket)
	if !autoPlan {
		e.writeBlackboardArtifact(runID, "plan.json", prePlan)
		return prePlan
	}

	// Select provider for Organisator-Agent (prefer workspace default or startLayer provider)
	providerID := strings.TrimSpace(ws.DefaultProvider)
	if providerID == "" {
		if sc, ok := rt.layerConfigs[startLayer]; ok && sc.Provider != "" {
			providerID = sc.Provider
		}
	}
	if providerID == "" && e.store != nil {
		providerID = e.store.Snapshot().DefaultProvider
	}

	prov, ok := e.registry.Get(providerID)
	if !ok {
		e.writeBlackboardArtifact(runID, "plan.json", prePlan)
		return prePlan
	}

	allowed, _, releaseBudget := e.guardian.AllowRun(providerID)
	defer releaseBudget()
	if !allowed {
		e.writeBlackboardArtifact(runID, "plan.json", prePlan)
		return prePlan
	}

	// Load master orchestrator persona if present
	var masterSpec *config.SubagentSpec
	if sp, found := config.LoadSubagent(ws.Path, "master"); found {
		masterSpec = &sp
	}
	model, effort, routingReason := ResolveTierModel(providerID, config.TierOrchestrator, 0)
	if masterSpec != nil {
		if masterSpec.Model != "" {
			model = masterSpec.Model
		}
		if masterSpec.Effort != "" {
			effort = masterSpec.Effort
		}
	}

	e.bus.Publish(bus.Event{
		WorkspaceID: ws.ID,
		Provider:    providerID,
		AgentName:   "master",
		RunID:       runID,
		SpanID:      "span-orchestrator-" + runID,
		Subagent:    "master",
		Type:        bus.EventTask,
		Message:     fmt.Sprintf("Organisator-Agent zerlegt Ticket in Subagent-Teilaufträge (%s/%s)", providerID, model),
		Data:        map[string]any{"pipelineRunId": runID, "routingReason": routingReason},
	})

	prompt := buildOrchestratorPlanPrompt(ws, ticket, prePlan, masterSpec)
	planWatchdog := providers.NewIdleWatchdog(runCtx, time.Duration(defaultPlannerTimeoutSec)*time.Second, ws.Path)
	defer planWatchdog.Stop()

	var outBuf strings.Builder
	recordedUsage := false
	usageMeta := telemetry.UsageMeta{
		Model:       model,
		Purpose:     "orchestrator_plan",
		AgentName:   "master",
		TaskSummary: "Plan: " + ticket,
		JobID:       runID,
	}

	err := prov.Run(planWatchdog.Context(), providers.RunRequest{
		WorkspaceID:   ws.ID,
		WorkspacePath: ws.Path,
		Prompt:        prompt,
		AgentName:     "master",
		Mode:          "orchestrator",
		Model:         model,
		Effort:        effort,
		ReadOnly:      true,
	}, func(line providers.ParsedLine) {
		planWatchdog.Touch()
		outBuf.WriteString(line.Message)
		outBuf.WriteByte('\n')
		if line.Usage != nil {
			rec := e.tracker.RecordFromHintWithMeta(ws.ID, providerID, line.Usage, usageMeta)
			if rec.TotalTokens > 0 || rec.CostUSD > 0 {
				e.addRunCost(rt, rec.CostUSD)
				recordedUsage = true
			}
		} else if !isDeferredStepLine(line) {
			if parsedRec, ok := telemetry.ParseUsageLine(ws.ID, providerID, line.Raw); ok {
				telemetry.ApplyMeta(parsedRec, usageMeta)
				rec := e.tracker.Record(*parsedRec)
				if rec.TotalTokens > 0 || rec.CostUSD > 0 {
					e.addRunCost(rt, rec.CostUSD)
					recordedUsage = true
				}
			}
		}
	})

	if !recordedUsage && outBuf.Len() > 0 {
		fb := telemetry.EstimateFallbackWithMeta(ws.ID, providerID, prompt, outBuf.String(), usageMeta)
		rec := e.tracker.Record(fb)
		e.addRunCost(rt, rec.CostUSD)
	}

	if runCtx.Err() != nil {
		return nil
	}

	if err == nil {
		if parsed := parseOrchestratorPlanOutput(outBuf.String(), prePlan); parsed != nil {
			parsed.Mode = "hybrid-llm"
			parsed.GeneratedAt = time.Now().UTC()
			e.writeBlackboardArtifact(runID, "plan.json", parsed)
			return parsed
		}
	}

	// Graceful fallback to deterministic Zero-LLM plan
	e.writeBlackboardArtifact(runID, "plan.json", prePlan)
	return prePlan
}

func buildOrchestratorPlanPrompt(ws config.Workspace, ticket string, prePlan *OrchestratorPlan, masterSpec *config.SubagentSpec) string {
	var sb strings.Builder
	sb.WriteString("[Zenit Ops Organisator-Agent — Hybrid Task Decomposition]\n")
	if masterSpec != nil && strings.TrimSpace(masterSpec.Body) != "" {
		sb.WriteString(strings.TrimSpace(masterSpec.Body))
		sb.WriteString("\n\n")
	}
	fmt.Fprintf(&sb, "## Ticket\n%s\n\n", ticket)

	if contracts, err := config.ReadDoc(ws.Path, "CONTRACTS.md"); err == nil && strings.TrimSpace(contracts) != "" {
		fmt.Fprintf(&sb, "## Aktuelle Verträge (CONTRACTS.md)\n%s\n\n", truncateText(strings.TrimSpace(contracts), 2000))
	}

	sb.WriteString("## Verfügbare Ebenen & Zero-LLM Graph-Analyse\n")
	for _, l := range ws.Layers {
		t := prePlan.Tasks[l.ID]
		fmt.Fprintf(&sb, "- `%s` (%s, Rolle: %s, Triggers: %v, DependsOn: %v, Risiko: %s)\n",
			l.ID, l.Name, l.Role, l.Triggers, l.DependsOn, t.RiskLevel)
		if len(t.FocusFiles) > 0 {
			fmt.Fprintf(&sb, "  Fokus-Dateien: %s\n", strings.Join(t.FocusFiles, ", "))
		}
		if len(t.AffectedTests) > 0 {
			fmt.Fprintf(&sb, "  Relevante Tests: %s\n", strings.Join(t.AffectedTests, ", "))
		}
	}

	sb.WriteString("\n## Planungs-Speed-Regel\nBleibe strikt schnell: führe KEINE kompletten Test-Suiten (`dotnet test`, `go test ./...`, `ng test`, `npm test`) aus — nutze CodeGraph + gezielte Quelltext-Stichproben und liefere den JSON-Delegationsplan (`tasks`-Map mit `\"skip\": true` für unbetroffene Repos) zügig, da Spoke-Worker und Verifier die Tests selbst ausführen.\n")

	sb.WriteString("\n## Ausgabeformat (EXAKT EIN JSON-Block, Read-Only — verändere keine Dateien!)\n")
	sb.WriteString("```json\n")
	sb.WriteString("{\n")
	sb.WriteString("  \"rationale\": \"Kurze Architektur-Begründung\",\n")
	sb.WriteString("  \"tasks\": {\n")
	sb.WriteString("    \"<layerId>\": {\n")
	sb.WriteString("      \"subtaskPrompt\": \"Präziser, fokussierter Arbeitsauftrag für diese Ebene\",\n")
	sb.WriteString("      \"acceptanceCriteria\": [\"Kriterium 1\", \"Kriterium 2\"],\n")
	sb.WriteString("      \"skip\": false,\n")
	sb.WriteString("      \"skipReason\": \"\"\n")
	sb.WriteString("    }\n")
	sb.WriteString("  }\n")
	sb.WriteString("}\n")
	sb.WriteString("```\n")
	return sb.String()
}

func parseOrchestratorPlanOutput(raw string, base *OrchestratorPlan) *OrchestratorPlan {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}

	var jsonStr string
	if matches := jsonFenceRe.FindAllStringSubmatch(trimmed, -1); len(matches) > 0 {
		jsonStr = matches[len(matches)-1][1]
	} else if start := strings.Index(trimmed, "{"); start >= 0 {
		if end := strings.LastIndex(trimmed, "}"); end > start {
			jsonStr = trimmed[start : end+1]
		}
	}
	if jsonStr == "" {
		return nil
	}

	var decoded struct {
		Rationale string `json:"rationale"`
		Tasks     map[string]struct {
			Subagent           string   `json:"subagent"`
			SubtaskPrompt      string   `json:"subtaskPrompt"`
			AcceptanceCriteria []string `json:"acceptanceCriteria"`
			DependsOn          []string `json:"dependsOn"`
			Skip               bool     `json:"skip"`
			SkipReason         string   `json:"skipReason"`
		} `json:"tasks"`
	}
	if err := json.Unmarshal([]byte(jsonStr), &decoded); err != nil {
		return nil
	}

	merged := *base
	merged.Tasks = make(map[string]PlannedLayerTask, len(base.Tasks))
	for id, baseTask := range base.Tasks {
		t := baseTask
		if override, ok := decoded.Tasks[id]; ok {
			if strings.TrimSpace(override.Subagent) != "" {
				t.Subagent = strings.TrimSpace(override.Subagent)
			}
			if strings.TrimSpace(override.SubtaskPrompt) != "" {
				t.SubtaskPrompt = strings.TrimSpace(override.SubtaskPrompt)
			}
			if len(override.AcceptanceCriteria) > 0 {
				t.AcceptanceCriteria = override.AcceptanceCriteria
			}
			if len(override.DependsOn) > 0 {
				t.DependsOn = override.DependsOn
			}
			t.Skip = override.Skip
			t.SkipReason = strings.TrimSpace(override.SkipReason)
		}
		merged.Tasks[id] = t
	}
	if strings.TrimSpace(decoded.Rationale) != "" {
		merged.Rationale = strings.TrimSpace(decoded.Rationale)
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

// runLayerDiffGate executes the deterministic zero-LLM static security & hygiene scan
// over committed diffs since baseBranch (<base>...HEAD), uncommitted git diffs, AND untracked files
// after a writing layer finishes so agents cannot bypass review simply by running git commit.
func runLayerDiffGate(ctx context.Context, execDir, layerName string, baseBranch ...string) (safe bool, findings []reviewer.Finding) {
	if strings.TrimSpace(execDir) == "" {
		return true, nil
	}
	diffCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	var allFindings []reviewer.Finding
	seen := make(map[string]struct{})
	appendUnique := func(items []reviewer.Finding) {
		for _, item := range items {
			key := fmt.Sprintf("%s|%s|%s|%d|%s", item.Severity, item.Category, item.File, item.Line, item.Message)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			allFindings = append(allFindings, item)
		}
	}

	// 1. Inspect committed changes since baseBranch / starting HEAD (<base>...HEAD)
	if len(baseBranch) > 0 {
		base := strings.TrimSpace(baseBranch[0])
		if isSafeGitRef(base) {
			committedDiff := gitDiffRange(diffCtx, execDir, base)
			if strings.TrimSpace(committedDiff) != "" {
				f, _, _, _, _ := reviewer.AnalyzeDiff(layerName, committedDiff)
				appendUnique(f)
			}
		}
	}

	// 2. Inspect uncommitted tracked changes (git diff HEAD)
	if diffText, err := gitops.Diff(diffCtx, execDir, ""); err == nil && strings.TrimSpace(diffText) != "" {
		f, _, _, _, _ := reviewer.AnalyzeDiff(layerName, diffText)
		appendUnique(f)
	}

	// 3. Inspect untracked files
	uFindings, _, _, _, _ := reviewer.ScanUntrackedFiles(diffCtx, layerName, execDir)
	if len(uFindings) > 0 {
		appendUnique(uFindings)
	}
	if allFindings == nil {
		allFindings = []reviewer.Finding{}
	}

	safe = true
	for _, item := range allFindings {
		if item.Severity == "critical" {
			safe = false
			break
		}
	}
	return safe, allFindings
}

func isSafeGitRef(ref string) bool {
	if ref == "" || strings.HasPrefix(ref, "-") {
		return false
	}
	for _, r := range ref {
		if r <= 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func gitDiffRange(ctx context.Context, dir, baseRef string) string {
	cmd := gitCmd(ctx, dir, "diff", baseRef+"...HEAD", "--")
	if out, err := cmd.Output(); err == nil {
		return string(out)
	}
	// Fallback to two-dot range when merge-base is unavailable (e.g. shallow/detached commits).
	cmd2 := gitCmd(ctx, dir, "diff", baseRef+"..HEAD", "--")
	if out, err := cmd2.Output(); err == nil {
		return string(out)
	}
	return ""
}

// buildSmartGraphContext chooses the targeted token-budgeted PackContext when a cached graph
// exists, falling back cleanly to RenderPromptGraphBlock.
func buildSmartGraphContext(execDir, query string, focusFiles []string) string {
	if strings.TrimSpace(execDir) == "" || config.IsProtectedPath(execDir) {
		return ""
	}
	if g, err := loadGraphCached(execDir); err == nil && g != nil && len(g.Nodes) > 0 {
		packed := codegraph.PackContext(g, execDir, codegraph.ContextPackRequest{
			Task:            query,
			FocusFiles:      focusFiles,
			MaxTokens:       1400,
			MaxFiles:        8,
			IncludeSnippets: false,
			IncludeTests:    true,
		})
		if strings.TrimSpace(packed.PromptMarkdown) != "" {
			return truncateText(packed.PromptMarkdown, 3600)
		}
	}
	return codegraph.RenderPromptGraphBlock(execDir, query, 1800)
}

// runVerifierAndSynthesize runs the optional Read-Only Verifier/Code-Reviewer subagent
// across all completed layers (passing real worktree paths, branches, and committed+uncommitted diffs)
// and creates the final SPOC SynthesisReport.
func (e *Engine) runVerifierAndSynthesize(rt *runRuntime) *SynthesisReport {
	e.mu.RLock()
	snap := cloneRun(rt.run)
	ws := rt.workspace
	runCtx := rt.ctx
	currentCost := rt.runCostUSD
	e.mu.RUnlock()

	report := &SynthesisReport{
		Verdict:         "PASS",
		CompletedLayers: []string{},
		SkippedLayers:   []string{},
		ContractLayers:  []string{},
		GeneratedAt:     time.Now().UTC(),
	}

	var diffSummaryBuf strings.Builder
	var layerDiffBlocks strings.Builder

	type verifierDiffTarget struct {
		le        *LayerExecution
		targetDir string
		diff      gitops.LayerReviewDiff
	}
	var diffTargets []verifierDiffTarget

	for _, id := range snap.LayerOrder {
		le := snap.Layers[id]
		if le == nil {
			continue
		}
		switch le.Status {
		case StateDone:
			report.CompletedLayers = append(report.CompletedLayers, id)
		case StateSkipped:
			report.SkippedLayers = append(report.SkippedLayers, id)
		}
		if le.ContractChanged {
			report.ContractLayers = append(report.ContractLayers, id)
		}
		for _, f := range le.ReviewFindings {
			switch f.Severity {
			case "critical":
				report.CriticalFindings++
			case "warning":
				report.WarningFindings++
			}
		}
		if le.Summary != "" {
			fmt.Fprintf(&diffSummaryBuf, "- **%s** (`%s`, %s): %s\n", le.LayerName, le.LayerID, le.Status, truncateText(le.Summary, 300))
		}

		if le.Status == StateDone && snap.EnableVerifier && !isReadOnlyOrchestrator(le.Role, le.Access) {
			targetDir := strings.TrimSpace(le.WorkDir)
			if targetDir == "" {
				targetDir = strings.TrimSpace(le.RepoPath)
			}
			diffTargets = append(diffTargets, verifierDiffTarget{le: le, targetDir: targetDir})
		}
	}

	// Inspect git diffs across all completed repos in parallel for fast multi-repo verification.
	if len(diffTargets) > 0 {
		var wg sync.WaitGroup
		for i := range diffTargets {
			if diffTargets[i].targetDir == "" {
				continue
			}
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				inspectCtx, cancel := context.WithTimeout(runCtx, 8*time.Second)
				defer cancel()
				diffTargets[idx].diff = gitops.InspectReviewDiff(inspectCtx, diffTargets[idx].targetDir, diffTargets[idx].le.BaseBranch)
			}(i)
		}
		wg.Wait()

		// Distribute diff budget fairly across all completed repos so later repos are never starved.
		const totalDiffBudget = 18000
		perLayerLimit := totalDiffBudget / len(diffTargets)
		if perLayerLimit > 6000 {
			perLayerLimit = 6000
		}
		if perLayerLimit < 1800 {
			perLayerLimit = 1800
		}

		for _, dt := range diffTargets {
			le := dt.le
			rd := dt.diff
			fmt.Fprintf(&layerDiffBlocks, "### Ebene: %s (`%s`)\n", le.LayerName, le.LayerID)
			if dt.targetDir != "" {
				fmt.Fprintf(&layerDiffBlocks, "- Arbeitsverzeichnis / Worktree: `%s` (usingWorktree: %v)\n", dt.targetDir, le.UsingWorktree)
			}
			if le.Branch != "" {
				if le.BaseBranch != "" {
					fmt.Fprintf(&layerDiffBlocks, "- Branch: `%s` (Basis: `%s`)\n", le.Branch, le.BaseBranch)
				} else {
					fmt.Fprintf(&layerDiffBlocks, "- Branch: `%s`\n", le.Branch)
				}
			}
			if dt.targetDir != "" {
				if rd.CommitCount > 0 {
					fmt.Fprintf(&layerDiffBlocks, "- Commits seit Basis-Branch: %d\n", rd.CommitCount)
				}
				if len(rd.ChangedFiles) > 0 {
					fileList := make([]string, 0, len(rd.ChangedFiles))
					for i, ch := range rd.ChangedFiles {
						if i >= 30 {
							fileList = append(fileList, fmt.Sprintf("... (+%d weitere)", len(rd.ChangedFiles)-i))
							break
						}
						fileList = append(fileList, fmt.Sprintf("[%s] %s", ch.Status, ch.Path))
					}
					fmt.Fprintf(&layerDiffBlocks, "- Geänderte Dateien (%d): %s\n", len(rd.ChangedFiles), strings.Join(fileList, ", "))
				}
				if strings.TrimSpace(rd.DiffStat) != "" {
					stat := truncateText(rd.DiffStat, 1200)
					fence := reviewer.CodeFence(stat)
					fmt.Fprintf(&layerDiffBlocks, "- Diff-Stat:\n%s\n%s\n%s\n", fence, stat, fence)
				}
				if strings.TrimSpace(rd.Diff) != "" {
					excerpt := truncateText(rd.Diff, perLayerLimit)
					fence := reviewer.CodeFence(excerpt)
					fmt.Fprintf(&layerDiffBlocks, "- Git-Diff (baseBranch...HEAD + Working Tree):\n%sdiff\n%s\n%s\n", fence, excerpt, fence)
				}
			}
			layerDiffBlocks.WriteByte('\n')
		}
	}

	if report.CriticalFindings > 0 {
		report.Verdict = "CHANGES_REQUESTED"
	} else if report.WarningFindings > 0 {
		report.Verdict = "WARN"
	}

	diffHash := ""
	h := sha256.New()
	diffBytes := 0
	for _, dt := range diffTargets {
		h.Write([]byte(dt.diff.Diff))
		h.Write([]byte(dt.diff.DiffStat))
		diffBytes += len(dt.diff.Diff) + len(dt.diff.DiffStat)
		// The diff lists untracked files by name only, so their size and mtime stand in for content.
		for _, f := range dt.diff.ChangedFiles {
			if f.Status != "??" && f.Status != "?" {
				continue
			}
			if fi, err := os.Stat(filepath.Join(dt.targetDir, f.Path)); err == nil {
				fmt.Fprintf(h, "%s|%d|%d\n", f.Path, fi.Size(), fi.ModTime().UnixNano())
			}
		}
	}
	if diffBytes > 0 { // no visible diff (e.g. no git repo) proves nothing about an unchanged tree
		diffHash = hex.EncodeToString(h.Sum(nil))
	}
	e.mu.Lock()
	prevDiffHash := rt.lastVerifiedDiffHash
	rt.lastVerifiedDiffHash = diffHash
	e.mu.Unlock()
	prev := snap.Synthesis
	// A fix loop that changed nothing cannot change the verdict: reuse it instead of paying for another verifier run.
	reuseVerdict := snap.EnableVerifier && snap.VerifierFixCount > 0 && prev != nil && prev.VerifierVerdict == "CHANGES_REQUESTED" &&
		diffHash != "" && diffHash == prevDiffHash
	if reuseVerdict {
		report.VerifierAgent = prev.VerifierAgent
		report.VerifierVerdict = prev.VerifierVerdict
		report.Verdict = "CHANGES_REQUESTED"
		report.VerifierOutput = prev.VerifierOutput
		report.AffectedLayers = append([]string(nil), prev.AffectedLayers...)
	}

	// Optional Read-Only Verifier Subagent pass
	verifierNote := "Verifier wurde nicht ausgeführt (Provider nicht verfügbar, gesperrt oder Budget erschöpft)"
	withinBudget := snap.MaxCostUSD <= 0 || currentCost < snap.MaxCostUSD
	if snap.EnableVerifier && !reuseVerdict && runCtx.Err() == nil && len(report.CompletedLayers) > 0 && withinBudget {
		verifierDir := ws.Path
		if len(report.CompletedLayers) == 1 {
			if single := snap.Layers[report.CompletedLayers[0]]; single != nil {
				if d := strings.TrimSpace(single.WorkDir); d != "" {
					verifierDir = d
				} else if d := strings.TrimSpace(single.RepoPath); d != "" {
					verifierDir = d
				}
			}
		}

		verifierRef := strings.TrimSpace(snap.VerifierAgent)
		if verifierRef == "" {
			if _, ok := config.LoadSubagent(verifierDir, "code-reviewer"); ok {
				verifierRef = "code-reviewer"
			} else if _, ok := config.LoadSubagent(ws.Path, "code-reviewer"); ok {
				verifierRef = "code-reviewer"
			} else {
				verifierRef = "verifier"
			}
		}
		report.VerifierAgent = verifierRef

		providerID := strings.TrimSpace(ws.DefaultProvider)
		if providerID == "" {
			if first := snap.Layers[report.CompletedLayers[0]]; first != nil {
				providerID = first.Provider
			}
		}
		if prov, ok := e.registry.Get(providerID); ok {
			allowed, _, releaseBudget := e.guardian.AllowRun(providerID)
			defer releaseBudget()
			if allowed {
				var vSpec *config.SubagentSpec
				if sp, found := config.LoadSubagent(verifierDir, verifierRef); found {
					vSpec = &sp
				} else if sp, found := config.LoadSubagent(ws.Path, verifierRef); found {
					vSpec = &sp
				}
				model, effort, _ := ResolveTierModel(providerID, config.TierVerifier, 0)
				if vSpec != nil {
					if vSpec.Model != "" {
						model = vSpec.Model
					}
					if vSpec.Effort != "" {
						effort = vSpec.Effort
					}
				}

				var vPrompt strings.Builder
				vPrompt.WriteString("[Zenit Ops Post-Pipeline Read-Only Verifier Gate]\n")
				if vSpec != nil {
					personaDir := verifierDir
					if personaDir == "" {
						personaDir = ws.Path
					}
					vPrompt.WriteString(config.RenderSubagentPromptBlock(personaDir, *vSpec, 2500))
					vPrompt.WriteString("\n\n")
				}
				fmt.Fprintf(&vPrompt, "## Ticket\n%s\n\n## Abgeschlossene Ebenen\n%s\n", snap.Ticket, diffSummaryBuf.String())
				if layerDiffBlocks.Len() > 0 {
					vPrompt.WriteString("## Worktrees, Branches & tatsächliche Git-Diffs\n")
					vPrompt.WriteString(layerDiffBlocks.String())
				}
				if prev != nil && snap.VerifierFixCount > 0 && strings.TrimSpace(prev.VerifierOutput) != "" {
					fmt.Fprintf(&vPrompt, "\n## Befunde der vorherigen Prüfung\n%s\n\nPrüfe zuerst, ob diese Befunde behoben sind.\n", tailText(prev.VerifierOutput, 1500))
				}
				vPrompt.WriteString("\nPrüfe die Änderungen strikt im Read-Only-Modus und beginne dein Urteil mit `VERDICT: PASS` oder `VERDICT: CHANGES_REQUESTED`.\n")
				if len(diffTargets) > 1 {
					vPrompt.WriteString("Wenn `VERDICT: CHANGES_REQUESTED` zutrifft, gib direkt darunter `AFFECTED_LAYERS: <kommagetrennte Layer-IDs>` an, damit nur die tatsächlich betroffenen Repos nachgebessert werden.\n")
				}

				vWatchdog := providers.NewIdleWatchdog(runCtx, time.Duration(defaultVerifierTimeoutSec)*time.Second, verifierDir)
				var vOut strings.Builder
				vMeta := telemetry.UsageMeta{
					Model:       model,
					Purpose:     "pipeline_verifier",
					AgentName:   "verifier:" + verifierRef,
					TaskSummary: "Verify: " + snap.Ticket,
					JobID:       snap.ID,
				}
				recorded := false
				vCtx, vCancel := context.WithCancel(vWatchdog.Context())
				costCapHit := false
				checkCostCap := func(total float64) {
					if costCapHit {
						return
					}
					if snap.MaxCostUSD > 0 && total >= snap.MaxCostUSD {
						costCapHit = true
					} else if ok, _ := e.guardian.CheckMidRunBudget(providerID); !ok {
						costCapHit = true
					}
					if costCapHit {
						vCancel()
					}
				}
				runErr := prov.Run(vCtx, providers.RunRequest{
					WorkspaceID:   ws.ID,
					WorkspacePath: verifierDir,
					Prompt:        vPrompt.String(),
					AgentName:     "verifier:" + verifierRef,
					Mode:          "verifier",
					Model:         model,
					Effort:        effort,
					ReadOnly:      true,
				}, func(line providers.ParsedLine) {
					vWatchdog.Touch()
					vOut.WriteString(line.Message)
					vOut.WriteByte('\n')
					if line.Usage != nil {
						rec := e.tracker.RecordFromHintWithMeta(ws.ID, providerID, line.Usage, vMeta)
						if rec.TotalTokens > 0 || rec.CostUSD > 0 {
							checkCostCap(e.addRunCost(rt, rec.CostUSD))
							recorded = true
						}
					} else if !isDeferredStepLine(line) {
						if parsedRec, ok := telemetry.ParseUsageLine(ws.ID, providerID, line.Raw); ok {
							telemetry.ApplyMeta(parsedRec, vMeta)
							rec := e.tracker.Record(*parsedRec)
							if rec.TotalTokens > 0 || rec.CostUSD > 0 {
								checkCostCap(e.addRunCost(rt, rec.CostUSD))
								recorded = true
							}
						}
					}
				})
				vCancel()
				vWatchdog.Stop()
				if !recorded && vOut.Len() > 0 {
					rec := e.tracker.Record(telemetry.EstimateFallbackWithMeta(ws.ID, providerID, vPrompt.String(), vOut.String(), vMeta))
					e.addRunCost(rt, rec.CostUSD)
				}

				outStr := strings.TrimSpace(vOut.String())
				report.VerifierOutput = tailText(outStr, 3000)
				verdict := parseVerifierVerdict(outStr)
				if costCapHit {
					verdict = "" // an interrupted review is no verdict
				}
				switch verdict {
				case "CHANGES_REQUESTED":
					report.VerifierVerdict = "CHANGES_REQUESTED"
					report.Verdict = "CHANGES_REQUESTED"
					report.AffectedLayers = parseVerifierAffectedLayers(outStr, snap.Layers)
				case "PASS":
					if runErr == nil {
						report.VerifierVerdict = "PASS"
					}
				}
				if costCapHit {
					verifierNote = "Kostenlimit während Verifier erreicht"
				} else if runErr != nil {
					verifierNote = fmt.Sprintf("Verifier-Lauf fehlgeschlagen: %v", runErr)
				} else {
					verifierNote = "Verifier lieferte kein gültiges VERDICT"
				}
			}
		}
	}

	unverified := snap.EnableVerifier && len(report.CompletedLayers) > 0 && report.VerifierVerdict == ""
	if unverified {
		report.VerifierVerdict = VerifierVerdictUnverified
	}

	report.Summary = fmt.Sprintf(
		"Pipeline %s: %d Ebenen abgeschlossen (%s), %d übersprungen, %d Contract-Änderungen, Diff-Gate: %d kritisch / %d Warnungen — Urteil: %s.",
		snap.ID,
		len(report.CompletedLayers),
		strings.Join(report.CompletedLayers, ", "),
		len(report.SkippedLayers),
		len(report.ContractLayers),
		report.CriticalFindings,
		report.WarningFindings,
		report.Verdict,
	)
	if unverified {
		report.Summary += fmt.Sprintf(" Verifier: UNVERIFIED — %s; Auto-Merge, Auto-PR und Auto-Deploy gesperrt.", verifierNote)
	}
	if reuseVerdict {
		report.Summary += " Verifier: Fix-Loop ohne Diff-Änderung — vorheriges Urteil übernommen."
	}

	e.writeBlackboardArtifact(snap.ID, "synthesis.json", report)
	return report
}

// computeReachableExpectedParents computes the Fan-In parent map for all layers reachable
// from startLayer in the current pipeline run (combining explicit DependsOn and incoming Triggers).
func computeReachableExpectedParents(layerConfigs map[string]config.LayerConfig, startLayer string, plan *OrchestratorPlan) map[string][]string {
	// Precompute reverse DependsOn adjacency so layers linked solely via DependsOn are also reachable.
	reverseDeps := make(map[string][]string)
	addRevDep := func(parent, child string) {
		if parent == child {
			return
		}
		if _, ok := layerConfigs[parent]; !ok {
			return
		}
		if _, ok := layerConfigs[child]; !ok {
			return
		}
		if !slices.Contains(reverseDeps[parent], child) {
			reverseDeps[parent] = append(reverseDeps[parent], child)
		}
	}
	for id, cfg := range layerConfigs {
		for _, dep := range cfg.DependsOn {
			addRevDep(dep, id)
		}
		if plan != nil {
			for _, dep := range plan.Tasks[id].DependsOn {
				addRevDep(dep, id)
			}
		}
	}

	// 1. BFS from startLayer to find all reachable layers (skipping plan-skipped layers).
	reachable := map[string]bool{startLayer: true}
	queue := []string{startLayer}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		cfg, ok := layerConfigs[cur]
		if !ok {
			continue
		}
		neighbors := make([]string, 0, len(cfg.Triggers)+len(reverseDeps[cur]))
		neighbors = append(neighbors, cfg.Triggers...)
		neighbors = append(neighbors, reverseDeps[cur]...)
		for _, next := range neighbors {
			if _, exists := layerConfigs[next]; !exists {
				continue
			}
			if plan != nil && plan.Tasks[next].Skip {
				continue
			}
			if !reachable[next] {
				reachable[next] = true
				queue = append(queue, next)
			}
		}
	}

	// 2. Collect incoming parent edges among reachable nodes (from Triggers + explicit DependsOn).
	parentSets := make(map[string]map[string]bool)
	addParent := func(child, parent string) {
		if child == parent || !reachable[child] || !reachable[parent] {
			return
		}
		if parentSets[child] == nil {
			parentSets[child] = make(map[string]bool)
		}
		parentSets[child][parent] = true
	}

	for id := range reachable {
		cfg := layerConfigs[id]
		for _, trig := range cfg.Triggers {
			addParent(trig, id)
		}
		for _, dep := range cfg.DependsOn {
			addParent(id, dep)
		}
		if plan != nil {
			for _, dep := range plan.Tasks[id].DependsOn {
				addParent(id, dep)
			}
		}
	}

	out := make(map[string][]string, len(parentSets))
	for child, set := range parentSets {
		list := make([]string, 0, len(set))
		for p := range set {
			list = append(list, p)
		}
		sort.Strings(list)
		out[child] = list
	}
	return out
}

// writeBlackboardArtifact atomically stores structured run artifacts under <dataDir>/pipelines/runs/<runId>/.
func (e *Engine) writeBlackboardArtifact(runID, relName string, payload any) {
	if e == nil || e.store == nil || strings.TrimSpace(runID) == "" || strings.TrimSpace(relName) == "" {
		return
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return
	}
	if config.IsProtectedPath(relName) {
		return
	}
	full := filepath.Join(e.store.DataDir(), "pipelines", "runs", sanitizeFileToken(runID), filepath.FromSlash(relName))
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		return
	}
	tmp := full + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, full)
}

// resolveCommonParentDir computes a shared non-root, non-protected parent directory across
// all concrete (non-orchestrator) layers in a workspace (e.g. /path/to/workspace for
// /path/to/workspace/{backend,frontend,worker,ui-lib}).
func resolveCommonParentDir(ws config.Workspace) string {
	var dirs []string
	for _, l := range ws.Layers {
		if config.IsOrchestratorRole(l.Role) {
			continue
		}
		d := resolveLayerDir(ws.Path, l.Path)
		if d == "" {
			continue
		}
		if abs, err := filepath.Abs(d); err == nil {
			d = filepath.Clean(abs)
		}
		dirs = append(dirs, d)
	}
	if len(dirs) < 2 {
		return ""
	}
	parent := filepath.Dir(dirs[0])
	for _, d := range dirs[1:] {
		for parent != "" && parent != filepath.Dir(parent) {
			if d == parent || strings.HasPrefix(d, parent+string(filepath.Separator)) {
				break
			}
			parent = filepath.Dir(parent)
		}
	}
	parent = filepath.Clean(parent)
	// Reject filesystem root, empty, or protected system directories.
	if parent == "" || parent == "." || parent == string(filepath.Separator) || parent == filepath.Dir(parent) || config.IsProtectedPath(parent) {
		return ""
	}
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return ""
	}
	return parent
}

// resolveLayerExecDir resolves the execution directory for a layer, automatically using the
// common parent directory of sibling repositories for an orchestrator hub whose path is unset/relative ".".
func resolveLayerExecDir(ws config.Workspace, l config.LayerConfig) string {
	trimmed := strings.TrimSpace(l.Path)
	if config.IsOrchestratorRole(l.Role) && (trimmed == "" || trimmed == ".") {
		if common := resolveCommonParentDir(ws); common != "" {
			return common
		}
	}
	return resolveLayerDir(ws.Path, l.Path)
}

// findOrchestratorHubLayer returns the first configured orchestrator/hub layer in ws, if any.
func findOrchestratorHubLayer(ws config.Workspace) (config.LayerConfig, bool) {
	for _, l := range ws.Layers {
		if config.IsOrchestratorRole(l.Role) {
			return l, true
		}
	}
	return config.LayerConfig{}, false
}

// buildSpokeIsolationNotice generates an explicit Hub-and-Spoke isolation instruction for spoke layers
// whenever an orchestrator hub layer is configured in the workspace.
func buildSpokeIsolationNotice(ws config.Workspace, layerCfg config.LayerConfig) string {
	if config.IsOrchestratorRole(layerCfg.Role) {
		return ""
	}
	hub, hasHub := findOrchestratorHubLayer(ws)
	if !hasHub {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("## Hub-and-Spoke Isolationsregel (strikt verbindlich)\n")
	fmt.Fprintf(&sb, "- Dieser Workspace wird zentral über den Steuerer `%s` (%s) koordiniert.\n", hub.ID, hub.Name)
	sb.WriteString("- Du darfst ausschließlich in deinem eigenen Repository/Worktree arbeiten und NIEMALS direkt auf fremde Repos zugreifen oder diese ändern.\n")
	if len(layerCfg.CanRequest) > 0 {
		fmt.Fprintf(&sb, "- Erlaubte direkte Ziel-Ebenen für `STATUS: NEEDS_UPSTREAM` (canRequest): `%s`.\n", strings.Join(layerCfg.CanRequest, "`, `"))
		if slices.Contains(layerCfg.CanRequest, hub.ID) {
			if len(layerCfg.CanRequest) > 1 {
				var directRepos []string
				for _, target := range layerCfg.CanRequest {
					if target != hub.ID {
						directRepos = append(directRepos, target)
					}
				}
				fmt.Fprintf(&sb, "- Direkte Repo-Kommunikation ist AUSSCHLIESSLICH erlaubt zu: `%s`. Jede andere Cross-Repo-Abstimmung (z. B. API-Änderungen oder Rückfragen an andere Repos) MUSS über `TARGET_LAYER: %s` laufen.\n", strings.Join(directRepos, "`, `"), hub.ID)
			} else {
				fmt.Fprintf(&sb, "- Direkte Kommunikation mit anderen Repos ist VERBOTEN. Melde jeden Cross-Repo-Bedarf (API-Änderungen, Vertragsklärung, Protokoll-Updates) ausschließlich per `STATUS: NEEDS_UPSTREAM` mit `TARGET_LAYER: %s`.\n", hub.ID)
			}
		}
	} else {
		fmt.Fprintf(&sb, "- Direkte Kommunikation mit anderen Repos ist VERBOTEN. Wenn du Cross-Repo-Klärung brauchst, melde `STATUS: BLOCKED` oder dokumentiere es in `SUMMARY` für `%s`.\n", hub.ID)
	}
	return strings.TrimSpace(sb.String())
}

// buildSteuererHubPromptContext builds the rich Multi-Project + API Connections + Spoke Topology
// context block injected into an orchestrator/steuerer Hub session.
func buildSteuererHubPromptContext(ws config.Workspace, hubCfg config.LayerConfig, run *PipelineRun, isMediation bool) string {
	var sb strings.Builder
	sb.WriteString("[Zenit Ops Steuerer-Hub — Multi-Repo Orchestrierungs-Kontext]\n")
	sb.WriteString("STRIKTE HUB-AND-SPOKE ARCHITEKTUR:\n")
	sb.WriteString("- Du bist der zentrale Steuerer (READ-ONLY) über alle angebundenen Repositories.\n")
	sb.WriteString("- Verändere, erstelle oder lösche selbst KEINE Quellcode-Dateien — delegiere sämtliche Code-Änderungen gezielt an die zuständigen Spoke-Repos.\n")
	sb.WriteString("- Die Spoke-Repos sind voneinander isoliert und kommunizieren nur gemäß ihren `canRequest`-Regeln (über dich bzw. explizite Ausnahmen wie frontend ↔ ui-lib).\n\n")

	sb.WriteString("## Angebundene Spoke-Repositories\n")
	var dispatchableIDs []string
	for _, l := range ws.Layers {
		if l.ID == hubCfg.ID {
			continue
		}
		if slices.Contains(hubCfg.Triggers, l.ID) || slices.Contains(hubCfg.CanRequest, l.ID) {
			dispatchableIDs = append(dispatchableIDs, l.ID)
		}
		resolved := resolveLayerExecDir(ws, l)
		fmt.Fprintf(&sb, "- `%s` (%s, Rolle: %s)\n", l.ID, l.Name, l.Role)
		if resolved != "" {
			fmt.Fprintf(&sb, "  - Pfad: `%s`\n", resolved)
		}
		if len(l.CanRequest) > 0 {
			fmt.Fprintf(&sb, "  - Darf direkt anfragen (canRequest): `%s`\n", strings.Join(l.CanRequest, "`, `"))
		} else {
			sb.WriteString("  - Darf direkt anfragen (canRequest): keine (voll isoliert)\n")
		}
		if l.RequireApproval {
			sb.WriteString("  - Schutz: erfordert explizite Nutzer-Freigabe vor Start (`requireApproval: true`)\n")
		}
		if run != nil && run.Plan != nil {
			if task, ok := run.Plan.Tasks[l.ID]; ok {
				if len(task.FocusFiles) > 0 {
					fmt.Fprintf(&sb, "  - CodeGraph Fokus-Dateien: %s\n", strings.Join(task.FocusFiles, ", "))
				}
				if len(task.AffectedRoutes) > 0 {
					fmt.Fprintf(&sb, "  - Betroffene Routen: %s\n", strings.Join(task.AffectedRoutes, ", "))
				}
				if len(task.AffectedTests) > 0 {
					fmt.Fprintf(&sb, "  - Relevante Tests: %s\n", strings.Join(task.AffectedTests, ", "))
				}
			}
		}
		if run != nil {
			if le := run.Layers[l.ID]; le != nil && le.Status != StateIdle {
				fmt.Fprintf(&sb, "  - Aktueller Laufstatus: `%s`", le.Status)
				if strings.TrimSpace(le.Summary) != "" {
					fmt.Fprintf(&sb, " — %s", truncateText(strings.TrimSpace(le.Summary), 320))
				}
				sb.WriteByte('\n')
				if strings.TrimSpace(le.ContractSnippet) != "" {
					fmt.Fprintf(&sb, "  - Contract-Auszug:\n%s\n", truncateText(strings.TrimSpace(le.ContractSnippet), 600))
				}
			}
		}
	}

	// Inject compact Federated Multi-Project Graph & API Connections summary (fast cached lookup).
	if fed, err := codegraph.BuildFederatedGraph(ws, nil); err == nil && fed != nil {
		if len(fed.ProjectMatrix) > 0 {
			sb.WriteString("\n## Multi-Projekt-Abhängigkeitsmatrix (CodeGraph)\n")
			limit := len(fed.ProjectMatrix)
			if limit > 12 {
				limit = 12
			}
			for i := 0; i < limit; i++ {
				pm := fed.ProjectMatrix[i]
				fmt.Fprintf(&sb, "- `%s` → `%s`: %d Links (API: %d, Pakete: %d, Contracts: %d)\n",
					pm.FromLayer, pm.ToLayer, pm.TotalLinks, pm.APILinkCount, pm.ImportLinkCount, pm.ContractCount)
			}
		}
		if fed.APIConnections != nil && fed.APIConnections.Summary.TotalEndpoints > 0 {
			s := fed.APIConnections.Summary
			sb.WriteString("\n## Cross-Repo API-Verbindungen\n")
			fmt.Fprintf(&sb, "- Endpunkte gesamt: %d (Matched: %d, Method-Mismatch: %d, Broken Calls: %d, Unused: %d, Cross-Repo: %d, Coverage: %d%%, Grade: %s)\n",
				s.TotalEndpoints, s.MatchedCount, s.MethodMismatchCount, s.BrokenCallCount, s.UnusedRouteCount, s.CrossRepoConnections, s.CoveragePercent, s.HealthGrade)

			// Prioritize mismatched/broken/ticket-relevant endpoints (bounded to keep prompt compact).
			ticketLower := ""
			if run != nil {
				ticketLower = strings.ToLower(run.Ticket)
			}
			shown := 0
			for _, ep := range fed.APIConnections.Endpoints {
				if shown >= 15 {
					break
				}
				epGroup := strings.ToLower(strings.TrimSpace(ep.Group))
				epPath := strings.ToLower(strings.TrimSpace(ep.Path))
				relevant := ep.Status != "matched" ||
					(ticketLower != "" && ((epGroup != "" && strings.Contains(ticketLower, epGroup)) || (epPath != "" && strings.Contains(ticketLower, epPath))))
				if !relevant && len(fed.APIConnections.Endpoints) > 15 {
					continue
				}
				var callerLayers []string
				seenCaller := make(map[string]bool)
				for _, c := range ep.FrontendCallers {
					cl := strings.TrimSpace(c.Layer)
					if cl == "" {
						cl = "client"
					}
					if !seenCaller[cl] {
						seenCaller[cl] = true
						callerLayers = append(callerLayers, cl)
					}
				}
				callersStr := "keine"
				if len(callerLayers) > 0 {
					callersStr = strings.Join(callerLayers, ", ")
				}
				fmt.Fprintf(&sb, "  - [%s] `%s %s` (Backend: `%s`, Callers: %s)\n",
					ep.Status, ep.Method, ep.Path, ep.BackendLayer, callersStr)
				shown++
			}
		}
	}

	// Cap only the context section so the mandatory Steuerer instructions and JSON schema are NEVER truncated.
	contextBlock := truncateText(strings.TrimSpace(sb.String()), 6800)

	var instr strings.Builder
	instr.WriteString(contextBlock)
	instr.WriteString("\n\n## Steuerer-Handlungsanweisung\n")
	if isMediation {
		instr.WriteString("Du wurdest während eines laufenden Runs zur Cross-Repo-Vermittlung geweckt (siehe Upstream-Anforderung / Ergebnis unten).\n")
		instr.WriteString("- Wenn ein anderes Spoke-Repo eine Änderung oder Prüfung durchführen muss, delegiere strikt über:\n")
		instr.WriteString("  STATUS: NEEDS_UPSTREAM\n  TARGET_LAYER: <erlaubte Spoke-ID>\n  REQUEST: <präziser, konkreter Auftrag für dieses Repo>\n")
		instr.WriteString("- Wenn du die Anfrage direkt aus Read-Only-Inspektion / bereits vorliegenden Ergebnissen beantworten kannst, schließe mit `STATUS: DONE` und einer klaren `SUMMARY:` für den anfragenden Spoke ab.\n")
	} else {
		instr.WriteString("Analysiere das Ticket READ-ONLY über die relevanten Repositories und erstelle einen präzisen JSON-Verteilungsplan für die Spoke-Repos.\n")
		instr.WriteString("- SPEED-REGEL (Planungsphase): Bleibe strikt schnell — führe KEINE kompletten Test-Suiten aus (`dotnet test`, `go test ./...`, `ng test`, `npm test`). Nutze stattdessen CodeGraph + gezielte Quelltext-Stichproben und liefere den strukturierten JSON-Delegationsplan (mit `tasks`-Map und `\"skip\": true` für unbetroffene Repos) zügig, da die Spoke-Worker und Verifier die Tests selbst ausführen.\n")
		instr.WriteString("- Markiere Repos, die für dieses Ticket NICHT benötigt werden, explizit mit `\"skip\": true` und einem kurzen `\"skipReason\"`.\n")
		instr.WriteString("- Alle nicht übersprungenen Repos ohne `dependsOn` starten nach deinem `STATUS: DONE` automatisch PARALLEL in eigenen isolierten Worktrees.\n")
		instr.WriteString("- Gib GENAU EINEN JSON-Block vor deinem `STATUS: DONE` Block aus:\n")
		instr.WriteString("```json\n{\n  \"rationale\": \"Kurze Begründung deiner Aufgabenverteilung\",\n  \"tasks\": {\n")
		if len(dispatchableIDs) == 0 {
			instr.WriteString("    \"<layerId>\": {\n      \"subtaskPrompt\": \"Präziser Arbeitsauftrag für dieses Repo\",\n      \"acceptanceCriteria\": [\"Kriterium 1\"],\n      \"dependsOn\": [],\n      \"skip\": false,\n      \"skipReason\": \"\"\n    }\n")
		} else {
			for idx, id := range dispatchableIDs {
				comma := ","
				if idx == len(dispatchableIDs)-1 {
					comma = ""
				}
				fmt.Fprintf(&instr, "    %q: {\n      \"subtaskPrompt\": \"Präziser Arbeitsauftrag für %s (leer lassen wenn skip=true)\",\n      \"acceptanceCriteria\": [\"Kriterium 1\"],\n      \"dependsOn\": [],\n      \"skip\": false,\n      \"skipReason\": \"\"\n    }%s\n", id, id, comma)
			}
		}
		instr.WriteString("  }\n}\n```\n")
		instr.WriteString("Beende deine Antwort danach zwingend mit `STATUS: DONE` und `SUMMARY: <kurze Übersicht der verteilten Aufgaben>`.\n")
	}

	return strings.TrimSpace(instr.String())
}

// VerifierVerdictUnverified marks an enabled verifier that errored or gave no verdict; it blocks auto actions.
const VerifierVerdictUnverified = "UNVERIFIED"

// parseVerifierVerdict extracts PASS or CHANGES_REQUESTED while avoiding false positives
// on negated prose like "No CHANGES_REQUESTED"; it returns "" when no verdict is present.
func parseVerifierVerdict(out string) string {
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return ""
	}
	for _, rawLine := range strings.Split(trimmed, "\n") {
		line := strings.ToUpper(strings.TrimSpace(strings.TrimLeft(rawLine, "#*-`> ")))
		if strings.HasPrefix(line, "VERDICT:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "VERDICT:"))
			if strings.HasPrefix(val, "CHANGES_REQUESTED") || strings.HasPrefix(val, "FAIL") {
				return "CHANGES_REQUESTED"
			}
			if strings.HasPrefix(val, "PASS") || strings.HasPrefix(val, "OK") || strings.HasPrefix(val, "APPROVED") {
				return "PASS"
			}
		}
		if strings.HasPrefix(line, "STATUS:") {
			val := strings.TrimSpace(strings.TrimPrefix(line, "STATUS:"))
			if strings.HasPrefix(val, "FAILED") || strings.HasPrefix(val, "CHANGES_REQUESTED") {
				return "CHANGES_REQUESTED"
			}
		}
	}
	upper := strings.ToUpper(trimmed)
	if strings.Contains(upper, "VERDICT: CHANGES_REQUESTED") || strings.Contains(upper, "VERDICT: FAIL") || strings.Contains(upper, "STATUS: FAILED") {
		return "CHANGES_REQUESTED"
	}
	if strings.Contains(upper, "VERDICT: PASS") {
		return "PASS"
	}
	if strings.Contains(upper, "CHANGES_REQUESTED") && !strings.Contains(upper, "NO CHANGES_REQUESTED") && !strings.Contains(upper, "KEINE CHANGES_REQUESTED") {
		return "CHANGES_REQUESTED"
	}
	return ""
}

// parseVerifierAffectedLayers extracts valid layer IDs listed after AFFECTED_LAYERS: in verifier output.
func parseVerifierAffectedLayers(out string, layers map[string]*LayerExecution) []string {
	if strings.TrimSpace(out) == "" || len(layers) == 0 {
		return nil
	}
	// Map case-insensitive layer IDs and names back to canonical layer IDs.
	lookup := make(map[string]string, len(layers)*2)
	for id, le := range layers {
		lookup[strings.ToLower(strings.TrimSpace(id))] = id
		if le != nil && strings.TrimSpace(le.LayerName) != "" {
			lookup[strings.ToLower(strings.TrimSpace(le.LayerName))] = id
		}
	}

	var matched []string
	seen := make(map[string]bool)
	for _, rawLine := range strings.Split(out, "\n") {
		clean := strings.TrimSpace(strings.TrimLeft(rawLine, "#*-`> "))
		upper := strings.ToUpper(clean)
		if !strings.HasPrefix(upper, "AFFECTED_LAYERS:") {
			continue
		}
		val := strings.TrimSpace(clean[len("AFFECTED_LAYERS:"):])
		trimTok := func(s string) string {
			return strings.ToLower(strings.Trim(strings.TrimSpace(s), "`\"'[]()"))
		}
		for _, part := range strings.FieldsFunc(val, func(r rune) bool {
			return r == ',' || r == ';' || r == '|'
		}) {
			if canonical, ok := lookup[trimTok(part)]; ok && !seen[canonical] {
				seen[canonical] = true
				matched = append(matched, canonical)
				continue
			}
			// Fallback: handle whitespace-separated layer IDs without commas
			for _, tok := range strings.Fields(part) {
				if canonical, ok := lookup[trimTok(tok)]; ok && !seen[canonical] {
					seen[canonical] = true
					matched = append(matched, canonical)
				}
			}
		}
	}
	return matched
}
