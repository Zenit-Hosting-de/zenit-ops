package server

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

func parseNonNegativeIntQuery(raw string, def, maxVal int) int {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return def
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n < 0 {
		return def
	}
	if maxVal > 0 && n > maxVal {
		return maxVal
	}
	return n
}

// --- 3. Commit History, Inspection & Rewrite Operations ---

func (s *Server) handleGitClientLog(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	q := r.URL.Query()
	query := strings.TrimSpace(q.Get("q"))
	branch := strings.TrimSpace(q.Get("branch"))
	author := strings.TrimSpace(q.Get("author"))
	filePath := strings.TrimSpace(q.Get("file"))
	limit := parseForgeIntQuery(q.Get("limit"), 50, 500)
	skip := parseNonNegativeIntQuery(q.Get("skip"), 0, 100000)

	commits, err := gitops.CommitLog(r.Context(), target.repoPath, query, branch, author, filePath, limit, skip)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if commits == nil {
		commits = []gitops.CommitLogEntry{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"commits": commits,
	})
}

func (s *Server) handleGitClientCommitDetail(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	sha := strings.TrimSpace(r.PathValue("sha"))
	if sha == "" {
		writeErr(w, http.StatusBadRequest, "sha is required")
		return
	}

	detail, err := gitops.CommitDetails(r.Context(), target.repoPath, sha)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}
	if detail.Files == nil {
		detail.Files = []gitops.CommitFileStat{}
	}
	if detail.Commit.Parents == nil {
		detail.Commit.Parents = []string{}
	}
	if detail.Commit.Refs == nil {
		detail.Commit.Refs = []string{}
	}

	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleGitClientBlame(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	q := r.URL.Query()
	relPath := firstNonEmptyTrimmed(q.Get("path"), q.Get("file"))
	if relPath == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}
	maxLines := parseForgeIntQuery(q.Get("maxLines"), 2000, 20000)

	lines, err := gitops.BlameFile(r.Context(), target.repoPath, relPath, maxLines)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if lines == nil {
		lines = []gitops.BlameLine{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"path":  relPath,
		"lines": lines,
	})
}

func (s *Server) handleGitClientFileAtCommit(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	q := r.URL.Query()
	sha := firstNonEmptyTrimmed(q.Get("sha"), q.Get("ref"), r.PathValue("sha"))
	if sha == "" {
		writeErr(w, http.StatusBadRequest, "sha is required")
		return
	}
	relPath := firstNonEmptyTrimmed(q.Get("path"), q.Get("file"))
	if relPath == "" {
		writeErr(w, http.StatusBadRequest, "path is required")
		return
	}

	content, err := gitops.FileAtCommit(r.Context(), target.repoPath, sha, relPath)
	if err != nil {
		writeErr(w, forgeErrorStatus(err, http.StatusBadRequest), err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"sha":     sha,
		"path":    relPath,
		"content": content,
	})
}

func (s *Server) handleGitClientCherryPick(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		SHA     string `json:"sha"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	sha := strings.TrimSpace(body.SHA)
	if sha == "" {
		writeErr(w, http.StatusBadRequest, "sha is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.CherryPick(r.Context(), target.repoPath, sha)
	writeGitActionResult(w, "cherry-pick", res, err)
}

func (s *Server) handleGitClientRevert(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		SHA     string `json:"sha"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	sha := strings.TrimSpace(body.SHA)
	if sha == "" {
		writeErr(w, http.StatusBadRequest, "sha is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.RevertCommit(r.Context(), target.repoPath, sha)
	writeGitActionResult(w, "revert", res, err)
}

func (s *Server) handleGitClientReset(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		Target  string `json:"target"`
		Mode    string `json:"mode"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	resetTarget := strings.TrimSpace(body.Target)
	if resetTarget == "" {
		writeErr(w, http.StatusBadRequest, "target is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.ResetTo(r.Context(), target.repoPath, resetTarget, strings.TrimSpace(body.Mode))
	writeGitActionResult(w, "reset", res, err)
}

// --- 4. Branches, Merge, Rebase & In-Progress Operation Control ---

func (s *Server) handleGitClientBranches(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	branches, err := gitops.ListAllBranches(r.Context(), target.repoPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if branches == nil {
		branches = []gitops.LocalBranchInfo{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"branches": branches,
	})
}

func (s *Server) handleGitClientDeleteBranch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID       string `json:"layerId"`
		Branch        string `json:"branch"`
		Force         bool   `json:"force"`
		DeleteRemote  bool   `json:"deleteRemote"`
		Remote        string `json:"remote"`
		InstanceID    string `json:"instanceId"`
		UseTokenHTTPS bool   `json:"useTokenHttps"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	branch := strings.TrimSpace(body.Branch)
	if branch == "" {
		writeErr(w, http.StatusBadRequest, "branch is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	localRes, localErr := gitops.DeleteBranch(r.Context(), target.repoPath, branch, body.Force)
	if localRes.Action == "" {
		localRes.Action = "delete-branch"
	}
	if localErr != nil || !localRes.Success {
		localRes.Success = false
		if strings.TrimSpace(localRes.Output) == "" && localErr != nil {
			localRes.Output = localErr.Error()
		}
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"local": localRes,
			"error": localRes.Output,
		})
		return
	}

	var remoteRes *gitforge.GitSyncResult
	if body.DeleteRemote && s.deps.Forge != nil {
		rr, remoteErr := s.deps.Forge.DeleteRemoteBranch(
			r.Context(),
			target.repoPath,
			firstNonEmptyTrimmed(body.InstanceID, r.URL.Query().Get("instanceId")),
			strings.TrimSpace(body.Remote),
			branch,
			body.UseTokenHTTPS,
		)
		if rr.Operation == "" {
			rr.Operation = "delete_remote_branch"
		}
		if remoteErr != nil || !rr.OK {
			rr.OK = false
			if rr.Error == "" && remoteErr != nil {
				rr.Error = remoteErr.Error()
			}
			rrCopy := rr
			writeJSON(w, http.StatusBadRequest, map[string]any{
				"local":  localRes,
				"remote": &rrCopy,
				"error":  rr.Error,
			})
			return
		}
		rrCopy := rr
		remoteRes = &rrCopy
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"local":  localRes,
		"remote": remoteRes,
	})
}

func (s *Server) handleGitClientRenameBranch(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		OldName string `json:"oldName"`
		NewName string `json:"newName"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	oldName := strings.TrimSpace(body.OldName)
	newName := strings.TrimSpace(body.NewName)
	if oldName == "" {
		writeErr(w, http.StatusBadRequest, "oldName is required")
		return
	}
	if newName == "" {
		writeErr(w, http.StatusBadRequest, "newName is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.RenameBranch(r.Context(), target.repoPath, oldName, newName)
	writeGitActionResult(w, "rename-branch", res, err)
}

func (s *Server) handleGitClientMerge(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		Branch  string `json:"branch"`
		NoFF    bool   `json:"noFf"`
		Squash  bool   `json:"squash"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	branch := strings.TrimSpace(body.Branch)
	if branch == "" {
		writeErr(w, http.StatusBadRequest, "branch is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.MergeBranch(r.Context(), target.repoPath, branch, body.NoFF, body.Squash)
	writeGitActionResult(w, "merge", res, err)
}

func (s *Server) handleGitClientRebase(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		Onto    string `json:"onto"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	onto := strings.TrimSpace(body.Onto)
	if onto == "" {
		writeErr(w, http.StatusBadRequest, "onto is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.RebaseBranch(r.Context(), target.repoPath, onto)
	writeGitActionResult(w, "rebase", res, err)
}

func (s *Server) handleGitClientOpControl(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		Op      string `json:"op"`
		Action  string `json:"action"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	op := strings.TrimSpace(body.Op)
	action := strings.TrimSpace(body.Action)
	if op == "" {
		writeErr(w, http.StatusBadRequest, "op is required")
		return
	}
	if action == "" {
		writeErr(w, http.StatusBadRequest, "action is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.ContinueOrAbortOp(r.Context(), target.repoPath, op, action)
	writeGitActionResult(w, op+"-"+action, res, err)
}
