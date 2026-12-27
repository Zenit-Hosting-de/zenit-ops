package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codeindex"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/quality"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/reviewer"
)

// --- 4. zenit_quality_run ---

func (s *Server) resolveScopedWorkspace(explicitPath string) (config.Workspace, error) {
	if p := strings.TrimSpace(explicitPath); p != "" {
		resolved, err := s.resolveConfinedPath(p)
		if err != nil {
			return config.Workspace{}, err
		}
		return config.Workspace{
			ID:   s.workspaceID,
			Name: filepath.Base(resolved),
			Path: resolved,
		}, nil
	}
	if strings.TrimSpace(s.workspacePath) == "" {
		return config.Workspace{}, fmt.Errorf("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return config.Workspace{}, fmt.Errorf("Geschützter Pfad darf nicht verarbeitet werden.")
	}
	return s.resolveWorkspaceConfig(), nil
}

func (s *Server) toolQualityRun(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		LayerID    string `json:"layerId"`
		Path       string `json:"path"`
		DetectOnly bool   `json:"detectOnly"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_quality_run: %v", err))
	}

	ws, err := s.resolveScopedWorkspace(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	if args.DetectOnly {
		stack, planned := quality.DetectChecks(ws.Path, "")
		if planned == nil {
			planned = []quality.PlannedCheck{}
		}
		return toolSuccessJSON(map[string]any{
			"workspaceId":   ws.ID,
			"workspaceName": ws.Name,
			"repoPath":      ws.Path,
			"detectOnly":    true,
			"stack":         stack,
			"checks":        planned,
		})
	}

	rep, runErr := quality.RunWorkspace(ensureContext(ctx), s.dataDir, ws, strings.TrimSpace(args.LayerID))
	if runErr != nil && rep == nil {
		return toolError(fmt.Sprintf("Quality-Gate fehlgeschlagen: %v", runErr))
	}
	if rep.Checks == nil {
		rep.Checks = []quality.CheckResult{}
	}
	return toolSuccessJSON(rep)
}

// --- 5. zenit_diff_review ---

func (s *Server) toolDiffReview(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Scope   string `json:"scope"`
		LayerID string `json:"layerId"`
		Path    string `json:"path"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_diff_review: %v", err))
	}

	ws, err := s.resolveScopedWorkspace(args.Path)
	if err != nil {
		return toolError(err.Error())
	}

	rep, _, err := reviewer.ScanWorkspaceWithOptions(ensureContext(ctx), ws, reviewer.ScanOptions{
		LayerFilter: strings.TrimSpace(args.LayerID),
		Scope:       strings.TrimSpace(args.Scope),
	})
	if err != nil {
		return toolError(fmt.Sprintf("Diff-Review fehlgeschlagen: %v", err))
	}
	if rep.Findings == nil {
		rep.Findings = []reviewer.Finding{}
	}
	return toolSuccessJSON(rep)
}

// --- 6. zenit_code_search ---

func (s *Server) buildCodeIndexTargets(explicitPath, layerFilter string) ([]codeindex.RepoTarget, error) {
	if p := strings.TrimSpace(explicitPath); p != "" {
		resolved, err := s.resolveConfinedPath(p)
		if err != nil {
			return nil, err
		}
		return []codeindex.RepoTarget{
			{
				LayerID:   "custom",
				LayerName: filepath.Base(resolved),
				RepoPath:  resolved,
			},
		}, nil
	}
	if strings.TrimSpace(s.workspacePath) == "" {
		return nil, fmt.Errorf("Kein Workspace-Pfad konfiguriert.")
	}
	if isProtectedPath(s.workspacePath) {
		return nil, fmt.Errorf("Geschützter Pfad darf nicht durchsucht werden.")
	}

	ws := s.resolveWorkspaceConfig()
	filter := strings.TrimSpace(layerFilter)

	if len(ws.Layers) > 0 {
		targets := make([]codeindex.RepoTarget, 0, len(ws.Layers))
		seen := make(map[string]bool, len(ws.Layers))
		for _, layer := range ws.Layers {
			if filter != "" && !strings.EqualFold(layer.ID, filter) && !strings.EqualFold(layer.Name, filter) {
				continue
			}
			lp := strings.TrimSpace(expandHomePath(layer.Path))
			if lp == "" {
				continue
			}
			if !filepath.IsAbs(lp) {
				lp = filepath.Join(ws.Path, lp)
			}
			clean := filepath.Clean(lp)
			if isProtectedPath(clean) || seen[clean] {
				continue
			}
			seen[clean] = true
			name := strings.TrimSpace(layer.Name)
			if name == "" {
				name = layer.ID
			}
			targets = append(targets, codeindex.RepoTarget{
				LayerID:   layer.ID,
				LayerName: name,
				RepoPath:  clean,
			})
		}
		if filter != "" && len(targets) == 0 {
			return nil, fmt.Errorf("Layer %q im Workspace nicht gefunden.", filter)
		}
		if len(targets) > 0 {
			return targets, nil
		}
	}

	name := strings.TrimSpace(ws.Name)
	if name == "" {
		name = filepath.Base(ws.Path)
	}
	return []codeindex.RepoTarget{
		{
			LayerID:   "workspace",
			LayerName: name,
			RepoPath:  ws.Path,
		},
	}, nil
}

func (s *Server) toolCodeSearch(ctx context.Context, rawArgs json.RawMessage) callToolResult {
	var args struct {
		Query         string `json:"query"`
		Regex         bool   `json:"regex"`
		CaseSensitive bool   `json:"caseSensitive"`
		PathGlob      string `json:"pathGlob"`
		ContextLines  int    `json:"contextLines"`
		Limit         int    `json:"limit"`
		Todos         bool   `json:"todos"`
		LayerID       string `json:"layerId"`
		Path          string `json:"path"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return toolError(fmt.Sprintf("Ungültige Parameter für zenit_code_search: %v", err))
	}
	if args.Limit < 0 {
		return toolError("Parameter 'limit' darf nicht negativ sein.")
	}
	if args.ContextLines < 0 {
		return toolError("Parameter 'contextLines' darf nicht negativ sein.")
	}

	targets, err := s.buildCodeIndexTargets(args.Path, args.LayerID)
	if err != nil {
		return toolError(err.Error())
	}

	runCtx := ensureContext(ctx)
	query := strings.TrimSpace(args.Query)
	pathGlob := strings.TrimSpace(args.PathGlob)

	if args.Todos {
		todos, err := codeindex.ScanTodos(runCtx, targets, args.Limit)
		if err != nil {
			return toolError(fmt.Sprintf("TODO-Scan fehlgeschlagen: %v", err))
		}
		if todos == nil {
			todos = []codeindex.TodoItem{}
		}
		if query != "" || pathGlob != "" {
			var queryRe *regexp.Regexp
			if query != "" && args.Regex {
				pat := query
				if !args.CaseSensitive && !strings.HasPrefix(pat, "(?i)") {
					pat = "(?i)" + pat
				}
				queryRe, err = regexp.Compile(pat)
				if err != nil {
					return toolError(fmt.Sprintf("Ungültiger Regex %q: %v", query, err))
				}
			}
			lowerQuery := strings.ToLower(query)
			filtered := make([]codeindex.TodoItem, 0, len(todos))
			for _, item := range todos {
				if pathGlob != "" {
					matchedBase, _ := filepath.Match(pathGlob, filepath.Base(item.File))
					matchedFull, _ := filepath.Match(pathGlob, filepath.ToSlash(item.File))
					if !matchedBase && !matchedFull {
						continue
					}
				}
				if query != "" {
					haystack := item.Kind + " " + item.Text + " " + item.File
					if queryRe != nil {
						if !queryRe.MatchString(haystack) {
							continue
						}
					} else if args.CaseSensitive {
						if !strings.Contains(haystack, query) {
							continue
						}
					} else {
						if !strings.Contains(strings.ToLower(haystack), lowerQuery) {
							continue
						}
					}
				}
				filtered = append(filtered, item)
			}
			todos = filtered
		}
		return toolSuccessJSON(map[string]any{
			"mode":     "todos",
			"query":    query,
			"pathGlob": pathGlob,
			"count":    len(todos),
			"todos":    todos,
		})
	}

	if query == "" {
		return toolError("Parameter 'query' ist erforderlich (oder 'todos: true' für TODO/FIXME-Scan).")
	}

	matches, err := codeindex.SearchReposWithOptions(runCtx, targets, codeindex.SearchOptions{
		Query:         query,
		Limit:         args.Limit,
		Regex:         args.Regex,
		CaseSensitive: args.CaseSensitive,
		PathGlob:      pathGlob,
		ContextLines:  args.ContextLines,
	})
	if err != nil {
		return toolError(fmt.Sprintf("Code-Suche fehlgeschlagen: %v", err))
	}
	if matches == nil {
		matches = []codeindex.SearchMatch{}
	}

	return toolSuccessJSON(map[string]any{
		"mode":          "search",
		"query":         query,
		"regex":         args.Regex,
		"caseSensitive": args.CaseSensitive,
		"pathGlob":      pathGlob,
		"count":         len(matches),
		"matches":       matches,
	})
}
