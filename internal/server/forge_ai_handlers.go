package server

import (
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/pipeline"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

// --- 3. PR <-> Task Sync Helpers & AI PR Review / Auto-Fix ---

const (
	maxPRStaticDiffBytes = 256 * 1024
	maxPRPromptDiffBytes = 24 * 1024
	maxPRCommentsBytes   = 6 * 1024
)

func (s *Server) attachPRToMatchingTasks(wsID, taskID, sourceBranch, prURL string) {
	if s == nil || s.deps.Tasks == nil || strings.TrimSpace(prURL) == "" {
		return
	}
	all := s.deps.Tasks.List(wsID)
	for _, t := range all {
		matched := false
		if taskID != "" && t.ID == taskID {
			matched = true
		} else if sourceBranch != "" && strings.TrimSpace(t.Branch) != "" && strings.EqualFold(strings.TrimSpace(t.Branch), sourceBranch) {
			matched = true
		}
		if !matched {
			continue
		}
		already := false
		for _, u := range t.PRURLs {
			if strings.EqualFold(strings.TrimSpace(u), prURL) {
				already = true
				break
			}
		}
		if already {
			continue
		}
		updated := make([]string, 0, len(t.PRURLs)+1)
		updated = append(updated, t.PRURLs...)
		updated = append(updated, prURL)
		_, _ = s.deps.Tasks.Update(wsID, t.ID, tasks.TaskPatch{
			PRURLs: &updated,
		})
	}
}

func (s *Server) completeTasksForMergedPR(wsID, taskID, sourceBranch, prURL string) {
	if s == nil || s.deps.Tasks == nil {
		return
	}
	if taskID == "" && sourceBranch == "" && prURL == "" {
		return
	}
	done := tasks.StatusDone
	all := s.deps.Tasks.List(wsID)
	for _, t := range all {
		if t.Status != tasks.StatusReview && t.Status != tasks.StatusInProgress {
			continue
		}
		matched := false
		if taskID != "" && t.ID == taskID {
			matched = true
		} else if sourceBranch != "" && strings.TrimSpace(t.Branch) != "" && strings.EqualFold(strings.TrimSpace(t.Branch), sourceBranch) {
			matched = true
		} else if prURL != "" {
			for _, u := range t.PRURLs {
				if strings.EqualFold(strings.TrimSpace(u), prURL) {
					matched = true
					break
				}
			}
		}
		if !matched {
			continue
		}
		_, _ = s.deps.Tasks.Update(wsID, t.ID, tasks.TaskPatch{
			Status: &done,
		})
	}
}

func concatPRFilePatches(files []gitforge.PRFileDiff, maxBytes int) string {
	var sb strings.Builder
	for _, f := range files {
		if maxBytes > 0 && sb.Len() >= maxBytes {
			break
		}
		path := strings.TrimSpace(f.Path)
		if path == "" {
			continue
		}
		oldPath := strings.TrimSpace(f.OldPath)
		if oldPath == "" {
			oldPath = path
		}
		var chunk strings.Builder
		fmt.Fprintf(&chunk, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n", oldPath, path, oldPath, path)
		if f.Binary {
			chunk.WriteString("Binary files differ\n")
		} else if strings.TrimSpace(f.Patch) != "" {
			chunk.WriteString(f.Patch)
			if !strings.HasSuffix(f.Patch, "\n") {
				chunk.WriteString("\n")
			}
		}
		entry := chunk.String()
		if maxBytes > 0 && sb.Len()+len(entry) > maxBytes {
			rem := maxBytes - sb.Len()
			if rem > 0 {
				sb.WriteString(truncateHeadUTF8(entry, rem))
			}
			break
		}
		sb.WriteString(entry)
	}
	return sb.String()
}

func truncateHeadUTF8(s string, maxBytes int) string {
	if maxBytes <= 0 || len(s) <= maxBytes {
		return s
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}

func hasPRMergeConflicts(mergeable string) bool {
	m := strings.ToLower(strings.TrimSpace(mergeable))
	switch m {
	case "", "clean", "true", "mergeable", "can_be_merged", "unknown", "checking", "unchecked":
		return false
	case "dirty", "false", "conflict", "cannot_be_merged", "cannot_be_merged_recheck", "need_rebase":
		return true
	default:
		return strings.Contains(m, "conflict") || strings.Contains(m, "dirty") || strings.Contains(m, "cannot_be_merged")
	}
}

func (s *Server) resolveForgeAgentProvider(bodyProvider string, target *workspaceForgeTarget) string {
	prov := strings.TrimSpace(bodyProvider)
	if prov == "" && target.layer != nil && strings.TrimSpace(target.layer.Provider) != "" {
		prov = strings.TrimSpace(target.layer.Provider)
	}
	if prov == "" {
		prov = strings.TrimSpace(target.ws.DefaultProvider)
	}
	if prov == "" && s.deps.Store != nil {
		prov = strings.TrimSpace(s.deps.Store.Snapshot().DefaultProvider)
	}
	return prov
}

func buildPRAIReviewPrompt(target *workspaceForgeTarget, pr gitforge.PullRequest, files []gitforge.PRFileDiff, comments []gitforge.PRComment, rep reviewer.Report, diffExcerpt string, autoSubmit bool) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Du bist ein Senior Staff Engineer & Security Reviewer. Fuehre ein gruendliches Code-Review fuer Pull/Merge Request #%d durch.\n\n", pr.Number)
	sb.WriteString("## PR/MR Metadaten\n")
	fmt.Fprintf(&sb, "- Repository: %s (%s)\n", target.detected.FullPath, target.detected.Provider)
	fmt.Fprintf(&sb, "- Nummer & Titel: #%d — %s\n", pr.Number, pr.Title)
	fmt.Fprintf(&sb, "- Autor: %s\n", fallbackDash(pr.Author))
	fmt.Fprintf(&sb, "- Branch: `%s` -> `%s`\n", fallbackDash(pr.SourceBranch), fallbackDash(pr.TargetBranch))
	fmt.Fprintf(&sb, "- Status: %s (Mergeable: %s, Draft: %t)\n", fallbackDash(pr.State), fallbackDash(pr.Mergeable), pr.Draft)
	if strings.TrimSpace(pr.URL) != "" {
		fmt.Fprintf(&sb, "- URL: %s\n", pr.URL)
	}
	if strings.TrimSpace(pr.Body) != "" {
		sb.WriteString("\n### Beschreibung\n")
		sb.WriteString(truncateHeadUTF8(strings.TrimSpace(pr.Body), 2048))
		sb.WriteString("\n")
	}

	sb.WriteString("\n## Statische Zero-LLM Vorpruefung\n")
	fmt.Fprintf(&sb, "- SafeToMerge: %t | Geaenderte Dateien: %d (+%d/-%d)\n", rep.SafeToCommit, rep.ChangedFiles, rep.Additions, rep.Deletions)
	fmt.Fprintf(&sb, "- Befunde: %d kritisch, %d Warnungen, %d Hinweise\n", rep.CriticalCount, rep.WarningCount, rep.InfoCount)
	for i, f := range rep.Findings {
		if i >= 15 {
			fmt.Fprintf(&sb, "- ... (+%d weitere Befunde)\n", len(rep.Findings)-15)
			break
		}
		loc := f.File
		if f.Line > 0 {
			loc = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		fmt.Fprintf(&sb, "- [%s/%s] `%s`: %s\n", strings.ToUpper(f.Severity), f.Category, loc, f.Message)
	}

	if len(comments) > 0 {
		sb.WriteString("\n## Bisherige PR-Kommentare\n")
		var cbuf strings.Builder
		for i, c := range comments {
			if i >= 20 || cbuf.Len() >= maxPRCommentsBytes {
				break
			}
			loc := ""
			if strings.TrimSpace(c.Path) != "" {
				loc = fmt.Sprintf(" (%s:%d)", c.Path, c.Line)
			}
			fmt.Fprintf(&cbuf, "- **%s**%s: %s\n", fallbackDash(c.Author), loc, strings.TrimSpace(c.Body))
		}
		sb.WriteString(cbuf.String())
	}

	sb.WriteString("\n## Diff-Auszug\n```diff\n")
	if strings.TrimSpace(diffExcerpt) == "" {
		sb.WriteString("(Kein Diff-Text verfuegbar)\n")
	} else {
		sb.WriteString(diffExcerpt)
		if !strings.HasSuffix(diffExcerpt, "\n") {
			sb.WriteString("\n")
		}
	}
	sb.WriteString("```\n")

	sb.WriteString(`
## Review-Kriterien & Aufgabe
1. Pruefe Korrektheit, Edge Cases, Fehlerbehandlung, Concurrency/Race-Conditions und Rueckwaertskompatibilitaet.
2. Pruefe Security (Secrets, Injection, Auth/Authz, Pfad-Traversal, Input-Validierung).
3. Pruefe Testabdeckung, Wartbarkeit und Architektur-Konsistenz.
4. Gib konkrete, priorisierte Handlungsempfehlungen mit Datei- und Zeilenangaben aus.`)

	if autoSubmit {
		fmt.Fprintf(&sb, "\n5. **Automatisches Review-Submission aktiviert**: Reiche dein Review direkt ueber das MCP-Tool `zenit_forge_prs` mit `action: \"review\"`, `number: %d`, passendem `event` (`APPROVE`, `REQUEST_CHANGES` oder `COMMENT`), `body` sowie optionalen Inline-`comments` ein.", pr.Number)
	}

	return sb.String()
}

func buildPRAIFixPrompt(target *workspaceForgeTarget, pr gitforge.PullRequest, files []gitforge.PRFileDiff, comments []gitforge.PRComment, hasConflicts bool, failedCILog, instructions string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "Du bist ein Senior Software Engineer. Behebe gezielt alle offenen Review-Punkte, Merge-Konflikte und CI-Fehler fuer Pull/Merge Request #%d.\n\n", pr.Number)
	sb.WriteString("## PR/MR Kontext\n")
	fmt.Fprintf(&sb, "- Repository: %s (%s)\n", target.detected.FullPath, target.detected.Provider)
	fmt.Fprintf(&sb, "- PR/MR: #%d — %s\n", pr.Number, pr.Title)
	fmt.Fprintf(&sb, "- Source Branch: `%s` -> Target Branch: `%s`\n", fallbackDash(pr.SourceBranch), fallbackDash(pr.TargetBranch))
	fmt.Fprintf(&sb, "- Merge-Konflikte: %t (Mergeable-Status: %s)\n", hasConflicts, fallbackDash(pr.Mergeable))
	if strings.TrimSpace(pr.URL) != "" {
		fmt.Fprintf(&sb, "- URL: %s\n", pr.URL)
	}

	if len(files) > 0 {
		sb.WriteString("\n## Betroffene Dateien\n")
		for i, f := range files {
			if i >= 40 {
				fmt.Fprintf(&sb, "- ... (+%d weitere Dateien)\n", len(files)-40)
				break
			}
			fmt.Fprintf(&sb, "- `%s` (%s, +%d/-%d)\n", f.Path, f.Status, f.Additions, f.Deletions)
		}
	}

	if len(comments) > 0 {
		sb.WriteString("\n## Offene Review-Kommentare\n")
		var cbuf strings.Builder
		for i, c := range comments {
			if i >= 25 || cbuf.Len() >= maxPRCommentsBytes {
				break
			}
			loc := ""
			if strings.TrimSpace(c.Path) != "" {
				loc = fmt.Sprintf(" (`%s:%d`)", c.Path, c.Line)
			}
			fmt.Fprintf(&cbuf, "- **%s**%s: %s\n", fallbackDash(c.Author), loc, strings.TrimSpace(c.Body))
		}
		sb.WriteString(cbuf.String())
	}

	if strings.TrimSpace(failedCILog) != "" {
		sb.WriteString("\n## Fehlgeschlagenes CI-Log fuer Branch\n```\n")
		sb.WriteString(trimTailUTF8(strings.TrimSpace(failedCILog), maxPromptLogsBytes))
		sb.WriteString("\n```\n")
	}

	if strings.TrimSpace(instructions) != "" {
		sb.WriteString("\n## Zusaetzliche Anweisungen\n")
		sb.WriteString(strings.TrimSpace(instructions))
		sb.WriteString("\n")
	}

	sb.WriteString("\n## Arbeitsanweisung\n")
	fmt.Fprintf(&sb, "1. Stelle sicher, dass du auf Branch `%s` arbeitest.\n", fallbackDash(pr.SourceBranch))
	if hasConflicts {
		fmt.Fprintf(&sb, "2. Loese alle Merge-Konflikte mit `%s` sauber auf (Rebase oder Merge).\n", fallbackDash(pr.TargetBranch))
	} else {
		sb.WriteString("2. Arbeite alle oben genannten Review-Kommentare und ggf. CI-Fehler vollstaendig ab.\n")
	}
	sb.WriteString("3. Fuehre lokale Builds, Linter und Tests aus, um die Aenderungen zu verifizieren.\n")
	sb.WriteString("4. Committe die Fixes sauber und fasse alle durchgeführten Aenderungen kurz zusammen.")

	return sb.String()
}

func (s *Server) handleWorkspaceForgePRAIReview(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	number, err := parsePositivePathInt(r, "number")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		LayerID          string `json:"layerId"`
		InstanceID       string `json:"instanceId"`
		Repo             string `json:"repo"`
		LaunchAgent      *bool  `json:"launchAgent"`
		AutoSubmitReview bool   `json:"autoSubmitReview"`
		Provider         string `json:"provider"`
		Model            string `json:"model"`
		Effort           string `json:"effort"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	pr, err := target.client.GetPullRequest(r.Context(), target.detected.FullPath, number)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	files, err := target.client.ListPullRequestFiles(r.Context(), target.detected.FullPath, number)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if files == nil {
		files = []gitforge.PRFileDiff{}
	}
	comments, _ := target.client.ListPullRequestComments(r.Context(), target.detected.FullPath, number)
	if comments == nil {
		comments = []gitforge.PRComment{}
	}

	staticDiff := concatPRFilePatches(files, maxPRStaticDiffBytes)
	findings, changedFiles, additions, deletions, touchedPaths := reviewer.AnalyzeDiff(target.detected.FullPath, staticDiff)
	if findings == nil {
		findings = []reviewer.Finding{}
	}
	var critCount, warnCount, infoCount int
	for _, f := range findings {
		switch strings.ToLower(strings.TrimSpace(f.Severity)) {
		case "critical":
			critCount++
		case "warning":
			warnCount++
		default:
			infoCount++
		}
	}
	if changedFiles == 0 && len(files) > 0 {
		changedFiles = len(files)
	}
	if additions == 0 && pr.Additions > 0 {
		additions = pr.Additions
	}
	if deletions == 0 && pr.Deletions > 0 {
		deletions = pr.Deletions
	}

	layerID := ""
	if target.layer != nil {
		layerID = target.layer.ID
	}

	rep := reviewer.Report{
		WorkspaceID:     target.ws.ID,
		LayerID:         layerID,
		Scope:           fmt.Sprintf("pr:#%d", pr.Number),
		ScannedRepos:    1,
		ChangedFiles:    changedFiles,
		Additions:       additions,
		Deletions:       deletions,
		CriticalCount:   critCount,
		WarningCount:    warnCount,
		InfoCount:       infoCount,
		SafeToCommit:    critCount == 0,
		SuggestedCommit: reviewer.SuggestCommitMessage(touchedPaths, additions, deletions),
		Findings:        findings,
		ScannedAt:       time.Now().UTC(),
	}

	launchAgent := true
	if body.LaunchAgent != nil {
		launchAgent = *body.LaunchAgent
	}

	jobID := ""
	status := "static_only"
	httpStatus := http.StatusOK

	if launchAgent && s.deps.Runner != nil {
		diffExcerpt := concatPRFilePatches(files, maxPRPromptDiffBytes)
		prompt := buildPRAIReviewPrompt(target, pr, files, comments, rep, diffExcerpt, body.AutoSubmitReview)

		scopedWS := target.ws
		scopedWS.Path = target.repoPath
		prov := s.resolveForgeAgentProvider(body.Provider, target)

		job, enqueueErr := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
			Provider:    prov,
			Model:       strings.TrimSpace(body.Model),
			Effort:      strings.TrimSpace(body.Effort),
			Mode:        "pr_review",
			Prompt:      prompt,
			AgentName:   "master->pr-reviewer",
			LayerID:     layerID,
			TaskSummary: fmt.Sprintf("AI PR Review #%d: %s", pr.Number, pr.Title),
		})
		if enqueueErr != nil {
			writeErr(w, http.StatusConflict, enqueueErr.Error())
			return
		}
		jobID = job.ID
		status = "queued"
		httpStatus = http.StatusAccepted
	}

	writeJSON(w, httpStatus, map[string]any{
		"pr":           pr,
		"filesCount":   len(files),
		"staticReview": rep,
		"safeToMerge":  rep.SafeToCommit,
		"jobId":        jobID,
		"status":       status,
	})
}

func (s *Server) handleWorkspaceForgePRAIFix(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	number, err := parsePositivePathInt(r, "number")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var body struct {
		LayerID      string `json:"layerId"`
		InstanceID   string `json:"instanceId"`
		Repo         string `json:"repo"`
		Instructions string `json:"instructions"`
		UsePipeline  bool   `json:"usePipeline"`
		Provider     string `json:"provider"`
		Model        string `json:"model"`
		Effort       string `json:"effort"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceForgeTargetWithOverrides(w, r, body.LayerID, body.InstanceID, body.Repo)
	if !ok {
		return
	}

	pr, err := target.client.GetPullRequest(r.Context(), target.detected.FullPath, number)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	comments, _ := target.client.ListPullRequestComments(r.Context(), target.detected.FullPath, number)
	if comments == nil {
		comments = []gitforge.PRComment{}
	}
	files, _ := target.client.ListPullRequestFiles(r.Context(), target.detected.FullPath, number)
	if files == nil {
		files = []gitforge.PRFileDiff{}
	}

	// Best-effort check of latest CI pipeline for pr.SourceBranch
	var failedCILog string
	if pipelines, pErr := target.client.ListPipelines(r.Context(), target.detected.FullPath, 15); pErr == nil {
		normBranch := normalizeBranchRef(pr.SourceBranch)
		for _, p := range pipelines {
			if normBranch != "" && !strings.EqualFold(normalizeBranchRef(p.Ref), normBranch) {
				continue
			}
			stLower := strings.ToLower(strings.TrimSpace(p.Status))
			if stLower == "failed" || stLower == "failure" {
				if logText, lErr := target.client.GetPipelineFailedLog(r.Context(), target.detected.FullPath, p.ID); lErr == nil {
					failedCILog = logText
				}
			}
			break
		}
	}

	hasConflicts := hasPRMergeConflicts(pr.Mergeable)
	prompt := buildPRAIFixPrompt(target, pr, files, comments, hasConflicts, failedCILog, body.Instructions)

	layerID := ""
	if target.layer != nil {
		layerID = target.layer.ID
	}

	if body.UsePipeline && s.deps.Pipeline != nil && len(target.ws.Layers) > 0 {
		startLayer := layerID
		if startLayer == "" {
			startLayer = target.ws.Layers[0].ID
		}
		run, runErr := s.deps.Pipeline.StartRun(target.ws, pipeline.StartRequest{
			StartLayer: startLayer,
			Ticket:     prompt,
			AutoRetry:  true,
		})
		if runErr != nil {
			writeErr(w, http.StatusConflict, runErr.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{
			"pr":               pr,
			"pipelineRunId":    run.ID,
			"commentsIncluded": len(comments),
			"hasConflicts":     hasConflicts,
			"status":           "queued",
		})
		return
	}

	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner service not available")
		return
	}

	scopedWS := target.ws
	scopedWS.Path = target.repoPath
	prov := s.resolveForgeAgentProvider(body.Provider, target)

	job, enqueueErr := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    prov,
		Model:       strings.TrimSpace(body.Model),
		Effort:      strings.TrimSpace(body.Effort),
		Mode:        "pr_fix",
		Prompt:      prompt,
		AgentName:   "master->pr-autofix",
		LayerID:     layerID,
		TaskSummary: fmt.Sprintf("AI PR Auto-Fix #%d: %s", pr.Number, pr.Title),
	})
	if enqueueErr != nil {
		writeErr(w, http.StatusConflict, enqueueErr.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"pr":               pr,
		"jobId":            job.ID,
		"commentsIncluded": len(comments),
		"hasConflicts":     hasConflicts,
		"status":           "queued",
	})
}
