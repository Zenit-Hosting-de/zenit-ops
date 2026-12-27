package server

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/daemon"
)

func (s *Server) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	local := IsLocalRequest(r)
	tokenValid := false
	if local {
		tokenValid = s.deps.Auth.Verify(ExtractToken(r))
	} else {
		if allowed, retryAfter := s.deps.Auth.CheckRateLimit(r); !allowed {
			s.deps.Auth.WriteRateLimited(w, retryAfter)
			return
		}
		if tok := ExtractToken(r); tok != "" {
			if !s.deps.Auth.Verify(tok) {
				if blocked, retryAfter := s.deps.Auth.RecordAuthFailure(r); blocked {
					s.deps.Auth.WriteRateLimited(w, retryAfter)
					return
				}
			} else {
				tokenValid = true
				s.deps.Auth.RecordAuthSuccess(r)
			}
		}
	}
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

func (s *Server) handleDaemonLogs(w http.ResponseWriter, r *http.Request) {
	tail := 200
	if rawTail := strings.TrimSpace(r.URL.Query().Get("tail")); rawTail != "" {
		if parsed, err := strconv.Atoi(rawTail); err == nil && parsed > 0 {
			tail = parsed
		}
	}
	if tail > 2000 {
		tail = 2000
	}

	dataDir := s.resolveServerDataDir()
	logs, err := daemon.ReadDaemonLogs(dataDir, tail)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Daemon-Logs konnten nicht gelesen werden: "+err.Error())
		return
	}

	lines := []string{}
	if trimmed := strings.TrimSuffix(logs, "\n"); trimmed != "" {
		lines = strings.Split(trimmed, "\n")
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"logs":    logs,
		"lines":   lines,
		"tail":    tail,
		"logPath": daemon.LogFilePath(dataDir),
	})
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
