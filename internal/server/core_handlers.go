package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/bus"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/runner"
)

// --- Public handlers ---

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"name":    "zenit-ops",
		"version": s.deps.Version,
	})
}

func (s *Server) handleAuthVerify(w http.ResponseWriter, r *http.Request) {
	if IsLocalRequest(r) {
		writeJSON(w, http.StatusOK, map[string]any{"valid": true, "local": true})
		return
	}
	if allowed, retryAfter := s.deps.Auth.CheckRateLimit(r); !allowed {
		s.deps.Auth.WriteRateLimited(w, retryAfter)
		return
	}
	var body struct {
		Token string `json:"token"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	tok := body.Token
	if tok == "" {
		tok = ExtractToken(r)
	}
	if !s.deps.Auth.Verify(tok) {
		if blocked, retryAfter := s.deps.Auth.RecordAuthFailure(r); blocked {
			s.deps.Auth.WriteRateLimited(w, retryAfter)
			return
		}
		writeJSON(w, http.StatusUnauthorized, map[string]any{"valid": false, "error": "Ungültiger Zugangscode"})
		return
	}
	s.deps.Auth.RecordAuthSuccess(r)
	writeJSON(w, http.StatusOK, map[string]any{"valid": true})
}

func (s *Server) handleIssueStreamTicket(w http.ResponseWriter, r *http.Request) {
	ticket, err := s.deps.Auth.IssueStreamTicket()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "stream ticket could not be issued")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ticket":       ticket,
		"expiresInSec": int(streamTicketTTL.Seconds()),
	})
}

// --- System & Providers ---

func (s *Server) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	cfg := s.deps.Store.Snapshot()
	local := IsLocalRequest(r)
	info := map[string]any{
		"name":            "Zenit Ops",
		"version":         s.deps.Version,
		"port":            s.deps.Port,
		"localUrl":        s.deps.LocalURL,
		"lanUrl":          s.deps.LANURL,
		"dataDir":         s.deps.Store.DataDir(),
		"tokenPath":       s.deps.Auth.TokenPath(),
		"defaultProvider": cfg.DefaultProvider,
		"customProvider":  cfg.CustomProvider,
		"localSession":    local,
	}
	// Expose LAN access code in UI only to verified local loopback sessions so user can pair phone/tablet easily
	if local {
		info["lanAccessToken"] = s.deps.Auth.Token()
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleListProviders(w http.ResponseWriter, r *http.Request) {
	cfg := s.deps.Store.Snapshot()
	writeJSON(w, http.StatusOK, map[string]any{
		"providers":       s.deps.Registry.Statuses(),
		"defaultProvider": cfg.DefaultProvider,
		"customProvider":  cfg.CustomProvider,
	})
}

func (s *Server) handleDiscoverProviders(w http.ResponseWriter, r *http.Request) {
	statuses := s.deps.Registry.DiscoverAll(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"providers": statuses,
	})
}

func (s *Server) handleSetDefaultProvider(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Provider string `json:"provider"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Provider) == "" {
		writeErr(w, http.StatusBadRequest, "provider is required")
		return
	}
	if _, ok := s.deps.Registry.Get(body.Provider); !ok {
		writeErr(w, http.StatusBadRequest, "unknown provider")
		return
	}
	if err := s.deps.Store.SetDefaultProvider(body.Provider); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"defaultProvider": body.Provider})
}

func (s *Server) handleSetCustomProvider(w http.ResponseWriter, r *http.Request) {
	var body config.CustomProviderConfig
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := s.deps.Store.SetCustomProvider(body); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.deps.Registry.UpdateCustom(body)
	statuses := s.deps.Registry.DiscoverAll(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{
		"customProvider": body,
		"providers":      statuses,
	})
}

// --- Telemetry & Budgets ---

func (s *Server) handleTelemetrySummary(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Guardian.Summary())
}

func (s *Server) handleSystemMetrics(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Runner.SystemMetrics())
}

func (s *Server) handleUpdateBudget(w http.ResponseWriter, r *http.Request) {
	provider := r.PathValue("provider")
	var limit config.BudgetLimit
	if err := json.NewDecoder(r.Body).Decode(&limit); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := s.deps.Store.SetBudget(provider, limit); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.deps.Guardian.Check(provider))
}

// StartMetricsLoop periodically broadcasts live system metrics over the central EventBus.
func StartMetricsLoop(ctx context.Context, r *runner.Runner, b *bus.Bus, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m := r.SystemMetrics()
			b.Publish(bus.Event{
				WorkspaceID: "global",
				Provider:    "zenit-ops",
				AgentName:   "metrics",
				Type:        bus.EventMetric,
				Message:     fmt.Sprintf("CPU %.1f%% | RAM %.0fMB | Active %d | Queue %d", m.CPUPercent, m.HostMemUsedMB, m.ActiveProcesses, m.QueueLength),
				Data:        map[string]any{"metrics": m},
			})
		}
	}
}
