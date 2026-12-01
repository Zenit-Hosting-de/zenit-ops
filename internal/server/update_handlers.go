package server

import (
	"context"
	"net/http"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/updater"
)

func (s *Server) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	u := s.deps.Updater
	if u == nil {
		u = updater.New(s.deps.Version)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	writeJSON(w, http.StatusOK, u.Check(ctx))
}

func (s *Server) handleApplyUpdate(w http.ResponseWriter, r *http.Request) {
	u := s.deps.Updater
	if u == nil {
		u = updater.New(s.deps.Version)
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	res, err := u.Apply(ctx, "")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
