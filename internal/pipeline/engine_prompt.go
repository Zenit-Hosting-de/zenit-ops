package pipeline

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

// buildMultiRepoSiblingContextLocked renders a compact overview of sibling repositories
// participating in the current multi-repo pipeline run so each Spoke agent understands
// what other repos exist, which are active/completed/skipped, and which branches they use.
func buildMultiRepoSiblingContextLocked(rt *runRuntime, selfLayerID string) string {
	if rt == nil || rt.run == nil || len(rt.run.LayerOrder) <= 1 {
		return ""
	}
	var sb strings.Builder
	count := 0
	for _, id := range rt.run.LayerOrder {
		if id == selfLayerID {
			continue
		}
		le := rt.run.Layers[id]
		if le == nil {
			continue
		}
		if count == 0 {
			sb.WriteString("## Multi-Repo Kontext (weitere Ebenen in diesem Pipeline-Run)\n")
		}
		count++
		role := strings.TrimSpace(le.Role)
		if role == "" {
			role = "repo"
		}
		fmt.Fprintf(&sb, "- `%s` (%s, Rolle: %s, Status: `%s`", le.LayerID, le.LayerName, role, le.Status)
		if strings.TrimSpace(le.Branch) != "" {
			fmt.Fprintf(&sb, ", Branch: `%s`", le.Branch)
		}
		sb.WriteString(")")
		if le.Status == StateDone && strings.TrimSpace(le.Summary) != "" {
			fmt.Fprintf(&sb, " — %s", truncateText(strings.TrimSpace(le.Summary), 160))
		} else if le.Status == StateSkipped && rt.run.Plan != nil {
			if task, ok := rt.run.Plan.Tasks[id]; ok && strings.TrimSpace(task.SkipReason) != "" {
				fmt.Fprintf(&sb, " — übersprungen: %s", truncateText(strings.TrimSpace(task.SkipReason), 120))
			}
		}
		sb.WriteByte('\n')
	}
	if count == 0 {
		return ""
	}
	return truncateText(strings.TrimSpace(sb.String()), 1400)
}

func buildEphemeralPrompt(
	layer config.LayerConfig,
	ticket string,
	policy config.PolicyConfig,
	personaBlock, memoryBlock, sshBlock string,
	plannedTask *PlannedLayerTask,
	ctx layerInputContext,
) string {
	var sb strings.Builder
	sb.WriteString("[Zenit Ops Multi-Layer Ephemeral Session]\n")
	sb.WriteString(config.RenderPolicyPromptBlock(policy))
	sb.WriteString("\n")
	if strings.TrimSpace(personaBlock) != "" {
		sb.WriteString(personaBlock)
		sb.WriteString("\n\n")
	}
	if strings.TrimSpace(memoryBlock) != "" {
		sb.WriteString(memoryBlock)
		sb.WriteString("\n")
	}
	if strings.TrimSpace(sshBlock) != "" {
		sb.WriteString(sshBlock)
		sb.WriteString("\n")
	}
	fmt.Fprintf(&sb, "## Ebene: %s (%s)", layer.Name, layer.ID)
	if layer.Role != "" {
		fmt.Fprintf(&sb, " [Rolle: %s]", layer.Role)
	}
	sb.WriteString("\n")
	if strings.TrimSpace(layer.RolePrompt) != "" {
		fmt.Fprintf(&sb, "## Rollen-Anweisungen für diesen Agenten\n%s\n\n", strings.TrimSpace(layer.RolePrompt))
	}
	if layer.MaxTokens > 0 {
		fmt.Fprintf(&sb, "## Token-Budget\nHalte deinen gesamten Token-Verbrauch auf dieser Ebene strikt innerhalb des Budgets von maximal %d Tokens. Arbeite fokussiert, vermeide unnötiges Einlesen großer Dateien und fasse Ausgaben prägnant zusammen.\n\n", layer.MaxTokens)
	}
	fmt.Fprintf(&sb, "## Ticket\n%s\n\n", ticket)

	if plannedTask != nil {
		if strings.TrimSpace(plannedTask.SubtaskPrompt) != "" {
			fmt.Fprintf(&sb, "## Fokussierter Teilauftrag (Organisator-Plan)\n%s\n\n", strings.TrimSpace(plannedTask.SubtaskPrompt))
		}
		if len(plannedTask.AcceptanceCriteria) > 0 {
			sb.WriteString("## Akzeptanzkriterien\n")
			for _, ac := range plannedTask.AcceptanceCriteria {
				fmt.Fprintf(&sb, "- %s\n", ac)
			}
			sb.WriteString("\n")
		}
		if len(plannedTask.FocusFiles) > 0 {
			fmt.Fprintf(&sb, "## Empfohlene Fokus-Dateien (CodeGraph)\n%s\n\n", strings.Join(plannedTask.FocusFiles, ", "))
		}
	}

	if ctx.UpstreamRequest != "" {
		fmt.Fprintf(&sb, "## Konkrete Upstream-Anforderung (von %s)\n%s\n\n", ctx.FromLayer, ctx.UpstreamRequest)
	}
	if len(ctx.Artifacts) > 1 {
		sb.WriteString("## Ergebnisse & Contracts aller vorgelagerten Ebenen (Fan-In)\n")
		for _, art := range ctx.Artifacts {
			fmt.Fprintf(&sb, "### Upstream: %s\n", art.FromLayer)
			if art.Summary != "" {
				fmt.Fprintf(&sb, "- Zusammenfassung: %s\n", art.Summary)
			}
			if art.ContractSummary != "" {
				fmt.Fprintf(&sb, "- Contract-Diff:\n%s\n", truncateText(art.ContractSummary, 2500))
			}
			sb.WriteString("\n")
		}
	} else {
		if ctx.UpstreamResult != "" {
			fmt.Fprintf(&sb, "## Ergebnis der vorherigen Ebene (%s)\n%s\n\n", ctx.FromLayer, truncateText(ctx.UpstreamResult, 2500))
		}
		if ctx.ContractSummary != "" {
			fmt.Fprintf(&sb, "## Contract-Auszug (kompakt, kein fremder Quellcode)\n%s\n\n", truncateText(ctx.ContractSummary, 3500))
		}
	}
	if ctx.WorktreeResumeSummary != "" || ctx.PriorErrorReason != "" || ctx.ContinuationNote != "" {
		sb.WriteString("## Fortsetzung eines bestehenden Laufs (Worktree-Stand beibehalten)\n")
		sb.WriteString("Du setzt einen bereits laufenden Pipeline-Run im bestehenden Worktree fort. Beginne NICHT von vorne und stelle bereits beantwortete Fragen NICHT erneut — prüfe zuerst den vorhandenen Stand und arbeite nahtlos weiter.\n")
		if ctx.PriorErrorReason != "" && ctx.RetryErrorLog == "" {
			fmt.Fprintf(&sb, "- Grund der vorherigen Unterbrechung: %s\n", truncateText(ctx.PriorErrorReason, 800))
		}
		if ctx.ContinuationNote != "" {
			fmt.Fprintf(&sb, "- Aktueller Fortsetzungshinweis des Nutzers: %s\n", ctx.ContinuationNote)
		}
		if ctx.WorktreeResumeSummary != "" {
			fmt.Fprintf(&sb, "\n### Aktueller Stand im wiederverwendeten Worktree\n%s\n", ctx.WorktreeResumeSummary)
		}
		sb.WriteString("\n")
	}
	if len(ctx.PriorAnswers) > 0 {
		contTrimmed := strings.TrimSpace(ctx.ContinuationNote)
		var renderedAnswers strings.Builder
		ansIdx := 0
		for _, qa := range ctx.PriorAnswers {
			q := strings.TrimSpace(qa.Question)
			a := strings.TrimSpace(qa.Answer)
			if a == "" {
				continue
			}
			// Avoid duplicating ContinuationNote when RetryWithOptions recorded it in both fields.
			if contTrimmed != "" && a == contTrimmed {
				continue
			}
			ansIdx++
			if q != "" {
				fmt.Fprintf(&renderedAnswers, "%d. [%s] Frage: %s\n   Antwort: %s\n", ansIdx, qa.LayerID, truncateText(q, 400), truncateText(a, 1200))
			} else {
				fmt.Fprintf(&renderedAnswers, "%d. [%s] Antwort: %s\n", ansIdx, qa.LayerID, truncateText(a, 1200))
			}
		}
		if ansIdx > 0 {
			sb.WriteString("## Bisherige Nutzer-Antworten in diesem Lauf (bereits geklärt — NICHT erneut fragen!)\n")
			sb.WriteString(renderedAnswers.String())
			sb.WriteString("\n")
		}
	} else if ctx.HumanAnswer != "" {
		fmt.Fprintf(&sb, "## Antwort des Nutzers auf deine Rückfrage\n%s\n\n", ctx.HumanAnswer)
	}
	if ctx.RetryErrorLog != "" {
		fmt.Fprintf(&sb, "## Fehler-Log aus vorherigem postHook (bitte gezielt beheben)\n```\n%s\n```\n\n", truncateText(ctx.RetryErrorLog, 3000))
	}
	if len(layer.CanRequest) > 0 {
		fmt.Fprintf(&sb, "Erlaubte Upstream-Anforderungen (canRequest): %s\n\n", strings.Join(layer.CanRequest, ", "))
	}

	fmt.Fprintf(&sb, "## Strukturierter Abschluss (Pflicht)\n")
	fmt.Fprintf(&sb, "Schreibe am Ende deiner Arbeit `%s` (oder gib am Ende exakt einen der folgenden Blöcke aus):\n", filepath.ToSlash(filepath.Join("state", "done_"+sanitizeFileToken(layer.ID)+".md")))
	sb.WriteString("- Erfolg:\n  STATUS: DONE\n  SUMMARY: <kurze Diff-Zusammenfassung>\n")
	sb.WriteString("- Upstream benötigt:\n  STATUS: NEEDS_UPSTREAM\n  TARGET_LAYER: <erlaubte Layer-ID>\n  REQUEST: <konkrete Anforderung>\n")
	sb.WriteString("- Review nötig:\n  STATUS: NEEDS_REVIEW\n  REASON: <was geprüft werden muss>\n")
	sb.WriteString("- Blockiert:\n  STATUS: BLOCKED\n  REASON: <klare Rückfrage an den Nutzer>\n")
	sb.WriteString("- Fehlgeschlagen:\n  STATUS: FAILED\n  REASON: <klare Fehlerursache>\n")
	return sb.String()
}

func buildWorktreeResumeSnapshot(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	var sb strings.Builder
	st := gitops.Status(ctx, dir)
	if st.IsGitRepo {
		if st.Branch != "" {
			fmt.Fprintf(&sb, "- Branch: `%s` (Pfad: `%s`)\n", st.Branch, dir)
		}
		if len(st.ChangedFiles) > 0 {
			limit := len(st.ChangedFiles)
			if limit > 25 {
				limit = 25
			}
			sb.WriteString("- Bereits geänderte/untracked Dateien im Worktree:\n")
			for i := 0; i < limit; i++ {
				ch := st.ChangedFiles[i]
				fmt.Fprintf(&sb, "  - [%s] %s\n", ch.Status, ch.Path)
			}
			if len(st.ChangedFiles) > limit {
				fmt.Fprintf(&sb, "  - ... (+%d weitere Dateien)\n", len(st.ChangedFiles)-limit)
			}
		} else {
			sb.WriteString("- Working Tree aktuell sauber (noch keine uncommitteten Änderungen).\n")
		}
		logCmd := gitCmd(ctx, dir, "log", "-n", "5", "--oneline")
		if out, err := logCmd.Output(); err == nil {
			lines := strings.TrimSpace(string(out))
			if lines != "" {
				fmt.Fprintf(&sb, "- Letzte Commits im Worktree:\n```\n%s\n```\n", truncateText(lines, 1000))
			}
		}
	}
	return strings.TrimSpace(sb.String())
}

func snapshotPipelineDirtyFiles(dir string) map[string]string {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	st := gitops.Status(ctx, dir)
	if !st.IsGitRepo {
		return nil
	}
	out := make(map[string]string, len(st.ChangedFiles))
	for _, ch := range st.ChangedFiles {
		out[ch.Path] = ch.Status
	}
	return out
}

func isEphemeralReadOnlyPath(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return true
	}
	p := strings.ToLower(filepath.ToSlash(filepath.Clean(trimmed)))
	p = strings.TrimPrefix(p, "./")
	if p == "" || p == "." {
		return true
	}
	base := filepath.Base(p)
	switch base {
	case "handoff.md", "contracts.md", ".ds_store", "thumbs.db":
		return true
	}
	for _, ext := range []string{".log", ".tmp", ".jsonl", ".pid", ".bak"} {
		if strings.HasSuffix(base, ext) {
			return true
		}
	}
	for _, prefix := range []string{
		".zenit-graph/", ".angular/", ".cache/",
		"state/", "logs/", "coverage/", "testresults/",
	} {
		if strings.HasPrefix(p, prefix) || strings.Contains(p, "/"+prefix) {
			return true
		}
	}
	return false
}

func diffPipelineDirtySnapshots(before, after map[string]string) []string {
	var changed []string
	for p, st := range after {
		if isEphemeralReadOnlyPath(p) {
			continue
		}
		if prev, ok := before[p]; !ok || prev != st {
			changed = append(changed, p)
		}
	}
	sort.Strings(changed)
	return changed
}

// revertReadOnlyViolations cleanly reverts unexpected file modifications created during
// a read-only phase so the repo stays clean without failing the pipeline run.
func revertReadOnlyViolations(execDir string, violations []string, before, after map[string]string) []string {
	if execDir == "" || len(violations) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var reverted []string
	for _, rel := range violations {
		rel = strings.TrimSpace(rel)
		if rel == "" || strings.Contains(rel, "..") {
			continue
		}
		st := strings.TrimSpace(after[rel])
		_, existedBefore := before[rel]
		if !existedBefore && (st == "??" || strings.Contains(st, "?")) {
			abs := filepath.Join(execDir, filepath.FromSlash(rel))
			if err := os.RemoveAll(abs); err == nil {
				reverted = append(reverted, rel)
			}
			continue
		}
		cmd := exec.CommandContext(ctx, "git", "checkout", "--", rel)
		cmd.Dir = execDir
		if err := cmd.Run(); err == nil {
			reverted = append(reverted, rel)
		}
	}
	return reverted
}

func resolveLayerDir(workspacePath, layerPath string) string {
	return config.ResolveLayerPath(workspacePath, layerPath)
}

func readContractExcerpt(layerDir, contractFile string) string {
	cf := strings.TrimSpace(contractFile)
	if cf == "" || config.IsProtectedPath(cf) {
		return ""
	}
	full := cf
	if !filepath.IsAbs(full) {
		full = filepath.Join(layerDir, cf)
	}
	raw, err := os.ReadFile(full)
	if err != nil {
		return ""
	}
	return truncateText(strings.TrimSpace(string(raw)), 2500)
}
