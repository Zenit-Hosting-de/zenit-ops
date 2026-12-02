package envarch

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
)

const claudeProtectedMessage = "Kanonisches .agent/-Layout aktiv — sensible Pfade (.git/, .env, Keys) bleiben strikt geschützt."

// Catalog returns the curated stack presets and full MCP server registry.
func Catalog(workspacePath, binaryPath string) CatalogResponse {
	return CatalogResponse{
		Stacks:     StackPresets(),
		MCPServers: MCPCatalog(workspacePath, binaryPath),
	}
}

// Analyze inspects the workspace, recommends stack-matched MCP servers, enumerates
// available client targets, plans safe default MCP configs (`agents`, `cursor`) and
// context artifacts, and returns rule/agent/layer recommendations without modifying files.
func Analyze(ws config.Workspace, userHome string, req AnalyzeRequest) AnalyzeResult {
	profile := DetectWorkspace(ws, req)
	mcps := RecommendMCPs(profile, req.BinaryPath)
	clients := AvailableClientTargets(ws.Path, userHome)

	defaultSelectedMCPs := make([]MCPServerSpec, 0, len(mcps))
	for _, spec := range mcps {
		if spec.SelectedByDefault {
			defaultSelectedMCPs = append(defaultSelectedMCPs, spec)
		}
	}

	contextPlanned := PlanContextArtifacts(profile, defaultSelectedMCPs)
	plannedFiles := make([]PlannedFile, 0, len(contextPlanned)+2)
	plannedFiles = append(plannedFiles, contextPlanned...)

	if strings.TrimSpace(ws.Path) != "" {
		if mcpPlanned, err := PlanMCPConfigs(ws.Path, userHome, []string{"agents", "cursor"}, defaultSelectedMCPs); err == nil {
			plannedFiles = append(plannedFiles, mcpPlanned...)
		}
	}

	return AnalyzeResult{
		Profile:            profile,
		RecommendedMCPs:    mcps,
		AvailableClients:   clients,
		PlannedFiles:       plannedFiles,
		RecommendedRules:   RecommendedRuleNames(profile),
		RecommendedAgents:  RecommendedAgentNames(profile),
		RecommendedLayers:  RecommendedLayers(profile),
		StackPresets:       StackPresets(),
		ClaudeProtectedMsg: claudeProtectedMessage,
	}
}

// SeedProjectMemory seeds up to 3 high-value pinned long-term memory entries for the
// workspace, deduplicating against existing entries by title so re-running is idempotent,
// and syncs `.agent/memory.md` on a best-effort basis.
func SeedProjectMemory(memStore *memory.Store, profile ProjectProfile, mcps []MCPServerSpec) int {
	wsID := strings.TrimSpace(profile.WorkspaceID)
	if memStore == nil || wsID == "" {
		return 0
	}

	existing := memStore.List(wsID, "")
	existingTitles := make(map[string]struct{}, len(existing))
	for _, item := range existing {
		if key := archNormalizeTitleKey(item.Title); key != "" {
			existingTitles[key] = struct{}{}
		}
	}

	projectType := strings.TrimSpace(profile.ProjectType)
	if projectType == "" {
		projectType = strings.TrimSpace(profile.WorkspaceName)
	}
	if projectType == "" {
		projectType = "Workspace"
	}

	stackTags := []string{"env-architect", "stack", "architecture"}
	for _, stack := range profile.SelectedStacks {
		clean := strings.ToLower(strings.TrimSpace(stack))
		if clean != "" && len(stackTags) < 9 {
			stackTags = append(stackTags, clean)
		}
	}

	candidates := []memory.Entry{
		{
			WorkspaceID: wsID,
			Type:        memory.TypeADR,
			Title:       "Stack- & Architektur-Profil: " + projectType,
			Content:     archBuildStackMemoryContent(profile, projectType),
			Tags:        stackTags,
			Pinned:      true,
			Source:      "env-architect",
		},
		{
			WorkspaceID: wsID,
			Type:        memory.TypeConvention,
			Title:       "Konfigurierte MCP-Server & Kontext-Regeln",
			Content:     archBuildMCPMemoryContent(mcps),
			Tags:        []string{"env-architect", "mcp", "conventions", "code-graph"},
			Pinned:      true,
			Source:      "env-architect",
		},
	}

	devURL := strings.TrimSpace(profile.DevServerURL)
	if profile.HasFrontend && devURL != "" {
		candidates = append(candidates, memory.Entry{
			WorkspaceID: wsID,
			Type:        memory.TypeInfra,
			Title:       "Frontend Dev-Server & Browser-QA",
			Content:     archBuildFrontendMemoryContent(devURL),
			Tags:        []string{"env-architect", "frontend", "browser-qa", "dev-server"},
			Pinned:      true,
			Source:      "env-architect",
		})
	}

	created := 0
	for _, cand := range candidates {
		key := archNormalizeTitleKey(cand.Title)
		if key == "" {
			continue
		}
		if _, dup := existingTitles[key]; dup {
			continue
		}
		if _, err := memStore.Create(wsID, cand); err == nil {
			existingTitles[key] = struct{}{}
			created++
		}
	}

	rootPath := strings.TrimSpace(profile.RootPath)
	if rootPath != "" && !config.IsProtectedPath(rootPath) {
		config.EnsureAgentDirMigrated(rootPath)
		_ = memStore.SyncToMarkdown(wsID, rootPath)
	}

	return created
}

// Apply provisions the deterministic AI development environment for ws: stack-tailored
// context artifacts, multi-client MCP configurations, optional Code Knowledge Graph
// build & readiness audit, idempotent project memory seeding, and optional policy preset.
// When req.DryRun is true, no files, graphs, memories, or policies are written.
func Apply(ctx context.Context, ws config.Workspace, userHome string, req ApplyRequest, memStore *memory.Store, cfgStore *config.Store) (ApplyResult, error) {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return ApplyResult{}, err
		}
	}

	profile := DetectWorkspace(ws, AnalyzeRequest{
		ProjectHint:    req.ProjectHint,
		SelectedStacks: req.SelectedStacks,
		DevServerURL:   req.DevServerURL,
		BinaryPath:     req.BinaryPath,
	})

	mcps := ResolveSelectedMCPs(profile, req.BinaryPath, req.SelectedMCPIDs, req.CustomMCPs)
	targetClients := archNormalizeTargetClients(req.TargetClients)

	res := ApplyResult{
		WorkspaceID:    ws.ID,
		Profile:        profile,
		DryRun:         req.DryRun,
		AppliedMCPs:    mcps,
		WrittenClients: []string{},
		Files:          []PlannedFile{},
	}

	if !req.DryRun && strings.TrimSpace(ws.Path) != "" && !config.IsProtectedPath(ws.Path) {
		config.EnsureAgentDirMigrated(ws.Path)
	}

	ctxFiles, ctxCreated, ctxUpdated, ctxSkipped, err := WriteContextArtifacts(profile, mcps, req.DryRun)
	if err != nil {
		return res, err
	}
	res.Files = append(res.Files, ctxFiles...)
	res.CreatedCount += ctxCreated
	res.UpdatedCount += ctxUpdated
	res.SkippedCount += ctxSkipped

	mcpFiles, writtenClients, err := WriteMCPConfigs(ws.Path, userHome, targetClients, mcps, req.DryRun)
	if err != nil {
		return res, err
	}
	res.Files = append(res.Files, mcpFiles...)
	for _, pf := range mcpFiles {
		switch pf.Action {
		case "create":
			res.CreatedCount++
		case "merge", "update":
			res.UpdatedCount++
		case "skip":
			res.SkippedCount++
		}
	}
	if !req.DryRun && len(writtenClients) > 0 {
		res.WrittenClients = writtenClients
	}

	if req.DryRun {
		res.Message = archBuildDryRunMessage(profile, res, targetClients)
		return res, nil
	}

	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return res, err
		}
	}

	seedMemory := req.SeedMemory == nil || *req.SeedMemory
	if seedMemory && memStore != nil {
		res.MemorySeededCount = SeedProjectMemory(memStore, profile, mcps)
	}

	policyApplied := false
	if req.ApplyPolicyPreset && cfgStore != nil && strings.TrimSpace(ws.ID) != "" {
		pol := RecommendedPolicy(profile)
		if _, err := cfgStore.SetPolicy(ws.ID, pol); err != nil {
			return res, fmt.Errorf("apply policy preset: %w", err)
		}
		policyApplied = true
	}

	buildGraph := req.BuildCodeGraph == nil || *req.BuildCodeGraph
	if buildGraph {
		optReport, err := codegraph.OptimizeWorkspace(ws, codegraph.OptimizeOptions{
			RebuildGraph:   true,
			InstallGitHook: req.InstallGitHook,
		})
		if err != nil {
			return res, fmt.Errorf("optimize code graph: %w", err)
		}
		res.GraphNodes = optReport.TotalNodes
		res.GraphEdges = optReport.TotalEdges
		res.ReadinessScore = optReport.AverageScoreAfter
		res.ReadinessGrade = optReport.GradeAfter
		archRecordGraphFiles(&res, optReport, ws.Path)
	} else {
		auditReport := codegraph.AuditWorkspace(ws)
		res.ReadinessScore = auditReport.AverageScore
		res.ReadinessGrade = auditReport.Grade
	}

	res.Message = archBuildApplyMessage(profile, res, buildGraph, policyApplied)
	return res, nil
}

// BuildArchitectPrompt generates a focused German prompt for the autonomous `env-architect`
// AI agent so it inspects the real codebase via the Code Knowledge Graph and enriches the
// deterministic .agent/ setup.
func BuildArchitectPrompt(profile ProjectProfile, applied ApplyResult, goal string) string {
	var b strings.Builder

	wsName := strings.TrimSpace(profile.WorkspaceName)
	if wsName == "" {
		wsName = strings.TrimSpace(profile.WorkspaceID)
	}
	if wsName == "" {
		wsName = "Workspace"
	}
	projectType := strings.TrimSpace(profile.ProjectType)
	if projectType == "" {
		projectType = "Unbekannter Stack"
	}

	fmt.Fprintf(&b, "# Autonomer Auftrag: `env-architect` für %s\n\n", wsName)
	b.WriteString("Du bist der autonome **`env-architect`** AI-Agent von Zenit Ops. ")
	b.WriteString("Deine Aufgabe ist es, die reale Codebasis dieses Workspaces eigenständig zu inspizieren und das bereits angelegte Basis-Kontext-Setup zu einer präzisen, projektspezifischen Entwickler-Umgebung zu veredeln.\n\n")

	b.WriteString("## Erkannter Stack & aktuelles Setup\n")
	if strings.TrimSpace(profile.RootPath) != "" {
		fmt.Fprintf(&b, "- **Workspace-Pfad:** `%s`\n", profile.RootPath)
	}
	fmt.Fprintf(&b, "- **Projekt-Typ:** %s\n", projectType)
	if strings.TrimSpace(profile.Summary) != "" {
		fmt.Fprintf(&b, "- **Zusammenfassung:** %s\n", strings.TrimSpace(profile.Summary))
	}
	if strings.TrimSpace(profile.UserDescription) != "" {
		fmt.Fprintf(&b, "- **Benutzer-Hinweis:** %s\n", strings.TrimSpace(profile.UserDescription))
	}
	if len(profile.Languages) > 0 {
		fmt.Fprintf(&b, "- **Sprachen:** %s\n", strings.Join(profile.Languages, ", "))
	}
	if len(profile.Frameworks) > 0 {
		fmt.Fprintf(&b, "- **Frameworks:** %s\n", strings.Join(profile.Frameworks, ", "))
	}
	if len(profile.Databases) > 0 {
		fmt.Fprintf(&b, "- **Datenbanken / ORMs:** %s\n", strings.Join(profile.Databases, ", "))
	}
	if len(profile.DevOps) > 0 {
		fmt.Fprintf(&b, "- **DevOps / Infrastruktur:** %s\n", strings.Join(profile.DevOps, ", "))
	}
	if len(profile.Testing) > 0 {
		fmt.Fprintf(&b, "- **Testing:** %s\n", strings.Join(profile.Testing, ", "))
	}
	if strings.TrimSpace(profile.DevServerURL) != "" {
		fmt.Fprintf(&b, "- **Dev-Server-URL:** `%s`\n", strings.TrimSpace(profile.DevServerURL))
	}
	if len(profile.Layers) > 0 {
		b.WriteString("- **Erkannte Layer / Repositories:**\n")
		for _, layer := range profile.Layers {
			label := strings.TrimSpace(layer.LayerName)
			if label == "" {
				label = strings.TrimSpace(layer.LayerID)
			}
			rolePart := ""
			if strings.TrimSpace(layer.Role) != "" {
				rolePart = fmt.Sprintf(" [%s]", strings.TrimSpace(layer.Role))
			}
			stackPart := strings.TrimSpace(layer.PrimaryStack)
			if stackPart == "" {
				stackPart = "Unbekannt"
			}
			fmt.Fprintf(&b, "  - `%s`%s — %s", label, rolePart, stackPart)
			if strings.TrimSpace(layer.BuildCommand) != "" {
				fmt.Fprintf(&b, " · Build: `%s`", strings.TrimSpace(layer.BuildCommand))
			}
			if strings.TrimSpace(layer.TestCommand) != "" {
				fmt.Fprintf(&b, " · Test: `%s`", strings.TrimSpace(layer.TestCommand))
			}
			b.WriteString("\n")
		}
	}

	if len(applied.AppliedMCPs) > 0 {
		mcpLabels := make([]string, 0, len(applied.AppliedMCPs))
		for _, m := range applied.AppliedMCPs {
			if m.Category != "" {
				mcpLabels = append(mcpLabels, fmt.Sprintf("`%s` (%s)", m.ID, m.Category))
			} else {
				mcpLabels = append(mcpLabels, fmt.Sprintf("`%s`", m.ID))
			}
		}
		fmt.Fprintf(&b, "- **Aktive MCP-Server:** %s\n", strings.Join(mcpLabels, ", "))
	}
	if len(applied.WrittenClients) > 0 {
		fmt.Fprintf(&b, "- **Konfigurierte MCP-Clients:** %s\n", strings.Join(applied.WrittenClients, ", "))
	}
	if applied.GraphNodes > 0 || applied.GraphEdges > 0 {
		fmt.Fprintf(&b, "- **Code Knowledge Graph:** `.zenit-graph/GRAPH_REPORT.md` (%d Knoten, %d Kanten", applied.GraphNodes, applied.GraphEdges)
		if applied.ReadinessScore > 0 || applied.ReadinessGrade != "" {
			fmt.Fprintf(&b, " · Readiness: %d/100, Note %s", applied.ReadinessScore, applied.ReadinessGrade)
		}
		b.WriteString(")\n")
	} else {
		b.WriteString("- **Code Knowledge Graph:** `.zenit-graph/GRAPH_REPORT.md` (nutze `zenit_graph_query` / `zenit_graph_explain` für die Navigation)\n")
	}

	b.WriteString("\n## Dein autonomer Arbeitsauftrag\n")
	b.WriteString("1. **Codebase-Inspektion (Graph-First):** Starte IMMER mit `.zenit-graph/GRAPH_REPORT.md` sowie `zenit_graph_query` und `zenit_graph_explain`, um Einstiegspunkte, God Nodes, zentrale Module und Abhängigkeiten präzise statt per blindem Grep zu erfassen.\n")
	b.WriteString("2. **`.agent/AGENTS.md` anreichern:** Ergänze die bestehende `.agent/AGENTS.md` um die reale Projekt-Architektur, eine präzise Modul-/Verzeichnis-Karte, verifizierte Build-/Test-/Lint-Kommandos und projektspezifische Besonderheiten.\n")
	b.WriteString("3. **`.agent/CONTRACTS.md` befüllen:** Dokumentiere die echten Schnittstellen dieses Projekts — tatsächliche API-Routen, HTTP-/RPC-/Event-Endpunkte, Request-/Response-DTOs, TypeScript-Interfaces, Go-Structs bzw. Datenbank-Schemas und Schichtgrenzen.\n")
	b.WriteString("4. **Domänen-Regel `.agent/rules/project-domain.md` erstellen:** Schreibe eine kompakte, hochrelevante `.agent/rules/project-domain.md` mit den wichtigsten fachlichen Invarianten, Domain-Begriffen, Konventionen und typischen Fehlerquellen dieses Projekts.\n")
	b.WriteString("5. **Architektur-ADRs im Langzeit-Speicher sichern:** Speichere die wichtigsten erkannten Architektur-Entscheidungen, Schnittstellen-Muster und Gotchas über `zenit_memory_save` (mit passendem Typ `adr`, `convention`, `gotcha` oder `api_contract`).\n")

	if devURL := strings.TrimSpace(profile.DevServerURL); devURL != "" {
		fmt.Fprintf(&b, "6. **Optional — Live-Dev-Server & Browser-QA prüfen:** Falls unter `%s` bereits ein lokaler Dev-Server läuft, führe einen kurzen Smoke-Check via `zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_console` und `zenit_browser_test` durch und notiere eventuelle Konsolen- oder Rendering-Fehler.\n", devURL)
	} else if profile.HasFrontend {
		b.WriteString("6. **Optional — Live-Dev-Server & Browser-QA prüfen:** Falls ein lokaler Frontend-Dev-Server läuft, prüfe die Hauptansicht per `zenit_browser_*` (`zenit_browser_navigate`, `zenit_browser_dom`, `zenit_browser_console`) auf Konsolenfehler.\n")
	}

	b.WriteString("\n## Strikte Schutz- & Qualitätsregeln\n")
	b.WriteString("- **Geschützte System- & Secret-Pfade:** Verändere niemals `.git/`, `.env` oder private Schlüsseldateien.\n")
	b.WriteString("- **Keine Secrets:** Schreibe niemals Passwörter, API-Keys, Tokens oder Klartext-Credentials in `.agent/*`, Regeln oder Memory-Einträge.\n")
	b.WriteString("- **Nur verifizierte Fakten:** Dokumentiere ausschließlich tatsächlich im Repository vorhandene Pfade, Routen, Typen und Skripte.\n")
	b.WriteString("- **Knapper Abschlussbericht:** Fasse am Ende kurz zusammen, welche Dateien erstellt/aktualisiert wurden und welche ADRs via `zenit_memory_save` gesichert wurden.\n")

	if trimmedGoal := strings.TrimSpace(goal); trimmedGoal != "" {
		b.WriteString("\n## Zusätzliches Ziel des Benutzers\n")
		b.WriteString(trimmedGoal)
		b.WriteString("\n")
	}

	return b.String()
}

// --- Internal helpers ---

func archNormalizeTitleKey(title string) string {
	return strings.ToLower(strings.TrimSpace(title))
}

func archNormalizeTargetClients(clients []string) []string {
	out := make([]string, 0, len(clients))
	seen := make(map[string]struct{}, len(clients))
	for _, raw := range clients {
		id := strings.ToLower(strings.TrimSpace(raw))
		if id == "agent" {
			id = "agents"
		}
		if id == "" {
			continue
		}
		if _, exists := seen[id]; exists {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	if len(out) == 0 {
		return []string{"agents"}
	}
	return out
}

func archBuildStackMemoryContent(profile ProjectProfile, projectType string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Projekt-Typ: %s\n", projectType)
	if s := strings.TrimSpace(profile.Summary); s != "" {
		fmt.Fprintf(&b, "Zusammenfassung: %s\n", s)
	}
	if len(profile.Languages) > 0 {
		fmt.Fprintf(&b, "Sprachen: %s\n", strings.Join(profile.Languages, ", "))
	}
	if len(profile.Frameworks) > 0 {
		fmt.Fprintf(&b, "Frameworks: %s\n", strings.Join(profile.Frameworks, ", "))
	}
	if len(profile.Databases) > 0 {
		fmt.Fprintf(&b, "Datenbanken: %s\n", strings.Join(profile.Databases, ", "))
	}
	if len(profile.DevOps) > 0 {
		fmt.Fprintf(&b, "DevOps: %s\n", strings.Join(profile.DevOps, ", "))
	}
	if len(profile.Testing) > 0 {
		fmt.Fprintf(&b, "Testing: %s\n", strings.Join(profile.Testing, ", "))
	}
	if devURL := strings.TrimSpace(profile.DevServerURL); devURL != "" {
		fmt.Fprintf(&b, "Dev-Server-URL: %s\n", devURL)
	}

	var buildCmds []string
	var testCmds []string
	if len(profile.Layers) > 0 {
		b.WriteString("Layers:\n")
		for _, layer := range profile.Layers {
			name := strings.TrimSpace(layer.LayerName)
			if name == "" {
				name = strings.TrimSpace(layer.LayerID)
			}
			role := strings.TrimSpace(layer.Role)
			stack := strings.TrimSpace(layer.PrimaryStack)
			if stack == "" {
				stack = "Unbekannt"
			}
			if role != "" {
				fmt.Fprintf(&b, "- %s (%s): %s\n", name, role, stack)
			} else {
				fmt.Fprintf(&b, "- %s: %s\n", name, stack)
			}
			if cmd := strings.TrimSpace(layer.BuildCommand); cmd != "" {
				buildCmds = archAppendUnique(buildCmds, cmd)
			}
			if cmd := strings.TrimSpace(layer.TestCommand); cmd != "" {
				testCmds = archAppendUnique(testCmds, cmd)
			}
		}
	}
	if len(buildCmds) > 0 {
		fmt.Fprintf(&b, "Build-Befehle: %s\n", strings.Join(buildCmds, " | "))
	}
	if len(testCmds) > 0 {
		fmt.Fprintf(&b, "Test-Befehle: %s\n", strings.Join(testCmds, " | "))
	}

	return strings.TrimSpace(b.String())
}

func archBuildMCPMemoryContent(mcps []MCPServerSpec) string {
	var b strings.Builder
	if len(mcps) > 0 {
		entries := make([]string, 0, len(mcps))
		var reqEnvs []string
		for _, spec := range mcps {
			id := strings.TrimSpace(spec.ID)
			if id == "" {
				continue
			}
			cat := strings.TrimSpace(spec.Category)
			if cat != "" {
				entries = append(entries, fmt.Sprintf("%s (%s)", id, cat))
			} else {
				entries = append(entries, id)
			}
			for _, envName := range spec.RequiredEnv {
				if clean := strings.TrimSpace(envName); clean != "" {
					reqEnvs = archAppendUnique(reqEnvs, clean)
				}
			}
		}
		if len(entries) > 0 {
			fmt.Fprintf(&b, "Aktive MCP-Server: %s\n", strings.Join(entries, ", "))
		}
		if len(reqEnvs) > 0 {
			fmt.Fprintf(&b, "Benötigte Umgebungsvariablen (niemals als Klartext committen): %s\n", strings.Join(reqEnvs, ", "))
		}
	} else {
		b.WriteString("Aktive MCP-Server: zenit-ops (core)\n")
	}

	b.WriteString("Code Knowledge Graph Regel: Prüfe vor breiten Grep-Scans immer zuerst .zenit-graph/GRAPH_REPORT.md sowie zenit_graph_query und zenit_graph_explain.\n")
	b.WriteString("Kontext-Artefakte: Nutze .agent/AGENTS.md, .agent/CONTRACTS.md, .agent/HANDOFF.md, .agent/rules/ und .agentignore als verbindliche Leitplanken.\n")
	b.WriteString("Schutzregeln: Sensible Pfade (.git/, .env, Keys) bleiben geschützt und dürfen niemals kompromittiert werden.")
	return b.String()
}

func archBuildFrontendMemoryContent(devURL string) string {
	return fmt.Sprintf(
		"Frontend Dev-Server: %s\n"+
			"Browser-QA Anweisung: Verifiziere sichtbare UI-Änderungen gegen %s mit den eingebauten Zenit-CDP-Browser-Tools "+
			"(zenit_browser_navigate, zenit_browser_dom, zenit_browser_console, zenit_browser_click, zenit_browser_type, zenit_browser_screenshot, zenit_browser_test).\n"+
			"Qualitäts-Gate: Stelle sicher, dass gerenderte Ansichten korrekt laden und keine unbehandelten Konsolenfehler auftreten.",
		devURL, devURL,
	)
}

func archAppendUnique(items []string, val string) []string {
	for _, existing := range items {
		if existing == val {
			return items
		}
	}
	return append(items, val)
}

func archRecordGraphFiles(res *ApplyResult, report codegraph.WorkspaceOptimizeReport, wsPath string) {
	seen := make(map[string]struct{}, len(res.Files))
	for _, f := range res.Files {
		seen[filepath.ToSlash(filepath.Clean(f.Path))] = struct{}{}
	}

	cleanWS := strings.TrimSpace(wsPath)
	if cleanWS != "" {
		cleanWS = filepath.Clean(cleanWS)
	}

	addGraphArtifact := func(repoPath, rel, action string) {
		normRel := filepath.ToSlash(filepath.Clean(rel))
		if !strings.HasPrefix(normRel, ".zenit-graph/") && !strings.HasPrefix(normRel, ".git/hooks/") {
			return
		}
		displayPath := normRel
		if len(report.Results) > 1 && repoPath != "" && filepath.Clean(repoPath) != cleanWS {
			displayPath = filepath.ToSlash(filepath.Join(filepath.Base(repoPath), normRel))
		}
		if _, dup := seen[displayPath]; dup {
			return
		}
		seen[displayPath] = struct{}{}

		summary := "Code Knowledge Graph Artefakt erstellt"
		if action == "update" {
			summary = "Code Knowledge Graph Artefakt aktualisiert"
		}
		if strings.HasPrefix(normRel, ".git/hooks/") {
			summary = "Git post-commit Auto-Refresh-Hook für den Code Knowledge Graph"
		}
		res.Files = append(res.Files, PlannedFile{
			Path:     displayPath,
			Action:   action,
			Category: "graph",
			Summary:  summary,
		})
		switch action {
		case "create":
			res.CreatedCount++
		case "update":
			res.UpdatedCount++
		}
	}

	for _, r := range report.Results {
		for _, rel := range r.Created {
			addGraphArtifact(r.RepoPath, rel, "create")
		}
		for _, rel := range r.Updated {
			addGraphArtifact(r.RepoPath, rel, "update")
		}
	}
}

func archBuildDryRunMessage(profile ProjectProfile, res ApplyResult, targetClients []string) string {
	projectType := strings.TrimSpace(profile.ProjectType)
	if projectType == "" {
		projectType = "Workspace"
	}
	return fmt.Sprintf(
		"Vorschau (Dry-Run) für %s: %d Datei(en) zum Erstellen, %d zum Aktualisieren/Mergen, %d unverändert · %d MCP-Server für %s. Es wurden keine Dateien geschrieben.",
		projectType,
		res.CreatedCount,
		res.UpdatedCount,
		res.SkippedCount,
		len(res.AppliedMCPs),
		strings.Join(targetClients, ", "),
	)
}

func archBuildApplyMessage(profile ProjectProfile, res ApplyResult, graphBuilt, policyApplied bool) string {
	projectType := strings.TrimSpace(profile.ProjectType)
	if projectType == "" {
		projectType = "Workspace"
	}
	clientsLabel := "keine"
	if len(res.WrittenClients) > 0 {
		clientsLabel = strings.Join(res.WrittenClients, ", ")
	}

	parts := []string{
		fmt.Sprintf("AI-Umgebung für %s eingerichtet: %d MCP-Server (%s)", projectType, len(res.AppliedMCPs), clientsLabel),
		fmt.Sprintf("%d erstellt, %d aktualisiert, %d übersprungen", res.CreatedCount, res.UpdatedCount, res.SkippedCount),
	}
	if graphBuilt {
		parts = append(parts, fmt.Sprintf("Code-Graph: %d Knoten / %d Kanten", res.GraphNodes, res.GraphEdges))
	}
	if res.MemorySeededCount > 0 {
		parts = append(parts, fmt.Sprintf("Memory: %d neue Einträge", res.MemorySeededCount))
	} else {
		parts = append(parts, "Memory: 0 neue Einträge")
	}
	if policyApplied {
		parts = append(parts, "Policy-Preset aktiv")
	}
	if res.ReadinessGrade != "" {
		parts = append(parts, fmt.Sprintf("Readiness: %d/100 (Note %s)", res.ReadinessScore, res.ReadinessGrade))
	}
	return strings.Join(parts, " · ") + "."
}
