package codegraph

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	graphMaxFreshAgeHours = 24 * 7 // 7 days
	hookMarkerZenitOps    = "zenit-ops"
	hookMarkerZenitGraph  = "zenit-graph"
)

// RepoReadinessCheck evaluates a single AI-developer readiness criterion.
type RepoReadinessCheck struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Category string `json:"category"` // graph, handoff, ignore, contracts, hooks
	Passed   bool   `json:"passed"`
	Weight   int    `json:"weight"`
	Detail   string `json:"detail"`
	FilePath string `json:"filePath,omitempty"`
}

// RepoAuditResult summarizes the 0..100 AI-Readiness score and actionable recommendations for a repository.
type RepoAuditResult struct {
	WorkspaceID       string               `json:"workspaceId"`
	LayerID           string               `json:"layerId,omitempty"`
	RepoPath          string               `json:"repoPath"`
	Score             int                  `json:"score"`
	Grade             string               `json:"grade"`
	Checks            []RepoReadinessCheck `json:"checks"`
	GraphifyInstalled bool                 `json:"graphifyInstalled"`
	GraphExists       bool                 `json:"graphExists"`
	GraphAgeHours     float64              `json:"graphAgeHours,omitempty"`
	Recommendations   []string             `json:"recommendations"`
}

// OptimizeOptions controls optional actions during 1-click repository optimization.
type OptimizeOptions struct {
	InstallGitHook bool `json:"installGitHook"`
	RebuildGraph   bool `json:"rebuildGraph"`
}

// RepoOptimizeResult reports everything created, updated, or skipped by OptimizeRepo along with the fresh audit.
type RepoOptimizeResult struct {
	RepoPath string            `json:"repoPath"`
	Created  []string          `json:"created"`
	Updated  []string          `json:"updated"`
	Skipped  []string          `json:"skipped"`
	Graph    *CodeGraphSummary `json:"graph,omitempty"`
	Audit    RepoAuditResult   `json:"audit"`
	Message  string            `json:"message"`
}

// AuditRepo evaluates 6 AI-Dev readiness criteria totaling 100 points without modifying any repository files.
func AuditRepo(workspaceID, layerID, repoPath string) RepoAuditResult {
	cleanPath := filepath.Clean(strings.TrimSpace(repoPath))
	_, graphifyErr := exec.LookPath("graphify")

	result := RepoAuditResult{
		WorkspaceID:       workspaceID,
		LayerID:           layerID,
		RepoPath:          cleanPath,
		Score:             0,
		Grade:             "D",
		Checks:            make([]RepoReadinessCheck, 0, 6),
		GraphifyInstalled: graphifyErr == nil,
		GraphExists:       false,
		Recommendations:   []string{},
	}

	if cleanPath == "" || isProtectedCodegraphPath(cleanPath) {
		result.Recommendations = append(result.Recommendations, "Ungültiger oder geschützter Repository-Pfad.")
		return result
	}

	// 1. knowledge_graph (25 pts)
	graphJSONPath := filepath.Join(cleanPath, graphDirName, graphJSONName)
	graphReportPath := filepath.Join(cleanPath, graphDirName, graphReportName)
	graphCheck := RepoReadinessCheck{
		ID:       "knowledge_graph",
		Title:    "Code Knowledge Graph (.zenit-graph)",
		Category: "graph",
		Weight:   25,
		FilePath: filepath.ToSlash(filepath.Join(graphDirName, graphReportName)),
	}
	jsonInfo, jsonErr := os.Stat(graphJSONPath)
	_, reportErr := os.Stat(graphReportPath)
	if jsonErr == nil && !jsonInfo.IsDir() {
		result.GraphExists = true
		ageHours := time.Since(jsonInfo.ModTime()).Hours()
		if ageHours < 0 {
			ageHours = 0
		}
		result.GraphAgeHours = math.Round(ageHours*10) / 10
		if reportErr == nil && ageHours <= graphMaxFreshAgeHours {
			graphCheck.Passed = true
			graphCheck.Detail = fmt.Sprintf("graph.json & GRAPH_REPORT.md vorhanden (Alter: %.1f h)", result.GraphAgeHours)
		} else if reportErr != nil {
			graphCheck.Detail = "graph.json vorhanden, aber GRAPH_REPORT.md fehlt."
			result.Recommendations = append(result.Recommendations, "Code Knowledge Graph neu generieren, um .zenit-graph/GRAPH_REPORT.md zu erstellen.")
		} else {
			graphCheck.Detail = fmt.Sprintf("Code Knowledge Graph ist veraltet (%.1f h > 7 Tage).", result.GraphAgeHours)
			result.Recommendations = append(result.Recommendations, "Code Knowledge Graph aktualisieren (letztes Update liegt mehr als 7 Tage zurück).")
		}
	} else {
		graphCheck.Detail = "Kein Code Knowledge Graph unter .zenit-graph/ vorhanden."
		result.Recommendations = append(result.Recommendations, "Code Knowledge Graph aufbauen, damit Agents God Nodes & Abhängigkeiten statt Blind-Grep nutzen.")
	}
	result.Checks = append(result.Checks, graphCheck)

	// 2. ignore_hygiene (20 pts)
	ignoreCheck := RepoReadinessCheck{
		ID:       "ignore_hygiene",
		Title:    "Agent-Ignore-Hygiene (.agentignore)",
		Category: "ignore",
		Weight:   20,
		FilePath: config.AgentIgnoreFileName,
	}
	ignoreFile, ignoreContent := readFirstExistingFile(cleanPath, []string{config.AgentIgnoreFileName, config.LegacyAgentsIgnoreFileName, ".zenitignore"})
	if ignoreFile != "" {
		ignoreCheck.FilePath = ignoreFile
		hasNodeOrDist, hasLock := evaluateIgnoreHygiene(ignoreContent)
		if hasNodeOrDist && hasLock {
			ignoreCheck.Passed = true
			ignoreCheck.Detail = fmt.Sprintf("%s schließt Build-Artefakte, Abhängigkeiten und Lockfiles sauber aus.", ignoreFile)
		} else {
			ignoreCheck.Detail = fmt.Sprintf("%s existiert, schließt aber nicht alle Token-Fresser (node_modules, dist, Lockfiles) aus.", ignoreFile)
			result.Recommendations = append(result.Recommendations, fmt.Sprintf("%s um node_modules/, dist/, build/, vendor/ und Lockfiles (package-lock.json, pnpm-lock.yaml, go.sum) ergänzen.", ignoreFile))
		}
	} else {
		ignoreCheck.Detail = "Weder .agentignore noch .zenitignore gefunden."
		result.Recommendations = append(result.Recommendations, ".agentignore anlegen, um node_modules/, dist/, Lockfiles und Build-Artefakte vor Agent-Scans auszublenden.")
	}
	result.Checks = append(result.Checks, ignoreCheck)

	// 3. handoff_system (20 pts)
	handoffRel := config.AgentDirName + "/HANDOFF.md"
	handoffCheck := RepoReadinessCheck{
		ID:       "handoff_system",
		Title:    "Kontext-Handoff (.agent/HANDOFF.md)",
		Category: "handoff",
		Weight:   20,
		FilePath: handoffRel,
	}
	if fileExistsNonDir(filepath.Join(cleanPath, filepath.FromSlash(handoffRel))) ||
		fileExistsNonDir(filepath.Join(cleanPath, config.LegacyAgentsDirName, "HANDOFF.md")) {
		handoffCheck.Passed = true
		handoffCheck.Detail = ".agent/HANDOFF.md ist für strukturierte Session-Übergaben eingerichtet."
	} else {
		handoffCheck.Detail = ".agent/HANDOFF.md fehlt."
		result.Recommendations = append(result.Recommendations, ".agent/HANDOFF.md anlegen, damit Sessions sauber übergeben werden können statt Kontext zu verlieren.")
	}
	result.Checks = append(result.Checks, handoffCheck)

	// 4. contracts_map (15 pts)
	contractsRel := config.AgentDirName + "/CONTRACTS.md"
	agentsRel := config.AgentDirName + "/AGENTS.md"
	contractsCheck := RepoReadinessCheck{
		ID:       "contracts_map",
		Title:    "Verträge & Agent-Leitplanken (.agent/CONTRACTS.md & AGENTS.md)",
		Category: "contracts",
		Weight:   15,
		FilePath: contractsRel,
	}
	hasContracts := fileExistsNonDir(filepath.Join(cleanPath, filepath.FromSlash(contractsRel))) ||
		fileExistsNonDir(filepath.Join(cleanPath, config.LegacyAgentsDirName, "CONTRACTS.md"))
	hasAgents := fileExistsNonDir(filepath.Join(cleanPath, filepath.FromSlash(agentsRel))) ||
		fileExistsNonDir(filepath.Join(cleanPath, config.LegacyAgentsDirName, "AGENTS.md"))
	if hasContracts && hasAgents {
		contractsCheck.Passed = true
		contractsCheck.Detail = ".agent/CONTRACTS.md und .agent/AGENTS.md sind vorhanden."
	} else {
		var missing []string
		if !hasContracts {
			missing = append(missing, contractsRel)
		}
		if !hasAgents {
			missing = append(missing, agentsRel)
		}
		contractsCheck.Detail = fmt.Sprintf("Fehlend: %s", strings.Join(missing, ", "))
		result.Recommendations = append(result.Recommendations, fmt.Sprintf("%s erstellen, um Schnittstellen-Verträge und Architektur-Regeln verbindlich festzuhalten.", strings.Join(missing, " und ")))
	}
	result.Checks = append(result.Checks, contractsCheck)

	// 5. memory_file (10 pts)
	memoryRel := config.AgentDirName + "/memory.md"
	memoryCheck := RepoReadinessCheck{
		ID:       "memory_file",
		Title:    "Projekt-Gedächtnis (.agent/memory.md)",
		Category: "handoff",
		Weight:   10,
		FilePath: memoryRel,
	}
	if fileExistsNonDir(filepath.Join(cleanPath, filepath.FromSlash(memoryRel))) ||
		fileExistsNonDir(filepath.Join(cleanPath, config.LegacyAgentsDirName, "memory.md")) {
		memoryCheck.Passed = true
		memoryCheck.Detail = ".agent/memory.md speichert kuratierte Architektur-Entscheidungen und Konventionen."
	} else {
		memoryCheck.Detail = ".agent/memory.md fehlt."
		result.Recommendations = append(result.Recommendations, ".agent/memory.md anlegen, um ADRs, Gotchas und wiederkehrende Projekt-Konventionen dauerhaft festzuhalten.")
	}
	result.Checks = append(result.Checks, memoryCheck)

	// 6. graph_git_hook (10 pts)
	postCommitFull, postCommitRel, hookBlocked := postCommitHookTarget(cleanPath)
	refreshScriptRel := filepath.ToSlash(filepath.Join(graphDirName, "refresh-hook.sh"))
	hookCheck := RepoReadinessCheck{
		ID:       "graph_git_hook",
		Title:    "Auto-Refresh Git-Hook / Refresh-Skript",
		Category: "hooks",
		Weight:   10,
		FilePath: postCommitRel,
	}
	refreshScriptFull := filepath.Join(cleanPath, filepath.FromSlash(refreshScriptRel))
	hookHasMarker := false
	if rawHook, err := readRegularFile(postCommitFull, maxFileBytes); err == nil && hookBlocked == "" {
		lowerHook := strings.ToLower(string(rawHook))
		if strings.Contains(lowerHook, hookMarkerZenitOps) || strings.Contains(lowerHook, hookMarkerZenitGraph) {
			hookHasMarker = true
		}
	}
	hasRefreshScript := fileExistsNonDir(refreshScriptFull)
	switch {
	case hookHasMarker:
		hookCheck.Passed = true
		hookCheck.Detail = postCommitRel + " enthält den Zenit-Ops Graph-Refresh-Hook."
	case hasRefreshScript:
		hookCheck.Passed = true
		hookCheck.FilePath = refreshScriptRel
		hookCheck.Detail = strings.TrimSpace(".zenit-graph/refresh-hook.sh für automatische Graph-Aktualisierung vorhanden. " + hookBlocked)
	case hookBlocked != "":
		hookCheck.Detail = hookBlocked
	default:
		hookCheck.Detail = "Kein post-commit Graph-Hook oder .zenit-graph/refresh-hook.sh eingerichtet."
		result.Recommendations = append(result.Recommendations, "Auto-Refresh-Hook installieren, damit der Code Knowledge Graph nach Commits aktuell bleibt.")
	}
	result.Checks = append(result.Checks, hookCheck)

	score := 0
	for _, c := range result.Checks {
		if c.Passed {
			score += c.Weight
		}
	}
	result.Score = score
	result.Grade = gradeForScore(score)
	return result
}

// OptimizeRepo performs a non-destructive 1-Click AI-Repo setup using the vendor-neutral .agent/ standard.
func OptimizeRepo(workspaceID, layerID, repoPath string, opts OptimizeOptions) (RepoOptimizeResult, error) {
	cleanPath := filepath.Clean(strings.TrimSpace(repoPath))
	if cleanPath == "" {
		return RepoOptimizeResult{}, errors.New("repoPath darf nicht leer sein")
	}
	if isProtectedCodegraphPath(cleanPath) {
		return RepoOptimizeResult{}, config.ErrProtectedPath
	}
	info, err := os.Stat(cleanPath)
	if err != nil || !info.IsDir() {
		return RepoOptimizeResult{}, fmt.Errorf("Repository-Verzeichnis existiert nicht: %s", cleanPath)
	}

	// Automatically migrate legacy .agents/ and .agentsignore into .agent/ and .agentignore.
	_ = config.EnsureAgentDirMigrated(cleanPath)

	res := RepoOptimizeResult{
		RepoPath: cleanPath,
		Created:  []string{},
		Updated:  []string{},
		Skipped:  []string{},
	}

	// 1. Ensure .agent/ directory and core agent docs (strictly non-destructive)
	agentDir := filepath.Join(cleanPath, config.AgentDirName)
	if err := mkdirInRepo(cleanPath, agentDir); err != nil {
		return res, fmt.Errorf("create %s: %w", config.AgentDirName, err)
	}

	templates := []struct {
		rel     string
		content string
	}{
		{rel: config.AgentDirName + "/AGENTS.md", content: optimizerAgentsMD},
		{rel: config.AgentDirName + "/CONTRACTS.md", content: optimizerContractsMD},
		{rel: config.AgentDirName + "/HANDOFF.md", content: optimizerHandoffMD},
		{rel: config.AgentDirName + "/memory.md", content: optimizerMemoryMD},
	}

	for _, tpl := range templates {
		if config.IsProtectedPath(tpl.rel) {
			continue
		}
		full := filepath.Join(cleanPath, filepath.FromSlash(tpl.rel))
		if fileExistsNonDir(full) {
			res.Skipped = append(res.Skipped, tpl.rel)
			continue
		}
		if err := writeFileAtomic(full, []byte(tpl.content), 0o644); err != nil {
			return res, fmt.Errorf("write %s: %w", tpl.rel, err)
		}
		res.Created = append(res.Created, tpl.rel)
	}

	// 2. Create or non-destructively top up .agentignore
	ignoreStatus, err := ensureAgentIgnore(cleanPath)
	if err != nil {
		return res, fmt.Errorf("update %s: %w", config.AgentIgnoreFileName, err)
	}
	recordOptimizeStatus(&res, config.AgentIgnoreFileName, ignoreStatus)

	// 3. Build / rebuild Code Knowledge Graph and artifacts
	graphJSONRel := filepath.ToSlash(filepath.Join(graphDirName, graphJSONName))
	graphReportRel := filepath.ToSlash(filepath.Join(graphDirName, graphReportName))
	graphReadmeRel := filepath.ToSlash(filepath.Join(graphDirName, "README.md"))

	hadJSON := fileExistsNonDir(filepath.Join(cleanPath, filepath.FromSlash(graphJSONRel)))
	hadReport := fileExistsNonDir(filepath.Join(cleanPath, filepath.FromSlash(graphReportRel)))

	var graphSummary *CodeGraphSummary
	if opts.RebuildGraph || !hadJSON || !hadReport {
		graphSummary, err = BuildGraph(cleanPath)
		if err != nil {
			return res, fmt.Errorf("build code graph: %w", err)
		}
		if layerID != "" {
			graphSummary.LayerID = layerID
		}
		if _, _, err := WriteArtifacts(cleanPath, graphSummary); err != nil {
			return res, fmt.Errorf("write graph artifacts: %w", err)
		}
		if hadJSON {
			res.Updated = append(res.Updated, graphJSONRel)
		} else {
			res.Created = append(res.Created, graphJSONRel)
		}
		if hadReport {
			res.Updated = append(res.Updated, graphReportRel)
		} else {
			res.Created = append(res.Created, graphReportRel)
		}
	} else {
		graphSummary, err = LoadOrBuild(cleanPath)
		if err != nil {
			return res, fmt.Errorf("load code graph: %w", err)
		}
		res.Skipped = append(res.Skipped, graphJSONRel, graphReportRel)
	}
	res.Graph = graphSummary

	readmeFull := filepath.Join(cleanPath, filepath.FromSlash(graphReadmeRel))
	// Also guards refresh-hook.sh below, which lands in the same directory.
	if err := mkdirInRepo(cleanPath, filepath.Dir(readmeFull)); err != nil {
		return res, err
	}
	if fileExistsNonDir(readmeFull) {
		res.Skipped = append(res.Skipped, graphReadmeRel)
	} else {
		if err := writeFileAtomic(readmeFull, []byte(optimizerGraphReadmeMD), 0o644); err != nil {
			return res, fmt.Errorf("write %s: %w", graphReadmeRel, err)
		}
		res.Created = append(res.Created, graphReadmeRel)
	}

	// 4. Optional non-blocking git post-commit hook & refresh script
	hookNote := ""
	if opts.InstallGitHook {
		refreshRel := filepath.ToSlash(filepath.Join(graphDirName, "refresh-hook.sh"))
		refreshFull := filepath.Join(cleanPath, filepath.FromSlash(refreshRel))
		if fileExistsNonDir(refreshFull) {
			res.Skipped = append(res.Skipped, refreshRel)
		} else {
			if err := writeFileAtomic(refreshFull, []byte(optimizerRefreshHookSH), 0o755); err != nil {
				return res, fmt.Errorf("write %s: %w", refreshRel, err)
			}
			res.Created = append(res.Created, refreshRel)
		}

		hookPath, hookRel, blocked := postCommitHookTarget(cleanPath)
		if blocked != "" {
			res.Skipped = append(res.Skipped, hookRel)
			hookNote = blocked
		} else if info, err := os.Stat(filepath.Dir(hookPath)); err == nil && info.IsDir() {
			hookStatus, err := ensurePostCommitHook(hookPath)
			if err != nil {
				return res, fmt.Errorf("install post-commit hook: %w", err)
			}
			recordOptimizeStatus(&res, hookRel, hookStatus)
		}
	}

	// 5. Re-run AuditRepo to reflect updated readiness score
	res.Audit = AuditRepo(workspaceID, layerID, cleanPath)
	res.Message = fmt.Sprintf(
		"AI-Repo-Setup abgeschlossen: %d erstellt, %d aktualisiert, %d unverändert. Score: %d/100 (Note %s).",
		len(res.Created), len(res.Updated), len(res.Skipped), res.Audit.Score, res.Audit.Grade,
	)
	if hookNote != "" {
		res.Message += " " + hookNote
	}
	return res, nil
}

func recordOptimizeStatus(res *RepoOptimizeResult, rel, status string) {
	switch status {
	case "created":
		res.Created = append(res.Created, rel)
	case "updated":
		res.Updated = append(res.Updated, rel)
	default:
		res.Skipped = append(res.Skipped, rel)
	}
}

var defaultAgentIgnoreEntries = []string{
	"# Zenit Ops AI-Agent Exclusions (Token-Hygiene)",
	"node_modules/",
	"dist/",
	"build/",
	"vendor/",
	".angular/",
	"*.lock",
	"package-lock.json",
	"pnpm-lock.yaml",
	"yarn.lock",
	"go.sum",
	"*.min.js",
	"*.map",
	".zenit-graph/graph.json",
}

func ensureAgentIgnore(repoPath string) (string, error) {
	target := filepath.Join(repoPath, config.AgentIgnoreFileName)
	if config.IsProtectedPath(target) {
		return "skipped", config.ErrProtectedPath
	}
	// Merging through a link would copy its target, possibly a file outside the repo, into the repo.
	if fi, err := os.Lstat(target); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "skipped", nil
	}

	existingBytes, err := readRegularFile(target, maxFileBytes)
	created := false
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			created = true
		} else {
			return "", err
		}
	}

	existing := string(existingBytes)
	lineSet := make(map[string]bool)
	for _, line := range strings.Split(existing, "\n") {
		lineSet[strings.TrimSpace(line)] = true
	}

	var missing []string
	for _, entry := range defaultAgentIgnoreEntries {
		if !lineSet[strings.TrimSpace(entry)] {
			missing = append(missing, entry)
		}
	}

	if len(missing) == 0 && !created {
		return "skipped", nil
	}

	var sb strings.Builder
	sb.WriteString(existing)
	if len(existing) > 0 && !strings.HasSuffix(existing, "\n") {
		sb.WriteString("\n")
	}
	if len(existing) > 0 && len(missing) > 0 {
		sb.WriteString("\n")
	}
	for _, m := range missing {
		sb.WriteString(m)
		sb.WriteString("\n")
	}

	if err := writeFileAtomic(target, []byte(sb.String()), 0o644); err != nil {
		return "", err
	}
	if created {
		return "created", nil
	}
	return "updated", nil
}

// legacyPostCommitSnippet ran the repo-tracked refresh-hook.sh, so a cloned repo (or an agent
// editing the worktree) chose what every commit executes; ensurePostCommitHook replaces it.
const legacyPostCommitSnippet = "\n# zenit-ops: non-blocking zenit-graph refresh marker\n" +
	"if [ -x \"$(git rev-parse --show-toplevel 2>/dev/null)/.zenit-graph/refresh-hook.sh\" ]; then\n" +
	"  \"$(git rev-parse --show-toplevel)/.zenit-graph/refresh-hook.sh\" >/dev/null 2>&1 &\n" +
	"fi\n"

// postCommitSnippet only writes the marker itself and refuses symlinks, which a repo can plant.
const postCommitSnippet = "\n# zenit-ops: non-blocking zenit-graph refresh marker\n" +
	"zenit_graph_dir=\"$(git rev-parse --show-toplevel 2>/dev/null)/.zenit-graph\"\n" +
	"if [ -d \"$zenit_graph_dir\" ] && [ ! -L \"$zenit_graph_dir\" ] && [ ! -L \"$zenit_graph_dir/.last-commit\" ]; then\n" +
	"  date -u +\"%Y-%m-%dT%H:%M:%SZ\" > \"$zenit_graph_dir/.last-commit\" 2>/dev/null || true\n" +
	"fi\n"

// postCommitHookTarget resolves the post-commit hook git actually runs (core.hooksPath, worktrees),
// its repo-relative display path, and a German reason when the refresh snippet must not go there.
func postCommitHookTarget(repo string) (hookPath, rel, blocked string) {
	hookPath, rel = filepath.Join(repo, ".git", "hooks", "post-commit"), ".git/hooks/post-commit"
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "git", "-C", repo, "rev-parse", "--path-format=absolute",
		"--show-toplevel", "--git-common-dir", "--git-path", "hooks").Output()
	// Without git (or for a subdirectory layer) keep the plain .git/hooks location.
	if lines := strings.Split(strings.TrimSpace(string(out)), "\n"); err == nil && len(lines) == 3 && sameDir(lines[0], repo) {
		hooksDir := filepath.Clean(lines[2])
		hookPath = filepath.Join(hooksDir, "post-commit")
		if r, ok := relInside(repo, hooksDir); ok {
			rel = filepath.ToSlash(filepath.Join(r, "post-commit"))
		} else if _, ok := relInside(lines[1], hooksDir); ok {
			rel = filepath.ToSlash(hookPath) // linked worktree: hooks live in the main repository's git dir
		} else {
			return hookPath, filepath.ToSlash(hookPath), fmt.Sprintf("Nicht installierbar: core.hooksPath zeigt auf %s außerhalb des Repositorys.", filepath.ToSlash(hooksDir))
		}
	}

	existing, _ := readRegularFile(hookPath, maxFileBytes)
	lower := strings.ToLower(string(existing))
	switch {
	case strings.Contains(filepath.ToSlash(rel), ".husky/") || strings.Contains(lower, "husky"):
		return hookPath, rel, fmt.Sprintf("Nicht installierbar: Git-Hooks werden von husky verwaltet (%s). Graph-Refresh dort selbst eintragen.", filepath.ToSlash(filepath.Dir(rel)))
	case strings.Contains(lower, "lefthook") || fileExistsNonDir(filepath.Join(repo, "lefthook.yml")) || fileExistsNonDir(filepath.Join(repo, ".lefthook.yml")) ||
		fileExistsNonDir(filepath.Join(repo, "lefthook.yaml")) || fileExistsNonDir(filepath.Join(repo, ".lefthook.yaml")):
		return hookPath, rel, "Nicht installierbar: Git-Hooks werden von lefthook verwaltet. Graph-Refresh in der lefthook-Konfiguration eintragen."
	case len(strings.TrimSpace(string(existing))) > 0 && !isShellHook(string(existing)):
		return hookPath, rel, fmt.Sprintf("Nicht installierbar: vorhandener Hook %s ist kein sh/bash-Skript; Shell-Code wird nicht angehängt.", rel)
	}
	return hookPath, rel, ""
}

// isShellHook reports whether a hook's shebang runs sh or bash.
func isShellHook(content string) bool {
	first, _, _ := strings.Cut(content, "\n")
	fields := strings.Fields(strings.TrimPrefix(strings.TrimSpace(first), "#!"))
	if !strings.HasPrefix(strings.TrimSpace(first), "#!") || len(fields) == 0 {
		return false
	}
	interp := filepath.Base(fields[0])
	for _, f := range fields[1:] {
		if interp != "env" {
			break
		}
		if !strings.HasPrefix(f, "-") {
			interp = filepath.Base(f)
		}
	}
	return interp == "sh" || interp == "bash"
}

func sameDir(a, b string) bool {
	ra, errA := filepath.EvalSymlinks(a)
	rb, errB := filepath.EvalSymlinks(b)
	return errA == nil && errB == nil && ra == rb
}

// relInside returns target relative to root when target lies inside root (symlinks resolved).
func relInside(root, target string) (string, bool) {
	rr, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", false
	}
	rt, err := filepath.EvalSymlinks(target)
	if err != nil {
		// A missing hooks dir is resolved lexically below the resolved root.
		parent, perr := filepath.EvalSymlinks(filepath.Dir(target))
		if perr != nil {
			return "", false
		}
		rt = filepath.Join(parent, filepath.Base(target))
	}
	r, err := filepath.Rel(rr, rt)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", false
	}
	return r, true
}

func ensurePostCommitHook(hookPath string) (string, error) {
	snippet := postCommitSnippet
	// A linked hook (e.g. to a tracked scripts/post-commit) would be replaced by a detached copy.
	if fi, err := os.Lstat(hookPath); err == nil && fi.Mode()&os.ModeSymlink != 0 {
		return "skipped", nil
	}

	existingBytes, err := os.ReadFile(hookPath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		content := "#!/bin/sh\n" + snippet
		if err := config.WriteFileAtomic(hookPath, []byte(content), 0o755); err != nil {
			return "", err
		}
		return "created", nil
	}

	existing := string(existingBytes)
	if strings.Contains(existing, legacyPostCommitSnippet) {
		upgraded := strings.Replace(existing, legacyPostCommitSnippet, snippet, 1)
		if err := config.WriteFileAtomic(hookPath, []byte(upgraded), 0o755); err != nil {
			return "", err
		}
		return "updated", nil
	}
	lower := strings.ToLower(existing)
	if strings.Contains(lower, hookMarkerZenitOps) || strings.Contains(lower, hookMarkerZenitGraph) {
		return "skipped", nil
	}

	var sb strings.Builder
	sb.WriteString(existing)
	if len(existing) > 0 && !strings.HasSuffix(existing, "\n") {
		sb.WriteString("\n")
	}
	sb.WriteString(snippet)
	if err := config.WriteFileAtomic(hookPath, []byte(sb.String()), 0o755); err != nil {
		return "", err
	}
	return "updated", nil
}

func readFirstExistingFile(repoPath string, names []string) (string, string) {
	for _, name := range names {
		full := filepath.Join(repoPath, name)
		if config.IsProtectedPath(full) {
			continue
		}
		raw, err := readRegularFile(full, maxFileBytes)
		if err == nil {
			return name, string(raw)
		}
	}
	return "", ""
}

func evaluateIgnoreHygiene(content string) (hasBuildNoise, hasLockfiles bool) {
	lower := strings.ToLower(content)
	noiseHits := 0
	for _, token := range []string{"node_modules", "dist", "build", "vendor", ".angular"} {
		if strings.Contains(lower, token) {
			noiseHits++
		}
	}
	hasBuildNoise = noiseHits >= 2

	for _, lock := range []string{"package-lock.json", "pnpm-lock.yaml", "yarn.lock", "go.sum", "*.lock"} {
		if strings.Contains(lower, lock) {
			hasLockfiles = true
			break
		}
	}
	return hasBuildNoise, hasLockfiles
}

func fileExistsNonDir(fullPath string) bool {
	if config.IsProtectedPath(fullPath) {
		return false
	}
	info, err := os.Stat(fullPath)
	return err == nil && !info.IsDir()
}

func gradeForScore(score int) string {
	switch {
	case score >= 90:
		return "A"
	case score >= 75:
		return "B"
	case score >= 50:
		return "C"
	default:
		return "D"
	}
}

const optimizerAgentsMD = `# AGENTS.md — AI-Engineering Leitplanken (Zenit Ops)

## Arbeitsweise für Coding-Agents
1. **Graph vor Grep:** Lies zuerst ` + "`.zenit-graph/GRAPH_REPORT.md`" + `, um Subsysteme, God Nodes und Abhängigkeiten zu verstehen, bevor du Dateien durchsuchst.
2. **Kontext & Verträge:** Prüfe ` + "`.agent/HANDOFF.md`" + `, ` + "`.agent/CONTRACTS.md`" + ` und ` + "`.agent/memory.md`" + ` vor größeren Änderungen.
3. **Secret- & System-Schutz (strikt):** ` + "`.git/`" + `, ` + "`.env`" + `, ` + "`.access_token`" + ` und Private Keys sind geschützt und dürfen niemals verändert oder offengelegt werden.
4. **Sauberer Abschluss:** Dokumentiere abgeschlossene Schritte, geänderte Verträge und offene Punkte am Ende jeder Runde in ` + "`.agent/HANDOFF.md`" + `.
`

const optimizerContractsMD = `# CONTRACTS.md — Schnittstellen, Datenmodelle & Invarianten

## API- & Modul-Verträge
- Dokumentiere hier verbindliche Request-/Response-Schemas, Datenbank-Tabellen und Modul-Grenzen.
- Keine stillen Breaking Changes an öffentlichen Schnittstellen ohne Abstimmung.

## Qualitäts-Gates
- Relevante Unit- und Integrationstests müssen vor Abschluss grün sein.
- Halte Änderungen modular und auf den definierten Aufgabenbereich begrenzt.
`

const optimizerHandoffMD = `# HANDOFF.md — Session-Übergabe (Zenit Ops)

## Aktueller Status
- **Status:** READY
- **Kontext:** Repository für AI-gestützte Entwicklung mit Code Knowledge Graph eingerichtet.

## Abgeschlossen
- Optimales AI-Repo-Setup initialisiert (` + "`.agent/`" + `, ` + "`.agentignore`" + `, ` + "`.zenit-graph/`" + `).

## Nächste Schritte
- Architektur-Überblick über ` + "`.zenit-graph/GRAPH_REPORT.md`" + ` einsehen und nächste Aufgabe starten.
`

const optimizerMemoryMD = `# Projekt-Gedächtnis (Zenit Ops)

_Kuratierte Architektur-Entscheidungen (ADRs), Konventionen und wiederkehrende Erkenntnisse dieses Repositories._

## Einträge
- Architektur-Index liegt unter ` + "`.zenit-graph/GRAPH_REPORT.md`" + ` (lokal generiert, ohne externe LLM-Aufrufe).
`

const optimizerGraphReadmeMD = `# .zenit-graph — Lokaler Code Knowledge Graph

Dieses Verzeichnis enthält den deterministisch lokal erzeugten Architektur-Graphen für Zenit Ops:

- ` + "`GRAPH_REPORT.md`" + `: Kompakte Architektur-Übersicht mit Subsystemen, God Nodes, API-Entrypoints und Schlüsselbeziehungen.
- ` + "`graph.json`" + `: Maschinenlesbarer Graph (Knoten, Kanten, Grade, Subsysteme) für schnelle Queries und Pfadanalysen.

## Empfohlener Agent-Workflow
1. Zuerst ` + "`GRAPH_REPORT.md`" + ` lesen statt das gesamte Repository blind zu greppen.
2. Bei Änderungen an einem God Node gezielt eingehende und ausgehende Abhängigkeiten prüfen.
3. Nach größeren Refactorings den Graph über Zenit Ops (oder den Post-Commit-Hook) aktualisieren.
`

const optimizerRefreshHookSH = `#!/bin/sh
# zenit-ops: non-blocking zenit-graph refresh helper
set -eu

REPO_ROOT="$(git rev-parse --show-toplevel 2>/dev/null || pwd)"
MARKER_FILE="$REPO_ROOT/.zenit-graph/.last-commit"

mkdir -p "$REPO_ROOT/.zenit-graph"
date -u +"%Y-%m-%dT%H:%M:%SZ" > "$MARKER_FILE" 2>/dev/null || true

# If graphify CLI is installed locally, it can optionally be invoked manually.
# Zenit Ops refreshes .zenit-graph/graph.json automatically via its native Go graph engine.
exit 0
`
