package server

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

// --- Git Operations ---

func (s *Server) handleGitStatus(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	writeJSON(w, http.StatusOK, gitops.Status(r.Context(), ws.Path))
}

func (s *Server) handleGitDiff(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	file := r.URL.Query().Get("file")
	diff, err := gitops.Diff(r.Context(), ws.Path, file)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"diff": diff, "file": file})
}

func (s *Server) handleGitWIP(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		Message string `json:"message"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	res, err := gitops.WIPCommit(r.Context(), ws.Path, body.Message)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, res)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// gitPullPushResponse provides a single consistent JSON contract for /git/pull and /git/push
// regardless of whether s.deps.Forge is attached, preserving both GitSyncResult and ActionResult fields.
type gitPullPushResponse struct {
	gitforge.GitSyncResult
	Action  string `json:"action"`
	Success bool   `json:"success"`
}

func writeGitPullPushSyncResult(w http.ResponseWriter, operation string, res gitforge.GitSyncResult, err error) {
	if strings.TrimSpace(res.Operation) == "" {
		res.Operation = operation
	}
	failed := err != nil || !res.OK
	if failed {
		res.OK = false
		if strings.TrimSpace(res.Error) == "" {
			if err != nil {
				res.Error = err.Error()
			} else if strings.TrimSpace(res.Output) != "" {
				res.Error = strings.TrimSpace(res.Output)
			} else {
				res.Error = "git " + operation + " failed"
			}
		}
		if strings.TrimSpace(res.Output) == "" {
			res.Output = res.Error
		}
	}
	resp := gitPullPushResponse{
		GitSyncResult: res,
		Action:        res.Operation,
		Success:       res.OK,
	}
	if failed {
		writeJSON(w, http.StatusBadRequest, resp)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) resolveWorkspacePullPushPath(w http.ResponseWriter, r *http.Request, ws config.Workspace, bodyLayerID string) (string, bool) {
	lid := firstNonEmptyTrimmed(bodyLayerID, r.URL.Query().Get("layerId"))
	if lid == "" || lid == "root" {
		return ws.Path, true
	}
	layer, found := findLayer(ws, lid)
	if !found {
		writeErr(w, http.StatusNotFound, "layer not found")
		return "", false
	}
	return resolveWorkspaceLayerPath(ws.Path, layer.Path), true
}

func (s *Server) handleGitPull(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		LayerID       string `json:"layerId"`
		InstanceID    string `json:"instanceId"`
		Remote        string `json:"remote"`
		Branch        string `json:"branch"`
		Rebase        bool   `json:"rebase"`
		Autostash     bool   `json:"autostash"`
		UseTokenHTTPS bool   `json:"useTokenHttps"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	targetPath, ok := s.resolveWorkspacePullPushPath(w, r, ws, body.LayerID)
	if !ok {
		return
	}
	if s.deps.Forge != nil {
		syncRes, err := s.deps.Forge.Pull(r.Context(), targetPath, gitforge.GitPullRequest{
			InstanceID:    body.InstanceID,
			Remote:        body.Remote,
			Branch:        body.Branch,
			Rebase:        body.Rebase,
			Autostash:     body.Autostash,
			UseTokenHTTPS: body.UseTokenHTTPS,
		})
		writeGitPullPushSyncResult(w, "pull", syncRes, err)
		return
	}
	res, err := gitops.Pull(r.Context(), targetPath)
	syncRes := gitforge.GitSyncResult{
		OK:        err == nil && res.Success,
		Operation: "pull",
		Branch:    strings.TrimSpace(body.Branch),
		Remote:    strings.TrimSpace(body.Remote),
		Output:    res.Output,
	}
	if syncRes.Branch == "" {
		if st := gitops.Status(r.Context(), targetPath); st.IsGitRepo {
			syncRes.Branch = st.Branch
		}
	}
	if err != nil {
		syncRes.Error = err.Error()
	}
	writeGitPullPushSyncResult(w, "pull", syncRes, err)
}

func (s *Server) handleGitPush(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	var body struct {
		LayerID        string `json:"layerId"`
		InstanceID     string `json:"instanceId"`
		Remote         string `json:"remote"`
		Branch         string `json:"branch"`
		CommitMessage  string `json:"commitMessage"`
		SetUpstream    bool   `json:"setUpstream"`
		PushTags       bool   `json:"pushTags"`
		ForceWithLease bool   `json:"forceWithLease"`
		UseTokenHTTPS  bool   `json:"useTokenHttps"`
	}
	if err := decodeForgeJSON(r, &body, true); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	targetPath, ok := s.resolveWorkspacePullPushPath(w, r, ws, body.LayerID)
	if !ok {
		return
	}
	if s.deps.Forge != nil {
		syncRes, err := s.deps.Forge.Push(r.Context(), targetPath, gitforge.GitPushRequest{
			InstanceID:     body.InstanceID,
			Remote:         body.Remote,
			Branch:         body.Branch,
			CommitMessage:  body.CommitMessage,
			SetUpstream:    body.SetUpstream,
			PushTags:       body.PushTags,
			ForceWithLease: body.ForceWithLease,
			UseTokenHTTPS:  body.UseTokenHTTPS,
		})
		writeGitPullPushSyncResult(w, "push", syncRes, err)
		return
	}
	res, err := gitops.Push(r.Context(), targetPath)
	syncRes := gitforge.GitSyncResult{
		OK:        err == nil && res.Success,
		Operation: "push",
		Branch:    strings.TrimSpace(body.Branch),
		Remote:    strings.TrimSpace(body.Remote),
		Output:    res.Output,
	}
	if syncRes.Branch == "" {
		if st := gitops.Status(r.Context(), targetPath); st.IsGitRepo {
			syncRes.Branch = st.Branch
		}
	}
	if err != nil {
		syncRes.Error = err.Error()
	}
	writeGitPullPushSyncResult(w, "push", syncRes, err)
}
