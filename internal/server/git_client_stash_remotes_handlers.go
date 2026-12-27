package server

import (
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

// --- 5. Stashes ---

func (s *Server) handleGitClientStashes(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	stashes, err := gitops.ListStashes(r.Context(), target.repoPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if stashes == nil {
		stashes = []gitops.StashEntry{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"stashes": stashes,
	})
}

func (s *Server) handleGitClientCreateStash(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID          string `json:"layerId"`
		Message          string `json:"message"`
		IncludeUntracked bool   `json:"includeUntracked"`
		KeepIndex        bool   `json:"keepIndex"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.CreateStash(r.Context(), target.repoPath, body.Message, body.IncludeUntracked, body.KeepIndex)
	writeGitActionResultWithStatus(w, http.StatusCreated, "stash-push", res, err)
}

func (s *Server) handleGitClientStashDiff(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	ref := strings.TrimSpace(r.URL.Query().Get("ref"))
	if ref == "" {
		ref = "stash@{0}"
	}

	diff, err := gitops.StashDiff(r.Context(), target.repoPath, ref)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ref":  ref,
		"diff": diff,
	})
}

func (s *Server) handleGitClientStashAction(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		Ref     string `json:"ref"`
		Action  string `json:"action"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	action := strings.ToLower(strings.TrimSpace(body.Action))
	if action == "" {
		writeErr(w, http.StatusBadRequest, "action is required")
		return
	}
	ref := strings.TrimSpace(body.Ref)
	if ref == "" {
		ref = "stash@{0}"
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	var (
		res gitops.ActionResult
		err error
	)
	switch action {
	case "apply":
		res, err = gitops.ApplyStash(r.Context(), target.repoPath, ref, false)
	case "pop":
		res, err = gitops.ApplyStash(r.Context(), target.repoPath, ref, true)
	case "drop":
		res, err = gitops.DropStash(r.Context(), target.repoPath, ref)
	default:
		writeErr(w, http.StatusBadRequest, "action must be apply, pop, or drop")
		return
	}

	writeGitActionResult(w, "stash-"+action, res, err)
}

// --- 6. Remotes, Submodules & Tags ---

func (s *Server) handleGitClientRemotes(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	remotes, err := gitops.ListRemotes(r.Context(), target.repoPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if remotes == nil {
		remotes = []gitops.RemoteEntry{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"remotes": remotes,
	})
}

func (s *Server) handleGitClientSaveRemote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
		Name    string `json:"name"`
		URL     string `json:"url"`
		Update  bool   `json:"update"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	name := strings.TrimSpace(body.Name)
	rawURL := strings.TrimSpace(body.URL)
	if name == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	if rawURL == "" {
		writeErr(w, http.StatusBadRequest, "url is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	if body.Update {
		res, err := gitops.SetRemoteURL(r.Context(), target.repoPath, name, rawURL)
		writeGitActionResult(w, "remote-set-url", res, err)
		return
	}
	res, err := gitops.AddRemote(r.Context(), target.repoPath, name, rawURL)
	writeGitActionResult(w, "remote-add", res, err)
}

func (s *Server) handleGitClientDeleteRemote(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	name := strings.TrimSpace(r.PathValue("name"))
	if name == "" {
		writeErr(w, http.StatusBadRequest, "remote name is required")
		return
	}

	res, err := gitops.RemoveRemote(r.Context(), target.repoPath, name)
	writeGitActionResult(w, "remote-remove", res, err)
}

func (s *Server) handleGitClientSubmodules(w http.ResponseWriter, r *http.Request) {
	target, ok := s.resolveWorkspaceGitTarget(w, r, "")
	if !ok {
		return
	}

	submodules, err := gitops.ListSubmodules(r.Context(), target.repoPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if submodules == nil {
		submodules = []gitops.SubmoduleEntry{}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"submodules": submodules,
	})
}

func (s *Server) handleGitClientUpdateSubmodules(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID string `json:"layerId"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	res, err := gitops.UpdateSubmodules(r.Context(), target.repoPath)
	writeGitActionResult(w, "submodule-update", res, err)
}

func (s *Server) handleGitClientDeleteTag(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LayerID       string `json:"layerId"`
		TagName       string `json:"tagName"`
		DeleteRemote  bool   `json:"deleteRemote"`
		Remote        string `json:"remote"`
		InstanceID    string `json:"instanceId"`
		UseTokenHTTPS bool   `json:"useTokenHttps"`
	}
	if err := decodeForgeJSON(r, &body, false); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	tagName := strings.TrimSpace(body.TagName)
	if tagName == "" {
		writeErr(w, http.StatusBadRequest, "tagName is required")
		return
	}

	target, ok := s.resolveWorkspaceGitTarget(w, r, body.LayerID)
	if !ok {
		return
	}

	localRes, localErr := gitops.DeleteTag(r.Context(), target.repoPath, tagName)
	if localRes.Action == "" {
		localRes.Action = "delete-tag"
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
		rr, remoteErr := s.deps.Forge.DeleteRemoteTag(
			r.Context(),
			target.repoPath,
			firstNonEmptyTrimmed(body.InstanceID, r.URL.Query().Get("instanceId")),
			strings.TrimSpace(body.Remote),
			tagName,
			body.UseTokenHTTPS,
		)
		if rr.Operation == "" {
			rr.Operation = "delete_remote_tag"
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
