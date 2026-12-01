package server

import (
	"net/http"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
)

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	local := IsLocalRequest(r)
	tokenValid := s.deps.Auth.Verify(ExtractToken(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"local":         local,
		"authenticated": local || tokenValid,
		"tokenRequired": !local,
	})
}

func (s *Server) handleDaemonStatus(w http.ResponseWriter, r *http.Request) {
	st := daemon.GetStatus(s.deps.Store.DataDir(), s.deps.Port)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleEnableAutostart(w http.ResponseWriter, r *http.Request) {
	path, err := daemon.InstallAutostart("", "0.0.0.0", s.deps.Port)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Autostart konnte nicht eingerichtet werden: "+err.Error())
		return
	}
	st := daemon.GetStatus(s.deps.Store.DataDir(), s.deps.Port)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  st,
		"path":    path,
		"message": "Autostart aktiviert — Zenit Ops startet beim nächsten Login automatisch im Hintergrund.",
	})
}

func (s *Server) handleDisableAutostart(w http.ResponseWriter, r *http.Request) {
	if err := daemon.UninstallAutostart(); err != nil {
		writeErr(w, http.StatusInternalServerError, "Autostart konnte nicht entfernt werden: "+err.Error())
		return
	}
	st := daemon.GetStatus(s.deps.Store.DataDir(), s.deps.Port)
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  st,
		"message": "Autostart deaktiviert.",
	})
}
