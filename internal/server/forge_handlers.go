package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
)

type workspaceForgeTarget struct {
	ws       config.Workspace
	layer    *config.LayerConfig
	repoPath string
	client   gitforge.Client
	detected gitforge.DetectedForgeRepo
}

func (s *Server) requireForge(w http.ResponseWriter) bool {
	if s == nil || s.deps.Forge == nil || s.deps.Forge.Store() == nil {
		writeErr(w, http.StatusServiceUnavailable, "git forge service not available")
		return false
	}
	return true
}

func decodeForgeJSON(r *http.Request, dst any, allowEmpty bool) error {
	if r == nil || r.Body == nil {
		if allowEmpty {
			return nil
		}
		return errors.New("request body is required")
	}
	err := json.NewDecoder(r.Body).Decode(dst)
	if errors.Is(err, io.EOF) && allowEmpty {
		return nil
	}
	return err
}

func parseForgeIntQuery(raw string, def, maxVal int) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return def
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n <= 0 {
		return def
	}
	if maxVal > 0 && n > maxVal {
		return maxVal
	}
	return n
}

func parsePositivePathInt(r *http.Request, key string) (int, error) {
	raw := strings.TrimSpace(r.PathValue(key))
	if raw == "" {
		return 0, fmt.Errorf("%s is required", key)
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid %s: %q", key, raw)
	}
	return n, nil
}

func isForgeNotFoundErr(err error) bool {
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "not found") || strings.Contains(lower, "nicht gefunden")
}

func forgeErrorStatus(err error, fallback int) int {
	if isForgeNotFoundErr(err) {
		return http.StatusNotFound
	}
	return fallback
}

// --- 1. Forge Instance Management ---

func (s *Server) handleListForges(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	instances := s.deps.Forge.Store().List()
	if instances == nil {
		instances = []gitforge.InstanceConfig{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"instances": instances,
	})
}

func (s *Server) handleAddForge(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	var cfg gitforge.InstanceConfig
	if err := decodeForgeJSON(r, &cfg, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	created, err := s.deps.Forge.Store().Add(cfg)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"instance": created,
	})
}

func (s *Server) handleUpdateForge(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	forgeID := strings.TrimSpace(r.PathValue("forgeId"))
	if forgeID == "" {
		writeErr(w, http.StatusBadRequest, "forgeId is required")
		return
	}
	var cfg gitforge.InstanceConfig
	if err := decodeForgeJSON(r, &cfg, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	updated, err := s.deps.Forge.Store().Update(forgeID, cfg)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"instance": updated,
	})
}

func (s *Server) handleDeleteForge(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	forgeID := strings.TrimSpace(r.PathValue("forgeId"))
	if forgeID == "" {
		writeErr(w, http.StatusBadRequest, "forgeId is required")
		return
	}
	if err := s.deps.Forge.Store().Delete(forgeID); err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"deleted": true,
	})
}

func (s *Server) handleTestForge(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	forgeID := strings.TrimSpace(r.PathValue("forgeId"))
	if forgeID == "" {
		writeErr(w, http.StatusBadRequest, "forgeId is required")
		return
	}
	res, err := s.deps.Forge.TestInstance(r.Context(), forgeID)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func expandLeadingTilde(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && strings.TrimSpace(home) != "" {
			if trimmed == "~" {
				return home
			}
			return filepath.Join(home, trimmed[2:])
		}
	}
	return trimmed
}

func (s *Server) isRestrictedPathWithAncestors(absPath string) bool {
	if s.isRestrictedBrowsePathOrTarget(absPath) {
		return true
	}
	// When the destination does not exist yet, walk up to the nearest existing
	// ancestor and resolve symlinks so symlinks to protected paths cannot bypass checks.
	cur := filepath.Clean(absPath)
	var tail []string
	for {
		if _, err := os.Lstat(cur); err == nil {
			if s.isRestrictedBrowsePathOrTarget(cur) {
				return true
			}
			if realCur, err := filepath.EvalSymlinks(cur); err == nil {
				parts := append([]string{realCur}, tail...)
				if s.isRestrictedBrowsePath(filepath.Join(parts...)) {
					return true
				}
			}
			break
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
	return false
}

func (s *Server) validateCloneDestination(targetDir, folderName, cloneURL string) (int, string) {
	td := strings.TrimSpace(targetDir)
	if td == "" {
		return http.StatusBadRequest, "targetDir is required"
	}
	if strings.ContainsRune(td, 0) {
		return http.StatusBadRequest, "invalid targetDir"
	}
	fn := strings.TrimSpace(folderName)
	if strings.ContainsRune(fn, 0) {
		return http.StatusBadRequest, "invalid folderName"
	}

	absTD, err := filepath.Abs(expandLeadingTilde(td))
	if err != nil {
		return http.StatusBadRequest, "invalid targetDir: " + err.Error()
	}
	if s.isRestrictedPathWithAncestors(absTD) {
		return http.StatusForbidden, "access denied: protected destination path"
	}

	if fn != "" {
		joined := filepath.Join(absTD, fn)
		if s.isRestrictedPathWithAncestors(joined) {
			return http.StatusForbidden, "access denied: protected destination path"
		}
		if fn == "." || fn == ".." ||
			strings.Contains(fn, "..") ||
			strings.Contains(fn, "/") ||
			strings.Contains(fn, "\\") ||
			strings.HasPrefix(fn, "-") ||
			filepath.Clean(filepath.Dir(joined)) != filepath.Clean(absTD) {
			return http.StatusBadRequest, "invalid folderName: path traversal is not allowed"
		}
	} else if parsed, parseErr := gitforge.ParseRemoteURL(strings.TrimSpace(cloneURL)); parseErr == nil && strings.TrimSpace(parsed.Repo) != "" {
		joined := filepath.Join(absTD, strings.TrimSpace(parsed.Repo))
		if s.isRestrictedPathWithAncestors(joined) {
			return http.StatusForbidden, "access denied: protected destination path"
		}
	}

	return 0, ""
}

func (s *Server) handleListForgeRepos(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	forgeID := strings.TrimSpace(r.PathValue("forgeId"))
	if forgeID == "" {
		writeErr(w, http.StatusBadRequest, "forgeId is required")
		return
	}
	q := r.URL.Query()
	search := firstNonEmptyTrimmed(q.Get("q"), q.Get("search"))
	limit := parseForgeIntQuery(q.Get("limit"), 30, 100)

	client, _, err := s.deps.Forge.ClientForInstance(forgeID)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}
	repos, err := client.ListRepos(r.Context(), search, limit)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	if repos == nil {
		repos = []gitforge.RemoteRepo{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"repos": repos,
	})
}

func (s *Server) handleCloneForgeRepo(w http.ResponseWriter, r *http.Request) {
	if !s.requireForge(w) {
		return
	}
	forgeID := strings.TrimSpace(r.PathValue("forgeId"))
	var body struct {
		CloneURL      string `json:"cloneUrl"`
		TargetDir     string `json:"targetDir"`
		FolderName    string `json:"folderName"`
		AddWorkspace  bool   `json:"addWorkspace"`
		WorkspaceName string `json:"workspaceName"`
		Group         string `json:"group"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(body.CloneURL) == "" {
		writeErr(w, http.StatusBadRequest, "cloneUrl is required")
		return
	}
	if status, msg := s.validateCloneDestination(body.TargetDir, body.FolderName, body.CloneURL); status != 0 {
		writeErr(w, status, msg)
		return
	}

	res, err := s.deps.Forge.CloneRepo(r.Context(), forgeID, body.CloneURL, body.TargetDir, body.FolderName)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}

	var wsOptional *config.Workspace
	var wsErrMsg string
	if body.AddWorkspace && s.deps.Store != nil {
		wsName := strings.TrimSpace(body.WorkspaceName)
		if wsName == "" {
			wsName = filepath.Base(res.RepoPath)
		}
		ws, wsErr := s.deps.Store.AddWorkspace(wsName, res.RepoPath, body.Group, "")
		if wsErr != nil {
			wsErrMsg = wsErr.Error()
		} else {
			wsCopy := ws
			wsOptional = &wsCopy
		}
	}

	resp := map[string]any{
		"clone":     res,
		"workspace": wsOptional,
	}
	if wsErrMsg != "" {
		resp["workspaceError"] = wsErrMsg
	}
	writeJSON(w, http.StatusCreated, resp)
}
