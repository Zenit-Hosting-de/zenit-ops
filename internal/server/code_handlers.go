package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/codeindex"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

// resolveWorkspaceRepoTargets resolves the repository targets for a workspace.
// If the workspace defines multi-repo layers, those layers are used; otherwise the root workspace directory is used.
// When layerFilter is non-empty, only the matching layer is returned and found is false if no layer matches.
func resolveWorkspaceRepoTargets(ws config.Workspace, layerFilter string) (targets []codeindex.RepoTarget, found bool) {
	all := make([]codeindex.RepoTarget, 0, max(1, len(ws.Layers)))
	if len(ws.Layers) > 0 {
		for _, l := range ws.Layers {
			name := strings.TrimSpace(l.Name)
			if name == "" {
				name = l.ID
			}
			all = append(all, codeindex.RepoTarget{
				LayerID:   l.ID,
				LayerName: name,
				RepoPath:  resolveWorkspaceLayerPath(ws.Path, l.Path),
			})
		}
	} else {
		name := strings.TrimSpace(ws.Name)
		if name == "" {
			name = "main"
		}
		all = append(all, codeindex.RepoTarget{
			LayerID:   "main",
			LayerName: name,
			RepoPath:  ws.Path,
		})
	}

	layerFilter = strings.TrimSpace(layerFilter)
	if layerFilter != "" {
		for _, t := range all {
			if t.LayerID == layerFilter {
				return []codeindex.RepoTarget{t}, true
			}
		}
		return nil, false
	}

	// Deduplicate identical resolved paths when scanning all layers to avoid duplicate results.
	seen := make(map[string]bool, len(all))
	deduped := make([]codeindex.RepoTarget, 0, len(all))
	for _, t := range all {
		clean := filepath.Clean(t.RepoPath)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		deduped = append(deduped, t)
	}
	return deduped, true
}

// handleCodeSearch handles GET /api/workspaces/{id}/code/search?q=...&layer=...&limit=100&regex=true&caseSensitive=true&pathGlob=...&contextLines=...
func (s *Server) handleCodeSearch(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	if query == "" {
		writeJSON(w, http.StatusOK, map[string]any{"matches": []codeindex.SearchMatch{}})
		return
	}

	limit := 100
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	contextLines := 0
	if rawCtx := strings.TrimSpace(q.Get("contextLines")); rawCtx != "" {
		if parsed, err := strconv.Atoi(rawCtx); err == nil && parsed > 0 {
			contextLines = parsed
		}
	}

	layerFilter := strings.TrimSpace(q.Get("layer"))
	targets, found := resolveWorkspaceRepoTargets(ws, layerFilter)
	if !found {
		writeErr(w, http.StatusNotFound, "layer not found")
		return
	}

	matches, err := codeindex.SearchReposWithOptions(r.Context(), targets, codeindex.SearchOptions{
		Query:         query,
		Limit:         limit,
		Regex:         parseDevOpsBoolQuery(q.Get("regex")),
		CaseSensitive: parseDevOpsBoolQuery(q.Get("caseSensitive")),
		PathGlob:      strings.TrimSpace(q.Get("pathGlob")),
		ContextLines:  contextLines,
	})
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "invalid search regex") {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"matches": matches})
}

// handleCodeFilePreview handles GET /api/workspaces/{id}/code/file?path=...&layer=...&startLine=...&maxLines=...
func (s *Server) handleCodeFilePreview(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	q := r.URL.Query()
	relPath := strings.TrimSpace(q.Get("path"))
	if relPath == "" {
		writeErr(w, http.StatusBadRequest, "path query parameter is required")
		return
	}

	layerFilter := strings.TrimSpace(q.Get("layer"))
	targets, found := resolveWorkspaceRepoTargets(ws, layerFilter)
	if !found || len(targets) == 0 {
		writeErr(w, http.StatusNotFound, "layer not found")
		return
	}

	maxLines := 400
	for _, key := range []string{"maxLines", "lines"} {
		if raw := strings.TrimSpace(q.Get(key)); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
				maxLines = parsed
				break
			}
		}
	}

	startLine := 1
	if rawStart := strings.TrimSpace(q.Get("startLine")); rawStart != "" {
		if parsed, err := strconv.Atoi(rawStart); err == nil && parsed > 0 {
			startLine = parsed
		}
	}

	target := targets[0]
	preview, err := codeindex.PreviewFileWithOptions(target.RepoPath, target.LayerID, relPath, codeindex.PreviewOptions{
		StartLine: startLine,
		MaxLines:  maxLines,
	})
	if err != nil {
		switch {
		case errors.Is(err, config.ErrProtectedPath):
			writeErr(w, http.StatusForbidden, err.Error())
		case errors.Is(err, codeindex.ErrPathTraversal), errors.Is(err, codeindex.ErrBinaryFile):
			writeErr(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, os.ErrNotExist):
			writeErr(w, http.StatusNotFound, "file not found")
		default:
			writeErr(w, http.StatusBadRequest, err.Error())
		}
		return
	}

	writeJSON(w, http.StatusOK, preview)
}

// handleCodeTodos handles GET /api/workspaces/{id}/code/todos?layer=...
func (s *Server) handleCodeTodos(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ws, ok := s.deps.Store.GetWorkspace(id)
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	limit := 200
	if rawLimit := strings.TrimSpace(r.URL.Query().Get("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	layerFilter := strings.TrimSpace(r.URL.Query().Get("layer"))
	targets, found := resolveWorkspaceRepoTargets(ws, layerFilter)
	if !found {
		writeErr(w, http.StatusNotFound, "layer not found")
		return
	}

	todos, err := codeindex.ScanTodos(r.Context(), targets, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"todos": todos})
}
