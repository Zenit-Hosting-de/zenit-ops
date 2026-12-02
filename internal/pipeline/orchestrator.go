package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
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
)

// BuildGraphPrePlan builds a deterministic Zero-LLM execution plan across all configured
// workspace layers using codegraph.PlanTaskFromGraph (affected files, routes, tests, risk).
func BuildGraphPrePlan(ws config.Workspace, ticket string) *OrchestratorPlan {
	plan := &OrchestratorPlan{
		Mode:           "zero-llm",
		SelectedLayers: make([]string, 0, len(ws.Layers)),
		RiskLevel:      "low",
		Tasks:          make(map[string]PlannedLayerTask, len(ws.Layers)),
		GeneratedAt:    time.Now().UTC(),
	}

	maxRisk := 0
	var summaryParts []string

	for _, l := range ws.Layers {
		plan.SelectedLayers = append(plan.SelectedLayers, l.ID)
		layerDir := resolveLayerDir(ws.Path, l.Path)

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

		if layerDir != "" && !config.IsProtectedPath(layerDir) {
			if info, err := os.Stat(layerDir); err == nil && info.IsDir() {
				if g, err := codegraph.LoadOrBuild(layerDir); err == nil && g != nil && len(g.Nodes) > 0 {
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
					if gp.RiskScore > maxRisk {
						maxRisk = gp.RiskScore
						plan.RiskLevel = gp.RiskLevel
					}
					if len(task.FocusFiles) > 0 {
						summaryParts = append(summaryParts, fmt.Sprintf("%s (%d Fokus-Dateien, Risiko %s)", l.Name, len(task.FocusFiles), gp.RiskLevel))
					}
				}
			}
		}

		plan.Tasks[l.ID] = task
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

	if allowed, _ := e.guardian.AllowRun(providerID); !allowed {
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
			e.addRunCost(rt, rec.CostUSD)
			recordedUsage = true
		} else if parsedRec, ok := telemetry.ParseUsageLine(ws.ID, providerID, line.Raw); ok {
			telemetry.ApplyMeta(parsedRec, usageMeta)
			rec := e.tracker.Record(*parsedRec)
			e.addRunCost(rt, rec.CostUSD)
			recordedUsage = true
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
	if g, err := codegraph.LoadOrBuild(execDir); err == nil && g != nil && len(g.Nodes) > 0 {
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
	diffBudgetRemaining := 16000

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

		if le.Status == StateDone && snap.EnableVerifier {
			targetDir := strings.TrimSpace(le.WorkDir)
			if targetDir == "" {
				targetDir = strings.TrimSpace(le.RepoPath)
			}
			fmt.Fprintf(&layerDiffBlocks, "### Ebene: %s (`%s`)\n", le.LayerName, le.LayerID)
			if targetDir != "" {
				fmt.Fprintf(&layerDiffBlocks, "- Arbeitsverzeichnis / Worktree: `%s` (usingWorktree: %v)\n", targetDir, le.UsingWorktree)
			}
			if le.Branch != "" {
				if le.BaseBranch != "" {
					fmt.Fprintf(&layerDiffBlocks, "- Branch: `%s` (Basis: `%s`)\n", le.Branch, le.BaseBranch)
				} else {
					fmt.Fprintf(&layerDiffBlocks, "- Branch: `%s`\n", le.Branch)
				}
			}
			if targetDir != "" {
				inspectCtx, cancel := context.WithTimeout(runCtx, 8*time.Second)
				rd := gitops.InspectReviewDiff(inspectCtx, targetDir, le.BaseBranch)
				cancel()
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
					fmt.Fprintf(&layerDiffBlocks, "- Diff-Stat:\n```\n%s\n```\n", truncateText(rd.DiffStat, 1200))
				}
				if strings.TrimSpace(rd.Diff) != "" && diffBudgetRemaining > 400 {
					limit := 6000
					if diffBudgetRemaining < limit {
						limit = diffBudgetRemaining
					}
					excerpt := truncateText(rd.Diff, limit)
					diffBudgetRemaining -= len([]rune(excerpt))
					fmt.Fprintf(&layerDiffBlocks, "- Git-Diff (baseBranch...HEAD + Working Tree):\n```diff\n%s\n```\n", excerpt)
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

	// Optional Read-Only Verifier Subagent pass
	withinBudget := snap.MaxCostUSD <= 0 || currentCost < snap.MaxCostUSD
	if snap.EnableVerifier && runCtx.Err() == nil && len(report.CompletedLayers) > 0 && withinBudget {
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
			if allowed, _ := e.guardian.AllowRun(providerID); allowed {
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
				vPrompt.WriteString("\nPrüfe die Änderungen strikt im Read-Only-Modus und beginne dein Urteil mit `VERDICT: PASS` oder `VERDICT: CHANGES_REQUESTED`.\n")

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
				_ = prov.Run(vWatchdog.Context(), providers.RunRequest{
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
						e.addRunCost(rt, rec.CostUSD)
						recorded = true
					} else if parsedRec, ok := telemetry.ParseUsageLine(ws.ID, providerID, line.Raw); ok {
						telemetry.ApplyMeta(parsedRec, vMeta)
						rec := e.tracker.Record(*parsedRec)
						e.addRunCost(rt, rec.CostUSD)
						recorded = true
					}
				})
				vWatchdog.Stop()
				if !recorded && vOut.Len() > 0 {
					rec := e.tracker.Record(telemetry.EstimateFallbackWithMeta(ws.ID, providerID, vPrompt.String(), vOut.String(), vMeta))
					e.addRunCost(rt, rec.CostUSD)
				}

				outStr := strings.TrimSpace(vOut.String())
				report.VerifierOutput = truncateText(outStr, 3000)
				upperOut := strings.ToUpper(outStr)
				switch {
				case strings.Contains(upperOut, "CHANGES_REQUESTED") || strings.Contains(upperOut, "VERDICT: FAIL") || strings.Contains(upperOut, "STATUS: FAILED"):
					report.VerifierVerdict = "CHANGES_REQUESTED"
					report.Verdict = "CHANGES_REQUESTED"
				case outStr != "":
					report.VerifierVerdict = "PASS"
				}
			}
		}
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
		if !containsStr(reverseDeps[parent], child) {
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
