package codegraph

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// RenderPromptGraphBlock builds a compact Markdown architecture block (bounded by maxChars) from an existing
// .zenit-graph/graph.json. Returns "" immediately if no graph has been built yet (zero latency penalty).
func RenderPromptGraphBlock(rootPath, query string, maxChars int) string {
	g, err := loadGraphIfExists(rootPath)
	if err != nil || g == nil || g.NodeCount == 0 {
		return ""
	}
	if maxChars <= 0 {
		maxChars = 2000
	}

	var sb strings.Builder
	sb.WriteString("## Code Knowledge Graph (lokaler Architektur-Index)\n")
	if g.Analytics != nil && g.Analytics.HealthGrade != "" {
		sb.WriteString(fmt.Sprintf("- Umfang: %d Dateien, %d Knoten, %d Kanten, %d Subsysteme | Architektur-Note: **%s** (%d/100) (%s)\n",
			g.FileCount, g.NodeCount, g.EdgeCount, g.SubsystemCount,
			g.Analytics.HealthGrade, g.Analytics.HealthScore, g.EstimatedTokenSavings))
	} else {
		sb.WriteString(fmt.Sprintf("- Umfang: %d Dateien, %d Knoten, %d Kanten, %d Subsysteme (%s)\n",
			g.FileCount, g.NodeCount, g.EdgeCount, g.SubsystemCount, g.EstimatedTokenSavings))
	}
	sb.WriteString("- Vollbericht: `.zenit-graph/GRAPH_REPORT.md` (zuerst konsultieren statt Blind-Grep)\n")

	hubs := g.GodNodes
	if g.Analytics != nil && len(g.Analytics.TopPageRank) > 0 {
		hubs = g.Analytics.TopPageRank
	}
	if len(hubs) > 0 {
		sb.WriteString("\n### Zentrale Architektur-Hubs (PageRank)\n")
		limit := min(5, len(hubs))
		for i := 0; i < limit; i++ {
			n := hubs[i]
			syms := formatTopSymbols(n.Symbols, 3)
			meta := fmt.Sprintf("%s, deg=%d", n.Subsystem, n.Degree)
			if n.PageRank > 0 {
				meta = fmt.Sprintf("%s, pr=%.4f, deg=%d", n.Subsystem, n.PageRank, n.Degree)
			}
			if syms != "" {
				sb.WriteString(fmt.Sprintf("- `%s` [%s] — %s\n", n.ID, meta, syms))
			} else {
				sb.WriteString(fmt.Sprintf("- `%s` [%s]\n", n.ID, meta))
			}
		}
	}

	if q := strings.TrimSpace(query); q != "" {
		pack := PackContext(g, rootPath, ContextPackRequest{
			Task:            q,
			MaxTokens:       max(300, maxChars/4),
			MaxFiles:        8,
			IncludeSnippets: false,
			IncludeTests:    true,
		})
		if len(pack.Files) > 0 {
			sb.WriteString("\n### Relevante Dateien zur Aufgabe\n")
			for _, f := range pack.Files {
				syms := formatTopSymbols(f.Symbols, 4)
				if syms != "" {
					sb.WriteString(fmt.Sprintf("- `%s` [%s | %s] — %s\n", f.File, f.Subsystem, f.Reason, syms))
				} else {
					sb.WriteString(fmt.Sprintf("- `%s` [%s | %s]\n", f.File, f.Subsystem, f.Reason))
				}
			}
			if len(pack.RelatedRoutes) > 0 {
				limit := min(6, len(pack.RelatedRoutes))
				sb.WriteString("- **Verwandte Routen:** `" + strings.Join(pack.RelatedRoutes[:limit], "`, `") + "`\n")
			}
			if len(pack.RelatedTests) > 0 {
				limit := min(6, len(pack.RelatedTests))
				sb.WriteString("- **Verwandte Tests:** `" + strings.Join(pack.RelatedTests[:limit], "`, `") + "`\n")
			}
			if len(pack.CoChangeWarnings) > 0 {
				limit := min(4, len(pack.CoChangeWarnings))
				sb.WriteString("- **Co-Change-Warnungen:** " + strings.Join(pack.CoChangeWarnings[:limit], "; ") + "\n")
			}
		} else {
			qr := Query(g, q, 8)
			if len(qr.MatchedNodes) > 0 {
				sb.WriteString("\n### Relevanter Subgraph zur Aufgabe\n")
				for _, n := range qr.MatchedNodes {
					syms := formatTopSymbols(n.Symbols, 4)
					if syms != "" {
						sb.WriteString(fmt.Sprintf("- `%s` (%s, %s): %s\n", n.ID, n.Kind, n.Subsystem, syms))
					} else {
						sb.WriteString(fmt.Sprintf("- `%s` (%s, %s)\n", n.ID, n.Kind, n.Subsystem))
					}
				}
				if len(qr.RelatedEdges) > 0 {
					sb.WriteString("Verbindungen:\n")
					edgeLimit := min(10, len(qr.RelatedEdges))
					for i := 0; i < edgeLimit; i++ {
						e := qr.RelatedEdges[i]
						sb.WriteString(fmt.Sprintf("- `%s` --%s--> `%s`\n", e.From, e.Relation, e.To))
					}
				}
			}
		}
	} else if len(g.Subsystems) > 0 {
		sb.WriteString("\n### Subsysteme\n")
		subLimit := min(8, len(g.Subsystems))
		for i := 0; i < subLimit; i++ {
			s := g.Subsystems[i]
			sb.WriteString(fmt.Sprintf("- `%s` (%d Knoten, %d Kanten)\n", s.Name, s.NodeCount, s.EdgeCount))
		}
	}

	return truncateUTF8(strings.TrimSpace(sb.String()), maxChars)
}

func renderGraphReportMarkdown(g *CodeGraphSummary) string {
	var sb strings.Builder
	sb.WriteString("# Code Knowledge Graph Report (Zenit Ops)\n\n")
	sb.WriteString("> **Anleitung für AI-Coding-Agents:** Konsultiere diesen Architektur-Graph (`GRAPH_REPORT.md` / `graph.json`) **vor** breitflächigem Volltext-Grep. Nutze God Nodes, Subsysteme und Kanten, um gezielt nur die wirklich relevanten Dateien zu lesen.\n\n")
	sb.WriteString("## Übersicht\n")
	sb.WriteString(fmt.Sprintf("- **Repository:** `%s`\n", g.RootPath))
	sb.WriteString(fmt.Sprintf("- **Generiert am:** `%s`\n", g.GeneratedAt.UTC().Format(time.RFC3339)))
	sb.WriteString(fmt.Sprintf("- **Dateien gescannt:** %d\n", g.FileCount))
	sb.WriteString(fmt.Sprintf("- **Knoten:** %d | **Kanten:** %d | **Subsysteme:** %d\n", g.NodeCount, g.EdgeCount, g.SubsystemCount))
	sb.WriteString(fmt.Sprintf("- **Geschätzte Token-Ersparnis:** %s\n", g.EstimatedTokenSavings))

	if g.BuildStats != nil || g.Analytics != nil {
		sb.WriteString("\n## Engine v2 Metriken\n")
		if g.BuildStats != nil {
			incLabel := "nein"
			if g.BuildStats.Incremental {
				incLabel = "ja"
			}
			version := g.BuildStats.EngineVersion
			if version == "" {
				version = "v2.0"
			}
			sb.WriteString(fmt.Sprintf("- **Engine:** `%s` | **Build-Zeit:** %d ms (Inkrementell: %s, Cache-Hit-Rate: %d%%, Worker: %d)\n",
				version, g.BuildStats.DurationMs, incLabel, g.BuildStats.CacheHitRate, g.BuildStats.WorkersUsed))
			if g.BuildStats.GitIntelMs > 0 || g.BuildStats.AnalyticsMs > 0 {
				sb.WriteString(fmt.Sprintf("- **Phasen-Timing:** Git-Intel %d ms | Analytics %d ms\n",
					g.BuildStats.GitIntelMs, g.BuildStats.AnalyticsMs))
			}
		}
		if g.Analytics != nil {
			sb.WriteString(fmt.Sprintf("- **Architektur-Note:** **%s** (%d/100) | **Zyklen:** %d | **Test-Abdeckung (Graph):** %.1f%%\n",
				g.Analytics.HealthGrade, g.Analytics.HealthScore, g.Analytics.CycleCount, g.Analytics.TestCoverageHint))
		}
	}

	if len(g.Languages) > 0 {
		sb.WriteString("\n## Sprachen\n")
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
		for _, l := range langs {
			sb.WriteString(fmt.Sprintf("- **%s:** %d Dateien\n", l, g.Languages[l]))
		}
	}

	if len(g.Subsystems) > 0 {
		sb.WriteString("\n## Subsysteme\n")
		sb.WriteString("| Subsystem | Knoten | Kanten | Zentrale Knoten |\n")
		sb.WriteString("|---|---:|---:|---|\n")
		for _, s := range g.Subsystems {
			tops := make([]string, 0, min(3, len(s.TopNodes)))
			for i := 0; i < min(3, len(s.TopNodes)); i++ {
				tops = append(tops, "`"+s.TopNodes[i]+"`")
			}
			sb.WriteString(fmt.Sprintf("| `%s` | %d | %d | %s |\n", s.Name, s.NodeCount, s.EdgeCount, strings.Join(tops, ", ")))
		}
	}

	if len(g.GodNodes) > 0 {
		sb.WriteString("\n## God Nodes (Zentrale Architektur-Hubs)\n")
		for i, n := range g.GodNodes {
			syms := formatTopSymbols(n.Symbols, 6)
			prPart := ""
			if n.PageRank > 0 {
				prPart = fmt.Sprintf(", pr=%.4f", n.PageRank)
			}
			if syms != "" {
				sb.WriteString(fmt.Sprintf("%d. `%s` (`%s`, Subsystem `%s`, in=%d / out=%d / deg=%d%s) — Symbole: %s\n",
					i+1, n.ID, n.Kind, n.Subsystem, n.InDegree, n.OutDegree, n.Degree, prPart, syms))
			} else {
				sb.WriteString(fmt.Sprintf("%d. `%s` (`%s`, Subsystem `%s`, in=%d / out=%d / deg=%d%s)\n",
					i+1, n.ID, n.Kind, n.Subsystem, n.InDegree, n.OutDegree, n.Degree, prPart))
			}
		}
	}

	if g.Analytics != nil {
		if len(g.Analytics.Cycles) > 0 {
			sb.WriteString("\n## Zirkuläre Abhängigkeiten (Tarjan SCC)\n")
			limit := min(15, len(g.Analytics.Cycles))
			for i := 0; i < limit; i++ {
				c := g.Analytics.Cycles[i]
				sb.WriteString(fmt.Sprintf("- **[%s]** `%s` (%d Knoten): %s\n",
					strings.ToUpper(c.Severity), c.ID, c.Length, c.Summary))
			}
		}

		if len(g.Analytics.Hotspots) > 0 {
			sb.WriteString("\n## Git-Churn × PageRank Danger-Hotspots\n")
			sb.WriteString("| Datei | Risiko | Score | Commits | Autoren | PageRank | Degree |\n")
			sb.WriteString("|---|---|---:|---:|---:|---:|---:|\n")
			limit := min(15, len(g.Analytics.Hotspots))
			for i := 0; i < limit; i++ {
				h := g.Analytics.Hotspots[i]
				sb.WriteString(fmt.Sprintf("| `%s` | %s | %.1f | %d | %d | %.4f | %d |\n",
					h.File, strings.ToUpper(h.RiskLevel), h.HotspotScore, h.CommitCount, h.AuthorCount, h.PageRank, h.Degree))
			}
		}

		if len(g.Analytics.CoChanges) > 0 {
			sb.WriteString("\n## Temporale Kopplungen (`CO_CHANGES_WITH`)\n")
			limit := min(15, len(g.Analytics.CoChanges))
			for i := 0; i < limit; i++ {
				cc := g.Analytics.CoChanges[i]
				codeEdge := "nein"
				if cc.HasCodeEdge {
					codeEdge = "ja"
				}
				sb.WriteString(fmt.Sprintf("- `%s` ↔ `%s` (%d Co-Commits, Konfidenz %.0f%%, direkte Code-Kante: %s)\n",
					cc.FileA, cc.FileB, cc.CoCommits, cc.Confidence*100, codeEdge))
			}
		}

		if len(g.Analytics.Findings) > 0 || len(g.Analytics.Orphans) > 0 {
			sb.WriteString("\n## Architektur-Hinweise & Orphans\n")
			findingLimit := min(15, len(g.Analytics.Findings))
			for i := 0; i < findingLimit; i++ {
				f := g.Analytics.Findings[i]
				sb.WriteString(fmt.Sprintf("- **[%s]** (`%s`) %s — %s\n",
					strings.ToUpper(f.Severity), f.Category, f.Title, f.Detail))
			}
			if len(g.Analytics.Orphans) > 0 {
				sb.WriteString(fmt.Sprintf("\n### Potenzielle Orphans (%d)\n", len(g.Analytics.Orphans)))
				orphanLimit := min(15, len(g.Analytics.Orphans))
				for i := 0; i < orphanLimit; i++ {
					o := g.Analytics.Orphans[i]
					sb.WriteString(fmt.Sprintf("- `%s` (`%s`, out=%d) — %s\n",
						o.File, o.Subsystem, o.OutDegree, o.Reason))
				}
			}
		}
	}

	var routes []GraphNode
	for _, n := range g.Nodes {
		if n.Kind == "route" {
			routes = append(routes, n)
		}
	}
	if len(routes) > 0 {
		sort.Slice(routes, func(i, j int) bool { return routes[i].Label < routes[j].Label })
		sb.WriteString("\n## API- & Route-Entrypoints\n")
		limit := min(60, len(routes))
		for i := 0; i < limit; i++ {
			r := routes[i]
			loc := r.File
			if r.Line > 0 {
				loc = fmt.Sprintf("%s:%d", r.File, r.Line)
			}
			sb.WriteString(fmt.Sprintf("- `%s` → `%s`\n", r.Label, loc))
		}
	}

	if len(g.Edges) > 0 {
		sb.WriteString("\n## Wichtige Beziehungen (Auszug)\n")
		printed := 0
		for _, e := range g.Edges {
			if e.Relation == "DEFINES" {
				continue
			}
			sb.WriteString(fmt.Sprintf("- `%s` --**%s** (%s)--> `%s`\n", e.From, e.Relation, e.Confidence, e.To))
			printed++
			if printed >= 50 {
				break
			}
		}
		if printed == 0 {
			limit := min(30, len(g.Edges))
			for i := 0; i < limit; i++ {
				e := g.Edges[i]
				sb.WriteString(fmt.Sprintf("- `%s` --**%s** (%s)--> `%s`\n", e.From, e.Relation, e.Confidence, e.To))
			}
		}
	}

	return sb.String()
}

func formatTopSymbols(symbols []string, maxCount int) string {
	if len(symbols) == 0 {
		return ""
	}
	limit := min(maxCount, len(symbols))
	if len(symbols) > limit {
		return strings.Join(symbols[:limit], ", ") + fmt.Sprintf(" (+%d)", len(symbols)-limit)
	}
	return strings.Join(symbols[:limit], ", ")
}

func truncateUTF8(s string, maxChars int) string {
	if maxChars <= 0 {
		return ""
	}
	if len(s) <= maxChars && utf8.RuneCountInString(s) <= maxChars {
		return s
	}
	const suffix = "\n... (gekürzt)"
	budget := maxChars - len(suffix)
	if budget <= 0 {
		// Edge case: tiny maxChars
		var b strings.Builder
		for _, r := range s {
			if b.Len()+utf8.RuneLen(r) > maxChars {
				break
			}
			b.WriteRune(r)
		}
		return b.String()
	}

	var b strings.Builder
	for _, r := range s {
		if b.Len()+utf8.RuneLen(r) > budget {
			break
		}
		b.WriteRune(r)
	}
	cut := b.String()
	if idx := strings.LastIndexByte(cut, '\n'); idx > budget/2 {
		cut = cut[:idx]
	}
	return strings.TrimRight(cut, " \t\n") + suffix
}
