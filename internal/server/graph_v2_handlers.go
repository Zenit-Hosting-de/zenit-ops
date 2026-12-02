package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

// --- v1.4.0: Graph Engine v2 (Analytics, Impact, Context Packer, Symbol Lookup, Watcher & Federated Graph) ---

var errGraphLayerNotFound = errors.New("layer not found")

// graphEngine returns the configured hot Graph Engine or a temporary fallback engine for minimal tests.
func (s *Server) graphEngine() *codegraph.Engine {
	if s.deps.GraphEngine != nil {
		return s.deps.GraphEngine
	}
	return codegraph.NewEngine(s.deps.Store, s.deps.Bus)
}

// loadWorkspaceGraph resolves the workspace root (or requested layer path), enforces protected path checks,
// and fetches the Code Knowledge Graph through the hot Graph Engine.
func (s *Server) loadWorkspaceGraph(ws config.Workspace, layerID string) (*codegraph.CodeGraphSummary, string, error) {
	trimmedLayer := strings.TrimSpace(layerID)
	repoPath := strings.TrimSpace(ws.Path)
	if trimmedLayer != "" {
		layer, found := findLayer(ws, trimmedLayer)
		if !found {
			return nil, "", fmt.Errorf("%w: %s", errGraphLayerNotFound, trimmedLayer)
		}
		repoPath = resolveWorkspaceLayerPath(ws.Path, layer.Path)
	}

	if strings.TrimSpace(repoPath) == "" {
		return nil, "", errors.New("workspace path is empty")
	}
	if config.IsProtectedPath(repoPath) {
		return nil, "", config.ErrProtectedPath
	}

	g, err := s.graphEngine().Get(repoPath)
	if err != nil {
		return nil, repoPath, err
	}
	return g, repoPath, nil
}

func writeGraphLoadErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errGraphLayerNotFound):
		writeErr(w, http.StatusNotFound, err.Error())
	case errors.Is(err, config.ErrProtectedPath):
		writeErr(w, http.StatusForbidden, err.Error())
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

// ensureGraphAnalytics returns cached analytics when present or computes them on a shallow copy
// so concurrent callers never race on cached Engine graph slices.
func ensureGraphAnalytics(g *codegraph.CodeGraphSummary, repoPath string) *codegraph.GraphAnalytics {
	if g == nil {
		return codegraph.AnalyzeArchitecture(nil, nil, nil)
	}
	if g.Analytics != nil {
		return g.Analytics
	}

	cp := *g
	if len(g.Nodes) > 0 {
		cp.Nodes = make([]codegraph.GraphNode, len(g.Nodes))
		copy(cp.Nodes, g.Nodes)
	}
	if len(g.Edges) > 0 {
		cp.Edges = make([]codegraph.GraphEdge, len(g.Edges))
		copy(cp.Edges, g.Edges)
	}
	if len(g.GodNodes) > 0 {
		cp.GodNodes = make([]codegraph.GraphNode, len(g.GodNodes))
		copy(cp.GodNodes, g.GodNodes)
	}

	intel := codegraph.CollectGitIntel(repoPath, 0)
	hotspots, coChanges := codegraph.ApplyGitIntel(&cp, intel)
	return codegraph.AnalyzeArchitecture(&cp, hotspots, coChanges)
}

func (s *Server) handleGraphAnalytics(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	g, repoPath, err := s.loadWorkspaceGraph(ws, r.URL.Query().Get("layer"))
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	analytics := ensureGraphAnalytics(g, repoPath)
	writeJSON(w, http.StatusOK, analytics)
}

func (s *Server) handleGraphImpact(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		Targets    []string `json:"targets"`
		UseGitDiff bool     `json:"useGitDiff"`
		MaxHops    int      `json:"maxHops"`
		Layer      string   `json:"layer"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	layerID := strings.TrimSpace(body.Layer)
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layer"))
	}

	g, repoPath, err := s.loadWorkspaceGraph(ws, layerID)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	if body.UseGitDiff {
		report, diffErr := codegraph.AnalyzeGitDiffImpact(g, repoPath, body.MaxHops)
		if diffErr != nil {
			if errors.Is(diffErr, config.ErrProtectedPath) {
				writeErr(w, http.StatusForbidden, diffErr.Error())
				return
			}
			writeErr(w, http.StatusInternalServerError, diffErr.Error())
			return
		}
		writeJSON(w, http.StatusOK, report)
		return
	}

	targets := make([]string, 0, len(body.Targets))
	for _, t := range body.Targets {
		if trimmed := strings.TrimSpace(t); trimmed != "" {
			targets = append(targets, trimmed)
		}
	}
	if len(targets) == 0 {
		writeErr(w, http.StatusBadRequest, "targets is required when useGitDiff is false")
		return
	}

	report := codegraph.AnalyzeImpact(g, targets, body.MaxHops)
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleGraphContextPack(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var body struct {
		codegraph.ContextPackRequest
		Layer string `json:"layer"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	layerID := strings.TrimSpace(body.Layer)
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layer"))
	}

	g, repoPath, err := s.loadWorkspaceGraph(ws, layerID)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	res := codegraph.PackContext(g, repoPath, body.ContextPackRequest)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGraphSymbolLookup(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeErr(w, http.StatusBadRequest, "query parameter q is required")
		return
	}

	g, _, err := s.loadWorkspaceGraph(ws, r.URL.Query().Get("layer"))
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	res := codegraph.BuildIndex(g).LookupSymbol(q)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleGraphFederated(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	fed, err := codegraph.BuildFederatedGraph(ws, s.graphEngine())
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, fed)
}

func (s *Server) selectMultiProjectWorkspaces(workspaceIDs []string, extraWorkspaceID string) ([]config.Workspace, int, error) {
	if s.deps.Store == nil {
		return nil, http.StatusServiceUnavailable, errors.New("workspace store not configured")
	}

	requested := make([]string, 0, len(workspaceIDs)+1)
	seen := make(map[string]bool, len(workspaceIDs)+1)
	addID := func(raw string) {
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || seen[trimmed] {
			return
		}
		seen[trimmed] = true
		requested = append(requested, trimmed)
	}
	for _, id := range workspaceIDs {
		addID(id)
	}
	addID(extraWorkspaceID)

	if len(requested) == 0 {
		all := s.deps.Store.ListWorkspaces()
		if len(all) == 0 {
			return nil, http.StatusBadRequest, errors.New("no workspaces registered for multi-project graph")
		}
		return all, http.StatusOK, nil
	}

	selected := make([]config.Workspace, 0, len(requested))
	for _, id := range requested {
		ws, ok := s.deps.Store.GetWorkspace(id)
		if !ok {
			return nil, http.StatusNotFound, fmt.Errorf("workspace not found: %s", id)
		}
		selected = append(selected, ws)
	}
	return selected, http.StatusOK, nil
}

func (s *Server) handleMultiProjectGraph(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WorkspaceIDs []string `json:"workspaceIds"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	ids := body.WorkspaceIDs
	if len(ids) == 0 {
		if rawQ := strings.TrimSpace(r.URL.Query().Get("workspaceIds")); rawQ != "" {
			for _, part := range strings.Split(rawQ, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" {
					ids = append(ids, trimmed)
				}
			}
		}
	}

	selected, status, err := s.selectMultiProjectWorkspaces(ids, "")
	if err != nil {
		writeErr(w, status, err.Error())
		return
	}

	fed, err := codegraph.BuildMultiWorkspaceGraph(selected, s.graphEngine())
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, fed)
}

func (s *Server) handleMultiProjectImpact(w http.ResponseWriter, r *http.Request) {
	var body struct {
		WorkspaceIDs []string `json:"workspaceIds"`
		WorkspaceID  string   `json:"workspaceId"`
		Target       string   `json:"target"`
		MaxDepth     int      `json:"maxDepth"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target := strings.TrimSpace(body.Target)
	if target == "" {
		writeErr(w, http.StatusBadRequest, "target is required")
		return
	}

	singleWSID := strings.TrimSpace(body.WorkspaceID)
	if singleWSID == "" && len(body.WorkspaceIDs) == 0 {
		singleWSID = strings.TrimSpace(r.PathValue("id"))
	}

	var fed *codegraph.FederatedGraphSummary
	var err error
	if len(body.WorkspaceIDs) == 0 && singleWSID != "" {
		if s.deps.Store == nil {
			writeErr(w, http.StatusServiceUnavailable, "workspace store not configured")
			return
		}
		ws, ok := s.deps.Store.GetWorkspace(singleWSID)
		if !ok {
			writeErr(w, http.StatusNotFound, "workspace not found")
			return
		}
		fed, err = codegraph.BuildFederatedGraph(ws, s.graphEngine())
	} else {
		selected, status, selErr := s.selectMultiProjectWorkspaces(body.WorkspaceIDs, singleWSID)
		if selErr != nil {
			writeErr(w, status, selErr.Error())
			return
		}
		fed, err = codegraph.BuildMultiWorkspaceGraph(selected, s.graphEngine())
	}
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	report := codegraph.SimulateFederatedImpact(fed, target, body.MaxDepth)
	writeJSON(w, http.StatusOK, report)
}

func (s *Server) handleGraphWatcherStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.graphEngine().WatcherStatus())
}

func (s *Server) handleGraphWatcherToggle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	st := s.graphEngine().SetWatcherEnabled(body.Enabled)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleGraphWatcherSync(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	g, st, err := s.graphEngine().SyncWorkspace(ws)
	if err != nil {
		if errors.Is(err, config.ErrProtectedPath) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status": st,
		"graph":  g,
	})
}

func (s *Server) handleGraphAIRefactor(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.Runner == nil {
		writeErr(w, http.StatusServiceUnavailable, "runner not configured")
		return
	}

	var body struct {
		Focus    string `json:"focus"`
		Layer    string `json:"layer"`
		Provider string `json:"provider"`
		Model    string `json:"model"`
		Effort   string `json:"effort"`
	}
	if err := decodeOptionalJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	layerID := strings.TrimSpace(body.Layer)
	if layerID == "" {
		layerID = strings.TrimSpace(r.URL.Query().Get("layer"))
	}

	g, repoPath, err := s.loadWorkspaceGraph(ws, layerID)
	if err != nil {
		writeGraphLoadErr(w, err)
		return
	}

	analytics := ensureGraphAnalytics(g, repoPath)
	prompt := buildGraphAIRefactorPrompt(ws, layerID, repoPath, g, analytics, body.Focus)
	prov, model, effort := s.resolveAgentProviderDefaults(ws, body.Provider, body.Model, body.Effort)

	scopedWS := ws
	if layerID != "" {
		scopedWS.Path = repoPath
	}

	summary := fmt.Sprintf("Architektur-Refactoring (%s · Health %d/%s)", ws.Name, analytics.HealthScore, analytics.HealthGrade)
	if f := strings.TrimSpace(body.Focus); f != "" {
		if len(f) > 80 {
			f = f[:80] + "…"
		}
		summary = fmt.Sprintf("Architektur-Refactoring: %s", f)
	}

	job, err := s.deps.Runner.EnqueueWithOptions(scopedWS, runner.EnqueueOptions{
		Provider:    prov,
		Model:       model,
		Effort:      effort,
		Mode:        "round",
		Prompt:      prompt,
		AgentName:   "graph-architect",
		LayerID:     layerID,
		TaskSummary: summary,
	})
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}

	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":     job,
		"runtime": s.deps.Runner.State(ws.ID),
	})
}

func buildGraphAIRefactorPrompt(
	ws config.Workspace,
	layerID string,
	repoPath string,
	g *codegraph.CodeGraphSummary,
	analytics *codegraph.GraphAnalytics,
	focus string,
) string {
	var b strings.Builder
	b.WriteString("Du bist der autonome **Architektur-Refactoring-Agent (`graph-architect`)** von Zenit Ops.\n")
	b.WriteString("Verbessere die Code-Architektur gezielt auf Basis der Code-Knowledge-Graph-Analysen (Tarjan SCC, Git-Churn-Hotspots, Subsystem-Kopplung und Architektur-Findings) ohne bestehendes Verhalten zu brechen.\n\n")

	b.WriteString("## Architektur-Überblick\n")
	fmt.Fprintf(&b, "- Workspace: %s (`%s`)\n", ws.Name, repoPath)
	if layerID != "" {
		fmt.Fprintf(&b, "- Layer: `%s`\n", layerID)
	}
	if g != nil {
		fmt.Fprintf(&b, "- Graph-Umfang: %d Dateien, %d Knoten, %d Kanten, %d Subsysteme\n",
			g.FileCount, g.NodeCount, g.EdgeCount, g.SubsystemCount)
	}
	if analytics != nil {
		fmt.Fprintf(&b, "- Health-Score: **%d/100 (Note %s)** · Zyklen: %d · Test-Abdeckungs-Hinweis: %.1f%%\n",
			analytics.HealthScore, analytics.HealthGrade, analytics.CycleCount, analytics.TestCoverageHint)
	}
	if f := strings.TrimSpace(focus); f != "" {
		fmt.Fprintf(&b, "- Schwerpunkt / Nutzerfokus: %s\n", f)
	}

	// 1. Circular dependencies (Tarjan SCC)
	b.WriteString("\n## Zirkuläre Abhängigkeiten (Tarjan SCC)\n")
	if analytics != nil && len(analytics.Cycles) > 0 {
		for i, c := range analytics.Cycles {
			if i >= 8 {
				fmt.Fprintf(&b, "- … (+%d weitere Zyklen)\n", len(analytics.Cycles)-i)
				break
			}
			fmt.Fprintf(&b, "- **[%s · %s]** (%d Knoten): %s\n", c.ID, strings.ToUpper(c.Severity), c.Length, c.Summary)
			if len(c.Nodes) > 0 {
				limit := min(8, len(c.Nodes))
				fmt.Fprintf(&b, "  - Beteiligte Knoten: `%s`\n", strings.Join(c.Nodes[:limit], "`, `"))
			}
		}
	} else {
		b.WriteString("- Keine zirkulären Abhängigkeiten erkannt.\n")
	}

	// 2. Critical / High churn hotspots
	b.WriteString("\n## Kritische & Hohe Änderungs-Hotspots (Git-Churn)\n")
	hotspotListed := 0
	if analytics != nil {
		for _, h := range analytics.Hotspots {
			if h.RiskLevel != "critical" && h.RiskLevel != "high" {
				continue
			}
			fmt.Fprintf(&b, "- **[%s]** `%s` (Subsystem: `%s`, Score: %.1f, %d Commits, %d Autoren, Degree: %d)\n",
				strings.ToUpper(h.RiskLevel), h.File, h.Subsystem, h.HotspotScore, h.CommitCount, h.AuthorCount, h.Degree)
			hotspotListed++
			if hotspotListed >= 8 {
				break
			}
		}
	}
	if hotspotListed == 0 {
		b.WriteString("- Keine kritischen oder hohen Git-Churn-Hotspots erkannt.\n")
	}

	// 3. High-coupling subsystems
	b.WriteString("\n## Stark gekoppelte Subsysteme (Coupling & Instability)\n")
	highCoupled := make([]codegraph.SubsystemMetric, 0)
	if analytics != nil {
		for _, sub := range analytics.Subsystems {
			if sub.AfferentCoupling+sub.EfferentCoupling >= 4 || (sub.AfferentCoupling >= 3 && sub.EfferentCoupling >= 3) {
				highCoupled = append(highCoupled, sub)
			}
		}
		sort.Slice(highCoupled, func(i, j int) bool {
			ci := highCoupled[i].AfferentCoupling + highCoupled[i].EfferentCoupling
			cj := highCoupled[j].AfferentCoupling + highCoupled[j].EfferentCoupling
			if ci != cj {
				return ci > cj
			}
			return highCoupled[i].Name < highCoupled[j].Name
		})
	}
	if len(highCoupled) > 0 {
		for i, sub := range highCoupled {
			if i >= 8 {
				break
			}
			hubInfo := ""
			if sub.TopHub != "" {
				hubInfo = fmt.Sprintf(", Top-Hub: `%s`", sub.TopHub)
			}
			fmt.Fprintf(&b, "- `%s`: Ca=%d, Ce=%d, Instabilität=%.2f, Kohäsion=%.2f, Knoten=%d%s\n",
				sub.Name, sub.AfferentCoupling, sub.EfferentCoupling, sub.Instability, sub.Cohesion, sub.NodeCount, hubInfo)
		}
	} else {
		b.WriteString("- Keine stark gekoppelten Subsysteme über Schwellwert erkannt.\n")
	}

	// 4. Top findings
	b.WriteString("\n## Top Architektur-Findings\n")
	if analytics != nil && len(analytics.Findings) > 0 {
		for i, f := range analytics.Findings {
			if i >= 10 {
				fmt.Fprintf(&b, "- … (+%d weitere Findings)\n", len(analytics.Findings)-i)
				break
			}
			fmt.Fprintf(&b, "- **[%s · %s]** %s — %s\n", strings.ToUpper(f.Severity), f.Category, f.Title, f.Detail)
		}
	} else {
		b.WriteString("- Keine akuten Architektur-Findings gemeldet.\n")
	}

	b.WriteString("\n## Auftrag & strikte Leitplanken\n")
	b.WriteString("1. **Priorisiertes Refactoring**: Löse zuerst zirkuläre Abhängigkeiten (z. B. über saubere Interfaces/Typ-Extraktion), entkopple kritische Hotspots sowie stark gekoppelte Subsysteme und adressiere die wichtigsten Findings.\n")
	b.WriteString("2. **Minimale, sichere Schritte**: Halte öffentliche APIs und Verträge stabil, ergänze fehlende Tests für geänderte Kernpfade und führe die passenden Build-/Test-Kommandos aus.\n")
	b.WriteString("3. **Graph-Verifikation Pflicht**: Prüfe deine Änderungen abschließend mit `zenit_graph_analytics` (Health-Score, Zyklen, Kopplung) und `zenit_graph_diff_impact` (Blast-Radius & betroffene Tests/Routen), um den messbaren Architektur-Fortschritt zu bestätigen.\n")
	b.WriteString("4. **Striktes Schutzgebot**: Bearbeite, erstelle oder lösche **NIEMALS** geschützte Pfade (`.git/`, `.env`, `.access_token`, private Schlüssel) und halte `.agent/` konsistent.\n")
	b.WriteString("5. Fasse die durchgeführten Refactorings, Testergebnisse und die `zenit_graph_analytics`/`zenit_graph_diff_impact`-Verifikation knapp auf Deutsch zusammen.\n")

	return b.String()
}
