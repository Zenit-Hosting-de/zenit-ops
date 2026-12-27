package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/memory"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/tasks"
)

// --- Tool Implementations ---

func (s *Server) toolGraphQuery(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Query    string `json:"query"`
		MaxNodes int    `json:"maxNodes"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_query: %v", err))
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		return toolError("Parameter 'query' ist erforderlich.")
	}
	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	maxNodes := args.MaxNodes
	if maxNodes <= 0 {
		maxNodes = 20
	}
	res := codegraph.Query(g, query, maxNodes)
	if len(res.MatchedNodes) == 0 {
		return toolSuccess(fmt.Sprintf("Keine passenden Knoten im Code Knowledge Graph für %q gefunden (%d Knoten im Graph).", query, g.NodeCount))
	}

	var sb strings.Builder
	if strings.TrimSpace(res.ContextSnippet) != "" {
		sb.WriteString(res.ContextSnippet)
	} else {
		fmt.Fprintf(&sb, "Graph-Query %q (%d Knoten, %d Kanten):\n", res.Query, len(res.MatchedNodes), len(res.RelatedEdges))
		for _, n := range res.MatchedNodes {
			fmt.Fprintf(&sb, "- `%s` [%s | %s | deg=%d]\n", n.ID, n.Kind, n.Subsystem, n.Degree)
		}
		if len(res.RelatedEdges) > 0 {
			sb.WriteString("Kanten:\n")
			for _, e := range res.RelatedEdges {
				fmt.Fprintf(&sb, "- `%s` --%s (%s)--> `%s`\n", e.From, e.Relation, e.Confidence, e.To)
			}
		}
	}
	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolGraphPath(rawArgs json.RawMessage) callToolResult {
	var args struct {
		From string `json:"from"`
		To   string `json:"to"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_path: %v", err))
	}
	from := strings.TrimSpace(args.From)
	to := strings.TrimSpace(args.To)
	if from == "" || to == "" {
		return toolError("Parameter 'from' und 'to' sind erforderlich.")
	}
	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	res := codegraph.TracePath(g, from, to)
	if !res.Found {
		return toolSuccess(fmt.Sprintf("Kein Abhängigkeitspfad zwischen %q und %q im Code Knowledge Graph gefunden.", from, to))
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Abhängigkeitspfad: `%s` -> `%s` (%d Hop(s))\n", res.From, res.To, res.Hops)
	for i, n := range res.Nodes {
		fmt.Fprintf(&sb, "%d. `%s` [%s | Subsystem: %s | deg=%d]\n", i+1, n.ID, n.Kind, n.Subsystem, n.Degree)
		if i < len(res.Edges) {
			e := res.Edges[i]
			fmt.Fprintf(&sb, "   `%s` --%s (%s)--> `%s`\n", e.From, e.Relation, e.Confidence, e.To)
		}
	}
	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolGraphExplain(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Node string `json:"node"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_explain: %v", err))
	}
	nodeQuery := strings.TrimSpace(args.Node)
	if nodeQuery == "" {
		return toolError("Parameter 'node' ist erforderlich.")
	}
	g, err := s.loadGraphV2()
	if err != nil {
		return toolError(err.Error())
	}

	exp, ok := codegraph.Explain(g, nodeQuery)
	if !ok {
		return toolError(fmt.Sprintf("Knoten %q wurde im Code Knowledge Graph nicht gefunden.", nodeQuery))
	}

	var sb strings.Builder
	n := exp.Node
	fmt.Fprintf(&sb, "# Knoten: `%s`\n", n.ID)
	fmt.Fprintf(&sb, "- **Label:** %s\n", n.Label)
	fmt.Fprintf(&sb, "- **Typ:** `%s` | **Subsystem:** `%s`", n.Kind, n.Subsystem)
	if n.Language != "" {
		fmt.Fprintf(&sb, " | **Sprache:** `%s`", n.Language)
	}
	sb.WriteByte('\n')
	if n.File != "" {
		if n.Line > 0 {
			fmt.Fprintf(&sb, "- **Datei:** `%s:%d`\n", n.File, n.Line)
		} else {
			fmt.Fprintf(&sb, "- **Datei:** `%s`\n", n.File)
		}
	}
	fmt.Fprintf(&sb, "- **Grad:** in=%d, out=%d, gesamt=%d\n", n.InDegree, n.OutDegree, n.Degree)
	if len(n.Symbols) > 0 {
		limit := min(15, len(n.Symbols))
		fmt.Fprintf(&sb, "- **Symbole:** %s\n", strings.Join(n.Symbols[:limit], ", "))
	}

	sb.WriteString("\n## Eingehende Kanten\n")
	if len(exp.Incoming) == 0 {
		sb.WriteString("_Keine eingehenden Kanten._\n")
	} else {
		for _, e := range exp.Incoming {
			fmt.Fprintf(&sb, "- `%s` --%s (%s)--> `%s`\n", e.From, e.Relation, e.Confidence, e.To)
		}
	}

	sb.WriteString("\n## Ausgehende Kanten\n")
	if len(exp.Outgoing) == 0 {
		sb.WriteString("_Keine ausgehenden Kanten._\n")
	} else {
		for _, e := range exp.Outgoing {
			fmt.Fprintf(&sb, "- `%s` --%s (%s)--> `%s`\n", e.From, e.Relation, e.Confidence, e.To)
		}
	}

	sb.WriteString("\n## Direkte Nachbarn\n")
	if len(exp.Neighbors) == 0 {
		sb.WriteString("_Keine direkten Nachbarn._\n")
	} else {
		for _, nb := range exp.Neighbors {
			fmt.Fprintf(&sb, "- `%s` [%s | %s | deg=%d]\n", nb.ID, nb.Kind, nb.Subsystem, nb.Degree)
		}
	}

	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolGraphReport(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Refresh bool `json:"refresh"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_graph_report: %v", err))
	}
	if err := s.validateGraphWorkspace(); err != nil {
		return toolError(err.Error())
	}

	var (
		g   *codegraph.CodeGraphSummary
		err error
	)
	if args.Refresh {
		g, err = s.ensureGraphEngine().Rebuild(s.workspacePath)
	} else {
		g, err = s.loadGraphV2()
	}
	if err != nil {
		return toolError(fmt.Sprintf("Code-Graph-Bericht konnte nicht erstellt werden: %v", err))
	}

	var sb strings.Builder
	sb.WriteString("# Code Knowledge Graph Report\n\n")
	fmt.Fprintf(&sb, "- **Workspace:** `%s` (`%s`)\n", s.workspaceID, g.RootPath)
	fmt.Fprintf(&sb, "- **Dateien:** %d | **Knoten:** %d | **Kanten:** %d | **Subsysteme:** %d\n",
		g.FileCount, g.NodeCount, g.EdgeCount, g.SubsystemCount)
	if g.EstimatedTokenSavings != "" {
		fmt.Fprintf(&sb, "- **Geschätzte Token-Ersparnis:** %s\n", g.EstimatedTokenSavings)
	}
	if !g.GeneratedAt.IsZero() {
		fmt.Fprintf(&sb, "- **Stand:** `%s`\n", g.GeneratedAt.UTC().Format(time.RFC3339))
	}

	if len(g.Languages) > 0 {
		langs := make([]string, 0, len(g.Languages))
		for l := range g.Languages {
			langs = append(langs, l)
		}
		sort.Slice(langs, func(i, j int) bool {
			if g.Languages[langs[i]] != g.Languages[langs[j]] {
				return g.Languages[langs[i]] > g.Languages[langs[j]]
			}
			return langs[i] < langs[j]
		})
		parts := make([]string, 0, len(langs))
		for _, l := range langs {
			parts = append(parts, fmt.Sprintf("%s (%d)", l, g.Languages[l]))
		}
		fmt.Fprintf(&sb, "- **Sprachen:** %s\n", strings.Join(parts, ", "))
	}

	sb.WriteString("\n## God Nodes (Zentrale Architektur-Hubs)\n")
	if len(g.GodNodes) == 0 {
		sb.WriteString("_Keine God Nodes vorhanden._\n")
	} else {
		for i, n := range g.GodNodes {
			if len(n.Symbols) > 0 {
				limit := min(5, len(n.Symbols))
				fmt.Fprintf(&sb, "%d. `%s` [%s | %s | in=%d out=%d deg=%d] — Symbole: %s\n",
					i+1, n.ID, n.Kind, n.Subsystem, n.InDegree, n.OutDegree, n.Degree, strings.Join(n.Symbols[:limit], ", "))
			} else {
				fmt.Fprintf(&sb, "%d. `%s` [%s | %s | in=%d out=%d deg=%d]\n",
					i+1, n.ID, n.Kind, n.Subsystem, n.InDegree, n.OutDegree, n.Degree)
			}
		}
	}

	sb.WriteString("\n## Subsysteme\n")
	if len(g.Subsystems) == 0 {
		sb.WriteString("_Keine Subsysteme vorhanden._\n")
	} else {
		for _, sub := range g.Subsystems {
			if len(sub.TopNodes) > 0 {
				limit := min(3, len(sub.TopNodes))
				fmt.Fprintf(&sb, "- `%s`: %d Knoten, %d Kanten (Top: %s)\n",
					sub.Name, sub.NodeCount, sub.EdgeCount, strings.Join(sub.TopNodes[:limit], ", "))
			} else {
				fmt.Fprintf(&sb, "- `%s`: %d Knoten, %d Kanten\n", sub.Name, sub.NodeCount, sub.EdgeCount)
			}
		}
	}

	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolMemorySearch(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Query string `json:"query"`
		Type  string `json:"type"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_memory_search: %v", err))
	}

	filterType := strings.ToLower(strings.TrimSpace(args.Type))
	if filterType != "" && !memory.ValidEntryType(memory.EntryType(filterType)) {
		return toolError(fmt.Sprintf("Ungültiger Memory-Typ %q (erlaubt: adr, convention, gotcha, api_contract, infra, snippet).", args.Type))
	}

	entries := s.memStore.Search(s.workspaceID, args.Query, filterType)
	if len(entries) == 0 {
		return toolSuccess(fmt.Sprintf("Keine Einträge im Langzeit-Speicher für Workspace `%s` gefunden.", s.workspaceID))
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "# Langzeit-Speicher (%d Treffer)\n", len(entries))
	for _, e := range entries {
		pinMarker := ""
		if e.Pinned {
			pinMarker = " [PINNED]"
		}
		fmt.Fprintf(&sb, "\n## [%s]%s %s (`%s`)\n", strings.ToUpper(string(e.Type)), pinMarker, e.Title, e.ID)
		if len(e.Tags) > 0 {
			fmt.Fprintf(&sb, "- **Tags:** %s\n", strings.Join(e.Tags, ", "))
		}
		if !e.UpdatedAt.IsZero() {
			fmt.Fprintf(&sb, "- **Aktualisiert:** `%s`\n", e.UpdatedAt.UTC().Format(time.RFC3339))
		}
		sb.WriteString(e.Content)
		sb.WriteByte('\n')
	}

	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolMemorySave(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Type    string   `json:"type"`
		Title   string   `json:"title"`
		Content string   `json:"content"`
		Tags    []string `json:"tags"`
		Pinned  bool     `json:"pinned"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_memory_save: %v", err))
	}

	rawType := strings.ToLower(strings.TrimSpace(args.Type))
	if rawType == "" {
		return toolError("Parameter 'type' ist erforderlich (adr, convention, gotcha, api_contract, infra, snippet).")
	}
	entryType := memory.EntryType(rawType)
	if !memory.ValidEntryType(entryType) {
		return toolError(fmt.Sprintf("Ungültiger Memory-Typ %q (erlaubt: adr, convention, gotcha, api_contract, infra, snippet).", args.Type))
	}

	title := strings.TrimSpace(args.Title)
	if title == "" {
		return toolError("Parameter 'title' ist erforderlich.")
	}
	content := strings.TrimSpace(args.Content)
	if content == "" {
		return toolError("Parameter 'content' ist erforderlich.")
	}

	created, err := s.memStore.Create(s.workspaceID, memory.Entry{
		Type:    entryType,
		Title:   title,
		Content: content,
		Tags:    args.Tags,
		Pinned:  args.Pinned,
		Source:  "mcp",
	})
	if err != nil {
		return toolError(fmt.Sprintf("Memory-Eintrag konnte nicht gespeichert werden: %v", err))
	}

	syncedPath := ""
	if s.workspacePath != "" && !isProtectedPath(s.workspacePath) {
		if err := s.memStore.SyncToMarkdown(s.workspaceID, s.workspacePath); err != nil {
			return toolError(fmt.Sprintf("Eintrag gespeichert (%s), aber Sync nach .agent/memory.md fehlgeschlagen: %v", created.ID, err))
		}
		syncedPath = config.MemoryFilePath(s.workspacePath)
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "Langzeit-Speicher aktualisiert:\n")
	fmt.Fprintf(&sb, "- **ID:** `%s`\n", created.ID)
	fmt.Fprintf(&sb, "- **Typ:** `%s`\n", created.Type)
	fmt.Fprintf(&sb, "- **Titel:** %s\n", created.Title)
	fmt.Fprintf(&sb, "- **Pinned:** %t\n", created.Pinned)
	if len(created.Tags) > 0 {
		fmt.Fprintf(&sb, "- **Tags:** %s\n", strings.Join(created.Tags, ", "))
	}
	if syncedPath != "" {
		fmt.Fprintf(&sb, "- **Synchronisiert:** `%s`\n", syncedPath)
	}
	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolHandoffLatest() callToolResult {
	if rec, ok := s.handoffStore.Latest(s.workspaceID); ok {
		if strings.TrimSpace(rec.Markdown) != "" {
			return toolSuccess(strings.TrimSpace(rec.Markdown))
		}
		if strings.TrimSpace(rec.ResumePrompt) != "" {
			return toolSuccess(strings.TrimSpace(rec.ResumePrompt))
		}
		return toolSuccess(fmt.Sprintf("# Session-Handoff: %s\n\n%s", rec.Title, rec.Summary))
	}

	// Fallback: check <workspacePath>/.agent/HANDOFF.md (with graceful legacy .agents/HANDOFF.md fallback)
	if s.workspacePath != "" && !isProtectedPath(s.workspacePath) {
		for _, handoffPath := range []string{
			filepath.Join(s.workspacePath, ".agent", "HANDOFF.md"),
			filepath.Join(s.workspacePath, ".agents", "HANDOFF.md"),
		} {
			if isProtectedPath(handoffPath) {
				continue
			}
			if raw, err := os.ReadFile(handoffPath); err == nil {
				if content := strings.TrimSpace(string(raw)); content != "" {
					return toolSuccess(content)
				}
			}
		}
	}

	return toolSuccess(fmt.Sprintf("Kein Session-Handoff für Workspace `%s` vorhanden.", s.workspaceID))
}

func (s *Server) toolTasksList(rawArgs json.RawMessage) callToolResult {
	var args struct {
		Status string `json:"status"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_tasks_list: %v", err))
	}

	filterStatus := strings.ToLower(strings.TrimSpace(args.Status))
	if filterStatus != "" && !isValidTaskStatus(filterStatus) {
		return toolError(fmt.Sprintf("Ungültiger Task-Status %q (erlaubt: backlog, in_progress, review, done).", args.Status))
	}

	all := s.taskStore.List(s.workspaceID)
	filtered := make([]tasks.Task, 0, len(all))
	for _, t := range all {
		if filterStatus != "" && string(t.Status) != filterStatus {
			continue
		}
		filtered = append(filtered, t)
	}

	if len(filtered) == 0 {
		if filterStatus != "" {
			return toolSuccess(fmt.Sprintf("Keine Aufgaben mit Status `%s` im Workspace `%s` gefunden.", filterStatus, s.workspaceID))
		}
		return toolSuccess(fmt.Sprintf("Keine Aufgaben im Task-Board für Workspace `%s` vorhanden.", s.workspaceID))
	}

	var sb strings.Builder
	fmt.Fprintf(&sb, "# Kanban-Task-Board (%d Aufgabe(n))\n", len(filtered))
	for _, t := range filtered {
		fmt.Fprintf(&sb, "\n- **`%s`** [%s | %s] **%s**", t.ID, t.Status, t.Priority, t.Title)
		if t.TargetLayer != "" {
			fmt.Fprintf(&sb, " (Layer: `%s`)", t.TargetLayer)
		}
		sb.WriteByte('\n')
		if len(t.Tags) > 0 {
			fmt.Fprintf(&sb, "  Tags: %s\n", strings.Join(t.Tags, ", "))
		}
		if strings.TrimSpace(t.Description) != "" {
			fmt.Fprintf(&sb, "  %s\n", strings.TrimSpace(t.Description))
		}
	}
	return toolSuccess(strings.TrimSpace(sb.String()))
}

func (s *Server) toolTaskUpdate(rawArgs json.RawMessage) callToolResult {
	var args struct {
		TaskID   string `json:"taskId"`
		Status   string `json:"status"`
		Priority string `json:"priority"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_task_update: %v", err))
	}

	taskID := strings.TrimSpace(args.TaskID)
	if taskID == "" {
		return toolError("Parameter 'taskId' ist erforderlich.")
	}

	var patch tasks.TaskPatch
	hasChange := false

	if stRaw := strings.ToLower(strings.TrimSpace(args.Status)); stRaw != "" {
		st := tasks.Status(stRaw)
		patch.Status = &st
		hasChange = true
	}
	if prRaw := strings.ToLower(strings.TrimSpace(args.Priority)); prRaw != "" {
		pr := tasks.Priority(prRaw)
		patch.Priority = &pr
		hasChange = true
	}
	if !hasChange {
		return toolError("Mindestens 'status' oder 'priority' muss angegeben werden.")
	}

	updated, err := s.taskStore.Update(s.workspaceID, taskID, patch)
	if err != nil {
		return toolError(fmt.Sprintf("Aufgabe konnte nicht aktualisiert werden: %v", err))
	}

	var sb strings.Builder
	sb.WriteString("Aufgabe aktualisiert:\n")
	fmt.Fprintf(&sb, "- **ID:** `%s`\n", updated.ID)
	fmt.Fprintf(&sb, "- **Titel:** %s\n", updated.Title)
	fmt.Fprintf(&sb, "- **Status:** `%s`\n", updated.Status)
	fmt.Fprintf(&sb, "- **Priorität:** `%s`\n", updated.Priority)
	fmt.Fprintf(&sb, "- **Aktualisiert:** `%s`\n", updated.UpdatedAt.UTC().Format(time.RFC3339))
	return toolSuccess(strings.TrimSpace(sb.String()))
}
