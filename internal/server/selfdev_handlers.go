package server

import (
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/devstack"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/selfdev"
)

const (
	selfDevBackendServiceID  = "zenit-dev-backend"
	selfDevFrontendServiceID = "zenit-dev-frontend"
	selfDevBackendPort       = 3334
	selfDevFrontendPort      = 4200
)

func (s *Server) defaultSelfDevPort() int {
	if s.deps.Port > 0 {
		return s.deps.Port
	}
	return 3333
}

func selfDevErrorStatus(err error) int {
	switch {
	case errors.Is(err, selfdev.ErrNotZenitOpsRepo):
		return http.StatusBadRequest
	case errors.Is(err, selfdev.ErrRunAlreadyActive):
		return http.StatusConflict
	case errors.Is(err, selfdev.ErrBackupNotFound):
		return http.StatusNotFound
	case errors.Is(err, config.ErrProtectedPath):
		return http.StatusForbidden
	default:
		lower := strings.ToLower(err.Error())
		if strings.Contains(lower, "budget") {
			return http.StatusTooManyRequests
		}
		return http.StatusBadRequest
	}
}

// checkHTTPSelfDevTarget allows only the auto-resolved active binary over HTTP, like the MCP tool:
// a request-chosen path would let any local caller install a workspace build at an arbitrary path.
// A path naming the active binary through a symlink (/usr/local/bin -> install dir) is accepted and
// cleared, so the manager uses the resolved binary and its .prev backup.
func checkHTTPSelfDevTarget(w http.ResponseWriter, raw *string) bool {
	if strings.TrimSpace(*raw) == "" {
		return true
	}
	want, _, _ := selfdev.ResolveTargetBinary("")
	got, _, _ := selfdev.ResolveTargetBinary(*raw)
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	if got != "" && want != "" && (real(got) == real(want) || (runtime.GOOS == "windows" && strings.EqualFold(real(got), real(want)))) {
		*raw = ""
		return true
	}
	writeErr(w, http.StatusForbidden, "targetBinary must be the active zenit-ops binary ("+want+"); use the CLI for other targets")
	return false
}

func resolveSelfDevServiceIDs(snap devstack.WorkspaceServicesSnapshot, includeDisabled bool) (backendID, frontendID string) {
	for _, svc := range snap.Services {
		if !includeDisabled && svc.Spec.Disabled {
			continue
		}
		if svc.Spec.ID == selfDevBackendServiceID {
			backendID = svc.Spec.ID
		} else if backendID == "" && svc.Spec.Port == selfDevBackendPort {
			backendID = svc.Spec.ID
		}
		if svc.Spec.ID == selfDevFrontendServiceID {
			frontendID = svc.Spec.ID
		} else if frontendID == "" && svc.Spec.Port == selfDevFrontendPort {
			frontendID = svc.Spec.ID
		}
	}
	return backendID, frontendID
}

func isSelfDevServiceActive(svc devstack.ServiceRuntime) bool {
	if svc.PID > 0 {
		return true
	}
	switch svc.Status {
	case "running", "healthy", "starting", "restarting":
		return true
	default:
		return false
	}
}

func (s *Server) handleSelfDevStatus(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	writeJSON(w, http.StatusOK, s.getSelfDev().Detect(r.Context(), ws))
}

func (s *Server) handleSelfDevStartDevStack(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if !selfdev.IsZenitOpsRepo(ws.Path) {
		writeErr(w, http.StatusBadRequest, selfdev.ErrNotZenitOpsRepo.Error())
		return
	}
	if s.deps.DevStack == nil {
		writeErr(w, http.StatusServiceUnavailable, "devstack manager not configured")
		return
	}

	snap := s.deps.DevStack.Snapshot(ws)
	backendID, frontendID := resolveSelfDevServiceIDs(snap, false)
	targets := make([]string, 0, 2)
	if backendID != "" {
		targets = append(targets, backendID)
	}
	if frontendID != "" && frontendID != backendID {
		targets = append(targets, frontendID)
	}
	if len(targets) == 0 {
		writeErr(w, http.StatusBadRequest, "self-dev services (zenit-dev-backend / zenit-dev-frontend) not configured in .agent/services.json")
		return
	}

	started := make([]string, 0, len(targets))
	var startErrs []string
	for _, svcID := range targets {
		if _, err := s.deps.DevStack.Start(ws, svcID); err != nil {
			startErrs = append(startErrs, fmt.Sprintf("%s: %v", svcID, err))
			continue
		}
		started = append(started, svcID)
	}
	if len(started) == 0 && len(startErrs) > 0 {
		writeErr(w, http.StatusBadRequest, strings.Join(startErrs, "; "))
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":  s.getSelfDev().Detect(r.Context(), ws),
		"started": started,
	})
}

func (s *Server) handleSelfDevStopDevStack(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	if s.deps.DevStack == nil {
		writeErr(w, http.StatusServiceUnavailable, "devstack manager not configured")
		return
	}

	snap := s.deps.DevStack.Snapshot(ws)
	backendID, frontendID := resolveSelfDevServiceIDs(snap, true)
	activeByID := make(map[string]bool, len(snap.Services))
	for _, svc := range snap.Services {
		if isSelfDevServiceActive(svc) {
			activeByID[svc.Spec.ID] = true
		}
	}

	stopOrder := make([]string, 0, 2)
	if frontendID != "" {
		stopOrder = append(stopOrder, frontendID)
	}
	if backendID != "" && backendID != frontendID {
		stopOrder = append(stopOrder, backendID)
	}

	stopped := make([]string, 0, len(stopOrder))
	for _, svcID := range stopOrder {
		if !activeByID[svcID] {
			continue
		}
		if _, err := s.deps.DevStack.Stop(ws.ID, svcID); err == nil {
			stopped = append(stopped, svcID)
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":  s.getSelfDev().Detect(r.Context(), ws),
		"stopped": stopped,
	})
}

func (s *Server) handleSelfDevVerify(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var opts selfdev.VerifyOptions
	if err := decodeOptionalJSON(r, &opts); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}

	run, err := s.getSelfDev().StartVerify(ws, opts)
	if err != nil {
		writeErr(w, selfDevErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (s *Server) handleSelfDevAutoImprove(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var opts selfdev.AutoLoopOptions
	if err := decodeOptionalJSON(r, &opts); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if strings.TrimSpace(opts.Task) == "" {
		writeErr(w, http.StatusBadRequest, "task is required")
		return
	}
	if opts.Port <= 0 {
		opts.Port = s.defaultSelfDevPort()
	}

	run, err := s.getSelfDev().StartAutoLoop(ws, opts)
	if err != nil {
		writeErr(w, selfDevErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (s *Server) handleSelfDevPromote(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var opts selfdev.PromoteOptions
	if err := decodeOptionalJSON(r, &opts); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if !checkHTTPSelfDevTarget(w, &opts.TargetBinary) {
		return
	}
	opts.InProcessSelfRestart = true
	if opts.Port <= 0 {
		opts.Port = s.defaultSelfDevPort()
	}

	run, err := s.getSelfDev().StartPromote(ws, opts)
	if err != nil {
		writeErr(w, selfDevErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"run": run})
}

func (s *Server) handleSelfDevRollback(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}

	var opts selfdev.RollbackOptions
	if err := decodeOptionalJSON(r, &opts); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json payload")
		return
	}
	if !checkHTTPSelfDevTarget(w, &opts.TargetBinary) {
		return
	}
	if opts.Port <= 0 {
		opts.Port = s.defaultSelfDevPort()
	}

	run, err := s.getSelfDev().Rollback(r.Context(), ws, opts)
	if err != nil {
		writeErr(w, selfDevErrorStatus(err), err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run})
}

func (s *Server) handleSelfDevListRuns(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	runs := s.getSelfDev().ListRuns(ws.ID)
	if runs == nil {
		runs = []selfdev.Run{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (s *Server) handleSelfDevGetRun(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	runID := strings.TrimSpace(r.PathValue("runId"))
	run, found := s.getSelfDev().GetRun(ws.ID, runID)
	if !found {
		writeErr(w, http.StatusNotFound, "self-dev run not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"run": run})
}

func (s *Server) handleSelfDevCancelRun(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.deps.Store.GetWorkspace(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "workspace not found")
		return
	}
	runID := strings.TrimSpace(r.PathValue("runId"))
	if runID == "" {
		writeErr(w, http.StatusNotFound, "active self-dev run not found")
		return
	}
	run, canceled := s.getSelfDev().CancelRun(ws.ID, runID)
	if !canceled {
		writeErr(w, http.StatusNotFound, "active self-dev run not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"canceled": true,
		"run":      run,
	})
}
