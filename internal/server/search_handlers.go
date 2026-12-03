package server

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codegraph"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

const (
	defaultSearchPerGroup = 6
	defaultSearchCap      = 40
	maxSearchGraphBytes   = 8 << 20 // 8 MiB safety guard when reading prebuilt graph.json
	globalSearchBudget    = 300 * time.Millisecond
)

// GlobalSearchResult is a unified search hit returned by GET /api/search.
// It carries both Type/LayerID (REST contract) and Kind/WorkspaceName/QueryParams (Command Palette contract).
type GlobalSearchResult struct {
	Type          string            `json:"type"`
	Kind          string            `json:"kind"`
	ID            string            `json:"id"`
	WorkspaceID   string            `json:"workspaceId,omitempty"`
	WorkspaceName string            `json:"workspaceName,omitempty"`
	LayerID       string            `json:"layerId,omitempty"`
	Title         string            `json:"title"`
	Subtitle      string            `json:"subtitle,omitempty"`
	Route         string            `json:"route"`
	QueryParams   map[string]string `json:"queryParams,omitempty"`
	Badge         string            `json:"badge,omitempty"`
	Score         int               `json:"score"`
}

// GlobalSearchResponse wraps ranked cross-domain hits from GET /api/search.
type GlobalSearchResponse struct {
	Query        string               `json:"query"`
	WorkspaceID  string               `json:"workspaceId,omitempty"`
	TookMs       int64                `json:"tookMs"`
	DurationMs   int64                `json:"durationMs"`
	Total        int                  `json:"total"`
	Results      []GlobalSearchResult `json:"results"`
	Hits         []GlobalSearchResult `json:"hits"`
	CountsByKind map[string]int       `json:"countsByKind"`
}

func (s *Server) handleGlobalSearch(w http.ResponseWriter, r *http.Request) {
	started := time.Now()
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	wsFilter := strings.TrimSpace(r.URL.Query().Get("workspaceId"))
	typeSet := parseSearchTypes(r.URL.Query().Get("types"))

	overallCap := defaultSearchCap
	perGroup := defaultSearchPerGroup
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if n, err := strconv.Atoi(rawLimit); err == nil && n > 0 {
			if n > defaultSearchCap {
				n = defaultSearchCap
			}
			overallCap = n
			if len(typeSet) == 1 {
				perGroup = overallCap
			} else if perGroup > overallCap {
				perGroup = overallCap
			}
		}
	} else if len(typeSet) == 1 {
		perGroup = overallCap
	}

	if q == "" {
		writeJSON(w, http.StatusOK, GlobalSearchResponse{
			Query:        "",
			WorkspaceID:  wsFilter,
			TookMs:       0,
			DurationMs:   0,
			Total:        0,
			Results:      []GlobalSearchResult{},
			Hits:         []GlobalSearchResult{},
			CountsByKind: map[string]int{},
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), globalSearchBudget)
	defer cancel()

	qLower := strings.ToLower(q)
	tokens := tokenizeSearchQuery(qLower)

	wantType := func(t string) bool {
		if len(typeSet) == 0 {
			return true
		}
		return typeSet[t]
	}

	allWorkspaces := []config.Workspace{}
	if s.deps.Store != nil {
		allWorkspaces = s.deps.Store.ListWorkspaces()
	}
	targetWorkspaces := make([]config.Workspace, 0, len(allWorkspaces))
	for _, ws := range allWorkspaces {
		if wsFilter != "" && ws.ID != wsFilter {
			continue
		}
		targetWorkspaces = append(targetWorkspaces, ws)
	}

	groups := make(map[string][]GlobalSearchResult)
	addHit := func(hit GlobalSearchResult) {
		if hit.Score <= 0 {
			return
		}
		if hit.Kind == "" {
			hit.Kind = hit.Type
		}
		groups[hit.Type] = append(groups[hit.Type], hit)
	}

	// 1. Workspaces & Layers
	if wantType("workspace") && ctx.Err() == nil {
		for _, ws := range targetWorkspaces {
			bestScore := scoreSearchMatch(qLower, tokens, ws.Name, ws.Group, ws.Path, ws.ID)
			matchedLayerID := ""
			matchedLayerName := ""
			for _, layer := range ws.Layers {
				lScore := scoreSearchMatch(qLower, tokens, layer.Name, layer.ID, layer.Role)
				if lScore > bestScore {
					bestScore = lScore
					matchedLayerID = layer.ID
					matchedLayerName = layer.Name
				}
			}
			if bestScore <= 0 {
				continue
			}
			subtitle := ws.Path
			if matchedLayerName != "" {
				subtitle = fmt.Sprintf("Layer %s · %s", matchedLayerName, ws.Path)
			} else if ws.Group != "" {
				subtitle = fmt.Sprintf("%s · %s", ws.Group, ws.Path)
			}
			badge := ws.Group
			if badge == "" {
				if len(ws.Layers) > 0 {
					badge = fmt.Sprintf("%d Layer", len(ws.Layers))
				} else {
					badge = "Workspace"
				}
			}
			addHit(GlobalSearchResult{
				Type:          "workspace",
				Kind:          "workspace",
				ID:            ws.ID,
				WorkspaceID:   ws.ID,
				WorkspaceName: ws.Name,
				LayerID:       matchedLayerID,
				Title:         ws.Name,
				Subtitle:      subtitle,
				Route:         "/cockpit",
				Badge:         badge,
				Score:         bestScore,
			})
		}
	}

	// 2. Tasks
	if wantType("task") && s.deps.Tasks != nil && ctx.Err() == nil {
		for _, ws := range targetWorkspaces {
			if ctx.Err() != nil {
				break
			}
			for _, task := range s.deps.Tasks.List(ws.ID) {
				issueStr := ""
				if task.GitHubIssue > 0 {
					issueStr = fmt.Sprintf("#%d", task.GitHubIssue)
				}
				score := scoreSearchMatch(
					qLower,
					tokens,
					task.Title,
					task.Description,
					task.TargetLayer,
					strings.Join(task.Tags, " "),
					task.Branch,
					issueStr,
					string(task.Status),
				)
				if score <= 0 {
					continue
				}
				subtitleParts := []string{ws.Name}
				if task.TargetLayer != "" {
					subtitleParts = append(subtitleParts, task.TargetLayer)
				}
				if desc := compactSearchSnippet(task.Description, 90); desc != "" {
					subtitleParts = append(subtitleParts, desc)
				}
				addHit(GlobalSearchResult{
					Type:          "task",
					Kind:          "task",
					ID:            task.ID,
					WorkspaceID:   ws.ID,
					WorkspaceName: ws.Name,
					LayerID:       task.TargetLayer,
					Title:         task.Title,
					Subtitle:      strings.Join(subtitleParts, " · "),
					Route:         "/tasks",
					Badge:         string(task.Status),
					Score:         score,
				})
			}
		}
	}

	// 3. Pipeline Runs
	if wantType("pipeline") && s.deps.Pipeline != nil && ctx.Err() == nil {
		for _, ws := range targetWorkspaces {
			if ctx.Err() != nil {
				break
			}
			for _, run := range s.deps.Pipeline.ListRuns(ws.ID) {
				if run == nil {
					continue
				}
				var layerText []string
				for _, lid := range run.LayerOrder {
					layerText = append(layerText, lid)
					if le := run.Layers[lid]; le != nil {
						if le.LayerName != "" {
							layerText = append(layerText, le.LayerName)
						}
						if le.Summary != "" {
							layerText = append(layerText, le.Summary)
						}
					}
				}
				score := scoreSearchMatch(
					qLower,
					tokens,
					run.Ticket,
					run.ID,
					run.StartLayer,
					string(run.Status),
					strings.Join(layerText, " "),
				)
				if score <= 0 {
					continue
				}
				title := compactSearchSnippet(run.Ticket, 88)
				if title == "" {
					title = "Pipeline " + run.ID
				}
				subtitle := fmt.Sprintf("%s · %s", ws.Name, run.ID)
				if len(run.LayerOrder) > 0 {
					subtitle = fmt.Sprintf("%s · %s · %d Layer", ws.Name, run.ID, len(run.LayerOrder))
				}
				addHit(GlobalSearchResult{
					Type:          "pipeline",
					Kind:          "pipeline",
					ID:            run.ID,
					WorkspaceID:   ws.ID,
					WorkspaceName: ws.Name,
					LayerID:       run.StartLayer,
					Title:         title,
					Subtitle:      subtitle,
					Route:         "/pipelines",
					Badge:         string(run.Status),
					Score:         score,
				})
			}
		}
	}

	// 4. Workspace Subagents + Builtin Subagent Catalog
	if wantType("agent") && ctx.Err() == nil {
		seenAgentKey := make(map[string]bool)
		for _, ws := range targetWorkspaces {
			if ctx.Err() != nil {
				break
			}
			agents, err := config.ListSubagents(ws.Path)
			if err != nil {
				continue
			}
			for _, ag := range agents {
				id := strings.TrimSuffix(ag.Name, ".md")
				title := id
				desc := ""
				category := ""
				tags := ""
				badge := "Agent"
				if ag.Spec != nil {
					if ag.Spec.ID != "" {
						id = ag.Spec.ID
					}
					if ag.Spec.Title != "" {
						title = ag.Spec.Title
					}
					desc = ag.Spec.Description
					category = ag.Spec.Category
					tags = strings.Join(ag.Spec.Tags, " ")
					if ag.Spec.Tier != "" {
						badge = ag.Spec.Tier
					} else if category != "" {
						badge = category
					}
				}
				score := scoreSearchMatch(qLower, tokens, title, id, ag.Name, desc, category, tags)
				if score <= 0 {
					continue
				}
				seenAgentKey[strings.ToLower(id)] = true
				subtitle := ws.Name
				if sn := compactSearchSnippet(desc, 90); sn != "" {
					subtitle = ws.Name + " · " + sn
				}
				addHit(GlobalSearchResult{
					Type:          "agent",
					Kind:          "agent",
					ID:            ws.ID + ":" + id,
					WorkspaceID:   ws.ID,
					WorkspaceName: ws.Name,
					Title:         title,
					Subtitle:      subtitle,
					Route:         "/agents",
					Badge:         badge,
					Score:         score,
				})
			}
		}

		for _, tpl := range config.BuiltinSubagentCatalog() {
			if ctx.Err() != nil {
				break
			}
			if seenAgentKey[strings.ToLower(tpl.ID)] {
				continue
			}
			score := scoreSearchMatch(
				qLower,
				tokens,
				tpl.Title,
				tpl.ID,
				tpl.Description,
				tpl.Category,
				strings.Join(tpl.Tags, " "),
			)
			if score <= 0 {
				continue
			}
			badge := tpl.Category
			if badge == "" {
				badge = "Built-in"
			}
			addHit(GlobalSearchResult{
				Type:     "agent",
				Kind:     "agent",
				ID:       tpl.ID,
				Title:    tpl.Title,
				Subtitle: compactSearchSnippet(tpl.Description, 100),
				Route:    "/agents",
				Badge:    badge,
				Score:    score,
			})
		}
	}

	// 5. Saved & Built-in Templates (DXStore)
	if wantType("template") && ctx.Err() == nil {
		for _, tpl := range s.getDXStore().ListTemplates(wsFilter) {
			score := scoreSearchMatch(
				qLower,
				tokens,
				tpl.Title,
				tpl.Description,
				tpl.Category,
				tpl.Prompt,
				tpl.Kind,
				tpl.ID,
			)
			if score <= 0 {
				continue
			}
			badge := tpl.Category
			if badge == "" {
				badge = tpl.Kind
			}
			subtitle := compactSearchSnippet(tpl.Description, 100)
			if subtitle == "" {
				subtitle = compactSearchSnippet(tpl.Prompt, 100)
			}
			addHit(GlobalSearchResult{
				Type:        "template",
				Kind:        "template",
				ID:          tpl.ID,
				WorkspaceID: tpl.WorkspaceID,
				Title:       tpl.Title,
				Subtitle:    subtitle,
				Route:       "/mission-control",
				Badge:       badge,
				Score:       score,
			})
		}
	}

	// 6. Long-Term Memory
	if wantType("memory") && s.deps.Memory != nil && ctx.Err() == nil {
		for _, ws := range targetWorkspaces {
			if ctx.Err() != nil {
				break
			}
			entries := s.deps.Memory.Search(ws.ID, q, "")
			for _, entry := range entries {
				score := scoreSearchMatch(
					qLower,
					tokens,
					entry.Title,
					entry.Content,
					strings.Join(entry.Tags, " "),
					string(entry.Type),
				)
				if score <= 0 {
					score = 35 // Memory.Search matched via token normalization
				}
				if entry.Pinned {
					score += 5
				}
				subtitle := ws.Name
				if sn := compactSearchSnippet(entry.Content, 90); sn != "" {
					subtitle = ws.Name + " · " + sn
				}
				addHit(GlobalSearchResult{
					Type:          "memory",
					Kind:          "memory",
					ID:            entry.ID,
					WorkspaceID:   ws.ID,
					WorkspaceName: ws.Name,
					Title:         entry.Title,
					Subtitle:      subtitle,
					Route:         "/memory",
					Badge:         string(entry.Type),
					Score:         score,
				})
			}
		}
	}

	// 7. Hot / Already-Built CodeGraph Symbols, Routes & Files (NEVER trigger cold BuildGraph on keystroke)
	wantGraph := wantType("symbol") || wantType("route") || wantType("file")
	if wantGraph && s.deps.GraphEngine != nil && ctx.Err() == nil {
		searchedRoots := make(map[string]bool)
		searchGraphRoot := func(ws config.Workspace, layerID, rootPath string) {
			if ctx.Err() != nil || strings.TrimSpace(rootPath) == "" {
				return
			}
			cleanRoot := filepath.Clean(rootPath)
			if searchedRoots[cleanRoot] {
				return
			}
			searchedRoots[cleanRoot] = true

			g := s.loadPrebuiltGraphOnly(cleanRoot)
			if g == nil {
				return
			}
			for _, node := range g.Nodes {
				if ctx.Err() != nil {
					return
				}
				switch node.Kind {
				case "route":
					if !wantType("route") {
						continue
					}
					score := scoreSearchMatch(qLower, tokens, node.Label, node.ID, node.File, strings.Join(node.Symbols, " "))
					if score <= 0 {
						continue
					}
					sub := ws.Name
					if node.File != "" {
						sub = fmt.Sprintf("%s · %s", ws.Name, node.File)
						if node.Line > 0 {
							sub = fmt.Sprintf("%s:%d", sub, node.Line)
						}
					}
					addHit(GlobalSearchResult{
						Type:          "route",
						Kind:          "route",
						ID:            ws.ID + ":" + node.ID,
						WorkspaceID:   ws.ID,
						WorkspaceName: ws.Name,
						LayerID:       layerID,
						Title:         node.Label,
						Subtitle:      sub,
						Route:         "/graph",
						Badge:         "Route",
						Score:         score,
					})

				case "symbol":
					if !wantType("symbol") {
						continue
					}
					score := scoreSearchMatch(qLower, tokens, node.Label, node.ID, node.File)
					if score <= 0 {
						continue
					}
					sub := ws.Name
					if node.File != "" {
						sub = fmt.Sprintf("%s · %s", ws.Name, node.File)
					}
					addHit(GlobalSearchResult{
						Type:          "symbol",
						Kind:          "symbol",
						ID:            ws.ID + ":" + node.ID,
						WorkspaceID:   ws.ID,
						WorkspaceName: ws.Name,
						LayerID:       layerID,
						Title:         node.Label,
						Subtitle:      sub,
						Route:         "/graph",
						Badge:         "Symbol",
						Score:         score,
					})

				default:
					if wantType("file") {
						fileScore := scoreSearchMatch(qLower, tokens, node.Label, node.File, node.Subsystem)
						if fileScore > 0 {
							filePath := node.File
							if filePath == "" {
								filePath = node.ID
							}
							badge := node.Language
							if badge == "" {
								badge = node.Kind
							}
							qp := map[string]string{}
							if node.File != "" {
								qp["file"] = node.File
							}
							addHit(GlobalSearchResult{
								Type:          "file",
								Kind:          "file",
								ID:            ws.ID + ":" + node.ID,
								WorkspaceID:   ws.ID,
								WorkspaceName: ws.Name,
								LayerID:       layerID,
								Title:         node.Label,
								Subtitle:      fmt.Sprintf("%s · %s", ws.Name, filePath),
								Route:         "/code",
								QueryParams:   qp,
								Badge:         badge,
								Score:         fileScore,
							})
						}
					}
					if wantType("symbol") {
						if len(node.SymbolDefs) > 0 {
							for _, sd := range node.SymbolDefs {
								if ctx.Err() != nil {
									return
								}
								symScore := scoreSearchMatch(qLower, tokens, sd.Name, sd.Kind, node.File)
								if symScore <= 0 {
									continue
								}
								sub := fmt.Sprintf("%s · %s", ws.Name, node.File)
								if sd.Line > 0 && node.File != "" {
									sub = fmt.Sprintf("%s · %s:%d", ws.Name, node.File, sd.Line)
								}
								badge := sd.Kind
								if badge == "" {
									badge = "Symbol"
								}
								addHit(GlobalSearchResult{
									Type:          "symbol",
									Kind:          "symbol",
									ID:            fmt.Sprintf("%s:%s#%s", ws.ID, node.File, sd.Name),
									WorkspaceID:   ws.ID,
									WorkspaceName: ws.Name,
									LayerID:       layerID,
									Title:         sd.Name,
									Subtitle:      sub,
									Route:         "/graph",
									Badge:         badge,
									Score:         symScore,
								})
							}
						} else if len(node.Symbols) > 0 {
							for _, sym := range node.Symbols {
								if ctx.Err() != nil {
									return
								}
								symScore := scoreSearchMatch(qLower, tokens, sym, node.File)
								if symScore <= 0 {
									continue
								}
								addHit(GlobalSearchResult{
									Type:          "symbol",
									Kind:          "symbol",
									ID:            fmt.Sprintf("%s:%s#%s", ws.ID, node.File, sym),
									WorkspaceID:   ws.ID,
									WorkspaceName: ws.Name,
									LayerID:       layerID,
									Title:         sym,
									Subtitle:      fmt.Sprintf("%s · %s", ws.Name, node.File),
									Route:         "/graph",
									Badge:         "Symbol",
									Score:         symScore,
								})
							}
						}
					}
				}
			}
		}

		for _, ws := range targetWorkspaces {
			if ctx.Err() != nil {
				break
			}
			searchGraphRoot(ws, "", ws.Path)
			for _, layer := range ws.Layers {
				if ctx.Err() != nil {
					break
				}
				resolved := resolveWorkspaceLayerPath(ws.Path, layer.Path)
				if resolved != "" && filepath.Clean(resolved) != filepath.Clean(ws.Path) {
					searchGraphRoot(ws, layer.ID, resolved)
				}
			}
		}
	}

	// Trim each group to top perGroup matches, then merge and rank globally.
	merged := make([]GlobalSearchResult, 0, overallCap)
	for _, list := range groups {
		sortSearchResults(list)
		if len(list) > perGroup {
			list = list[:perGroup]
		}
		merged = append(merged, list...)
	}
	sortSearchResults(merged)
	if len(merged) > overallCap {
		merged = merged[:overallCap]
	}

	countsByKind := make(map[string]int, len(groups))
	for _, item := range merged {
		countsByKind[item.Type]++
	}

	tookMs := time.Since(started).Milliseconds()
	writeJSON(w, http.StatusOK, GlobalSearchResponse{
		Query:        q,
		WorkspaceID:  wsFilter,
		TookMs:       tookMs,
		DurationMs:   tookMs,
		Total:        len(merged),
		Results:      merged,
		Hits:         merged,
		CountsByKind: countsByKind,
	})
}

// loadPrebuiltGraphOnly returns a CodeGraphSummary via the hot GraphEngine cache ONLY when
// .zenit-graph/graph.json already exists on disk, ensuring search keystrokes never trigger a cold BuildGraph scan.
func (s *Server) loadPrebuiltGraphOnly(rootPath string) *codegraph.CodeGraphSummary {
	if s.deps.GraphEngine == nil || strings.TrimSpace(rootPath) == "" {
		return nil
	}
	graphFile := filepath.Join(rootPath, ".zenit-graph", "graph.json")
	info, err := os.Stat(graphFile)
	if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxSearchGraphBytes {
		return nil
	}
	g, err := s.deps.GraphEngine.Get(rootPath)
	if err != nil {
		return nil
	}
	return g
}

func parseSearchTypes(raw string) map[string]bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	out := make(map[string]bool)
	for _, part := range strings.Split(raw, ",") {
		t := strings.ToLower(strings.TrimSpace(part))
		if t == "" {
			continue
		}
		if t == "subagent" || t == "agents" {
			t = "agent"
		}
		out[t] = true
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func tokenizeSearchQuery(qLower string) []string {
	fields := strings.FieldsFunc(qLower, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == ',' || r == ';'
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

func scoreSearchMatch(qLower string, tokens []string, primary string, secondary ...string) int {
	pLower := strings.ToLower(strings.TrimSpace(primary))
	if pLower != "" {
		if pLower == qLower {
			return 100
		}
		if strings.HasPrefix(pLower, qLower) {
			return 88
		}
		if strings.Contains(pLower, qLower) {
			return 74
		}
		if len(tokens) > 1 && containsAllTokens(pLower, tokens) {
			return 64
		}
	}

	best := 0
	for _, s := range secondary {
		sLower := strings.ToLower(strings.TrimSpace(s))
		if sLower == "" {
			continue
		}
		if sLower == qLower {
			if best < 62 {
				best = 62
			}
		} else if strings.HasPrefix(sLower, qLower) {
			if best < 56 {
				best = 56
			}
		} else if strings.Contains(sLower, qLower) {
			if best < 46 {
				best = 46
			}
		}
	}
	if best > 0 {
		return best
	}

	if len(tokens) > 1 {
		var combined strings.Builder
		combined.WriteString(pLower)
		for _, s := range secondary {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				combined.WriteByte(' ')
				combined.WriteString(strings.ToLower(trimmed))
			}
		}
		haystack := combined.String()
		if containsAllTokens(haystack, tokens) {
			return 36
		}
	}
	return 0
}

func containsAllTokens(haystack string, tokens []string) bool {
	for _, tok := range tokens {
		if !strings.Contains(haystack, tok) {
			return false
		}
	}
	return len(tokens) > 0
}

func compactSearchSnippet(s string, maxRunes int) string {
	cleaned := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if cleaned == "" {
		return ""
	}
	runes := []rune(cleaned)
	if len(runes) <= maxRunes {
		return cleaned
	}
	if maxRunes <= 1 {
		return string(runes[:maxRunes])
	}
	return strings.TrimRight(string(runes[:maxRunes-1]), " ") + "…"
}

func searchTypePriority(t string) int {
	switch t {
	case "workspace":
		return 0
	case "task":
		return 1
	case "pipeline":
		return 2
	case "agent":
		return 3
	case "template":
		return 4
	case "memory":
		return 5
	case "route":
		return 6
	case "symbol":
		return 7
	case "file":
		return 8
	default:
		return 9
	}
}

func sortSearchResults(items []GlobalSearchResult) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Score != items[j].Score {
			return items[i].Score > items[j].Score
		}
		pi, pj := searchTypePriority(items[i].Type), searchTypePriority(items[j].Type)
		if pi != pj {
			return pi < pj
		}
		return strings.ToLower(items[i].Title) < strings.ToLower(items[j].Title)
	})
}
