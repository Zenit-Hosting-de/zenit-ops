package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestAuthenticatorGenerateAndPersist(t *testing.T) {
	t.Setenv("ZENIT_OPS_TOKEN", "")
	dir := t.TempDir()

	auth1, err := NewAuthenticator(dir)
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	if len(auth1.Token()) != 8 {
		t.Fatalf("expected 8-char token, got %q (len %d)", auth1.Token(), len(auth1.Token()))
	}
	if _, err := os.Stat(filepath.Join(dir, ".access_token")); err != nil {
		t.Fatalf("expected .access_token file: %v", err)
	}

	// Second load must reuse persisted token
	auth2, err := NewAuthenticator(dir)
	if err != nil {
		t.Fatalf("second NewAuthenticator: %v", err)
	}
	if auth1.Token() != auth2.Token() {
		t.Fatalf("expected persisted token %q, got %q", auth1.Token(), auth2.Token())
	}
}

func TestAuthenticatorEnvOverride(t *testing.T) {
	t.Setenv("ZENIT_OPS_TOKEN", "CUSTOM99")
	auth, err := NewAuthenticator(t.TempDir())
	if err != nil {
		t.Fatalf("NewAuthenticator: %v", err)
	}
	if auth.Token() != "CUSTOM99" {
		t.Fatalf("expected env override CUSTOM99, got %q", auth.Token())
	}
}

func TestAuthMiddleware(t *testing.T) {
	auth := NewAuthenticatorWithToken("ABCD1234")
	protected := auth.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))

	cases := []struct {
		name       string
		remoteAddr string
		target     string
		headers    map[string]string
		wantStatus int
	}{
		{"local ipv4 loopback no token", "127.0.0.1:54321", "/api/workspaces", nil, http.StatusOK},
		{"local ipv6 loopback no token", "[::1]:54321", "/api/workspaces", nil, http.StatusOK},
		{"loopback with X-Forwarded-For requires token", "127.0.0.1:54321", "/api/workspaces", map[string]string{"X-Forwarded-For": "192.168.1.99"}, http.StatusUnauthorized},
		{"lan missing token", "192.168.1.42:54321", "/api/workspaces", nil, http.StatusUnauthorized},
		{"lan wrong bearer", "192.168.1.42:54321", "/api/workspaces", map[string]string{"Authorization": "Bearer WRONG000"}, http.StatusUnauthorized},
		{"lan valid bearer", "192.168.1.42:54321", "/api/workspaces", map[string]string{"Authorization": "Bearer ABCD1234"}, http.StatusOK},
		{"lan valid custom header", "192.168.1.42:54321", "/api/workspaces", map[string]string{"X-Zenit-Token": "ABCD1234"}, http.StatusOK},
		{"lan valid query token for WS/SSE", "192.168.1.42:54321", "/api/events/ws?token=ABCD1234", nil, http.StatusOK},
		{"lan invalid query token", "192.168.1.42:54321", "/api/events/ws?token=BAD", nil, http.StatusUnauthorized},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			req.RemoteAddr = tc.remoteAddr
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			protected.ServeHTTP(rec, req)
			if rec.Code != tc.wantStatus {
				t.Fatalf("got status %d, want %d", rec.Code, tc.wantStatus)
			}
		})
	}
}

func TestStreamTicketsLifecycleAndMiddleware(t *testing.T) {
	now := time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC)
	auth := NewAuthenticatorWithToken("TICKET99")
	auth.ticketNow = func() time.Time { return now }

	// Single-use & replay rejection
	ticket, err := auth.IssueStreamTicket()
	if err != nil {
		t.Fatalf("IssueStreamTicket: %v", err)
	}
	if ticket == "" {
		t.Fatal("expected non-empty ticket")
	}
	if !auth.ConsumeStreamTicket(ticket) {
		t.Fatal("expected first ConsumeStreamTicket to succeed")
	}
	if auth.ConsumeStreamTicket(ticket) {
		t.Fatal("expected replay ConsumeStreamTicket to fail")
	}
	if auth.ConsumeStreamTicket("") || auth.ConsumeStreamTicket("   ") {
		t.Fatal("expected empty ticket to fail")
	}

	// Expiry
	expTicket, err := auth.IssueStreamTicket()
	if err != nil {
		t.Fatalf("IssueStreamTicket (expiry): %v", err)
	}
	now = now.Add(streamTicketTTL)
	if auth.ConsumeStreamTicket(expTicket) {
		t.Fatal("expected expired ticket to fail")
	}

	// Middleware allows single-use ticket on stream routes and rejects on non-stream routes
	protected := auth.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	for _, path := range []string{"/api/events/ws", "/api/events/stream", "/api/ssh/host-1/ws"} {
		t.Run("stream_route_"+path, func(t *testing.T) {
			tk, err := auth.IssueStreamTicket()
			if err != nil {
				t.Fatalf("IssueStreamTicket: %v", err)
			}
			req := httptest.NewRequest(http.MethodGet, path+"?ticket="+tk, nil)
			req.RemoteAddr = "192.168.1.90:40000"
			rec := httptest.NewRecorder()
			protected.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("first ticket use on %s: got %d, want 200", path, rec.Code)
			}
			// Replay rejected
			reqReplay := httptest.NewRequest(http.MethodGet, path+"?ticket="+tk, nil)
			reqReplay.RemoteAddr = "192.168.1.90:40001"
			recReplay := httptest.NewRecorder()
			protected.ServeHTTP(recReplay, reqReplay)
			if recReplay.Code != http.StatusUnauthorized {
				t.Fatalf("replayed ticket on %s: got %d, want 401", path, recReplay.Code)
			}
		})
	}

	// Non-stream route must NOT accept ticket
	tkAPI, err := auth.IssueStreamTicket()
	if err != nil {
		t.Fatalf("IssueStreamTicket (non-stream): %v", err)
	}
	reqNonStream := httptest.NewRequest(http.MethodGet, "/api/workspaces?ticket="+tkAPI, nil)
	reqNonStream.RemoteAddr = "192.168.1.91:40000"
	recNonStream := httptest.NewRecorder()
	protected.ServeHTTP(recNonStream, reqNonStream)
	if recNonStream.Code != http.StatusUnauthorized {
		t.Fatalf("non-stream route with ticket: got %d, want 401", recNonStream.Code)
	}

	// Cap eviction keeps active map bounded
	for i := 0; i < maxActiveStreamTickets+10; i++ {
		if _, err := auth.IssueStreamTicket(); err != nil {
			t.Fatalf("IssueStreamTicket cap %d: %v", i, err)
		}
	}
	auth.ticketsMu.Lock()
	count := len(auth.tickets)
	auth.ticketsMu.Unlock()
	if count > maxActiveStreamTickets {
		t.Fatalf("expected ticket store capped at %d, got %d", maxActiveStreamTickets, count)
	}
}

func TestClientRateLimitKeyProxyTrust(t *testing.T) {
	t.Run("untrusted_peer_ignores_forwarding_headers", func(t *testing.T) {
		t.Setenv("ZENIT_TRUST_PROXY", "")
		req := httptest.NewRequest(http.MethodGet, "/api/workspaces", nil)
		req.RemoteAddr = "192.168.1.55:54321"
		req.Header.Set("X-Real-IP", "203.0.113.10")
		req.Header.Set("X-Forwarded-For", "198.51.100.20, 10.0.0.1")
		if got := clientRateLimitKey(req); got != "192.168.1.55" {
			t.Fatalf("untrusted proxy: got %q, want 192.168.1.55", got)
		}
	})

	t.Run("loopback_proxy_prefers_xff_over_x_real_ip", func(t *testing.T) {
		t.Setenv("ZENIT_TRUST_PROXY", "")
		req := httptest.NewRequest(http.MethodGet, "/api/workspaces", nil)
		req.RemoteAddr = "127.0.0.1:54321"
		req.Header.Set("X-Real-IP", "203.0.113.10")
		req.Header.Set("X-Forwarded-For", "198.51.100.20")
		if got := clientRateLimitKey(req); got != "198.51.100.20" {
			t.Fatalf("loopback proxy XFF precedence: got %q, want 198.51.100.20", got)
		}
	})

	t.Run("trusted_proxy_uses_rightmost_non_loopback_xff_hop", func(t *testing.T) {
		t.Setenv("ZENIT_TRUST_PROXY", "")
		req := httptest.NewRequest(http.MethodGet, "/api/workspaces", nil)
		req.RemoteAddr = "127.0.0.1:54321"
		req.Header.Set("X-Real-IP", "198.51.100.77")
		req.Header.Set("X-Forwarded-For", "1.2.3.4, 203.0.113.9")
		if got := clientRateLimitKey(req); got != "203.0.113.9" {
			t.Fatalf("spoofed leftmost XFF: got %q, want 203.0.113.9", got)
		}

		// Trailing loopback hop is skipped in favor of rightmost non-loopback hop.
		reqLoop := httptest.NewRequest(http.MethodGet, "/api/workspaces", nil)
		reqLoop.RemoteAddr = "127.0.0.1:54321"
		reqLoop.Header.Set("X-Forwarded-For", "1.2.3.4, 203.0.113.9, 127.0.0.1")
		if got := clientRateLimitKey(reqLoop); got != "203.0.113.9" {
			t.Fatalf("trailing loopback XFF: got %q, want 203.0.113.9", got)
		}

		// All-loopback chain falls back to rightmost valid loopback hop.
		reqAllLoop := httptest.NewRequest(http.MethodGet, "/api/workspaces", nil)
		reqAllLoop.RemoteAddr = "127.0.0.1:54321"
		reqAllLoop.Header.Set("X-Forwarded-For", "::1, 127.0.0.1")
		if got := clientRateLimitKey(reqAllLoop); got != "127.0.0.1" {
			t.Fatalf("all-loopback XFF: got %q, want 127.0.0.1", got)
		}

		// Multiple X-Forwarded-For header lines are evaluated right to left.
		reqMulti := httptest.NewRequest(http.MethodGet, "/api/workspaces", nil)
		reqMulti.RemoteAddr = "127.0.0.1:54321"
		reqMulti.Header.Add("X-Forwarded-For", "1.2.3.4")
		reqMulti.Header.Add("X-Forwarded-For", "203.0.113.9")
		if got := clientRateLimitKey(reqMulti); got != "203.0.113.9" {
			t.Fatalf("multi-header XFF: got %q, want 203.0.113.9", got)
		}
	})

	t.Run("loopback_proxy_uses_x_real_ip_only_when_xff_missing_or_invalid", func(t *testing.T) {
		t.Setenv("ZENIT_TRUST_PROXY", "")
		req := httptest.NewRequest(http.MethodGet, "/api/workspaces", nil)
		req.RemoteAddr = "127.0.0.1:54321"
		req.Header.Set("X-Real-IP", "203.0.113.10")
		req.Header.Set("X-Forwarded-For", "not-an-ip, still-invalid")
		if got := clientRateLimitKey(req); got != "203.0.113.10" {
			t.Fatalf("loopback proxy X-Real-IP fallback: got %q, want 203.0.113.10", got)
		}
	})

	t.Run("trusted_proxy_falls_back_to_remote_addr_if_headers_invalid", func(t *testing.T) {
		t.Setenv("ZENIT_TRUST_PROXY", "true")
		req := httptest.NewRequest(http.MethodGet, "/api/workspaces", nil)
		req.RemoteAddr = "10.0.0.2:12345"
		req.Header.Set("X-Real-IP", "invalid")
		req.Header.Set("X-Forwarded-For", "also-invalid, still-invalid")
		if got := clientRateLimitKey(req); got != "10.0.0.2" {
			t.Fatalf("trusted proxy invalid headers: got %q, want 10.0.0.2", got)
		}
	})

	t.Run("env_trusted_proxy_accepts_ipv6_canonical", func(t *testing.T) {
		t.Setenv("ZENIT_TRUST_PROXY", "1")
		req := httptest.NewRequest(http.MethodGet, "/api/workspaces", nil)
		req.RemoteAddr = "10.0.0.2:12345"
		req.Header.Set("X-Forwarded-For", "10.0.0.2, 2001:0db8::0001")
		if got := clientRateLimitKey(req); got != "2001:db8::1" {
			t.Fatalf("trusted proxy IPv6 XFF: got %q, want 2001:db8::1", got)
		}
	})
}

func TestIsLocalRequestRejectsForwardingHeaders(t *testing.T) {
	headers := []struct {
		name  string
		value string
	}{
		{"X-Forwarded-For", "203.0.113.9"},
		{"X-Forwarded-Host", "ops.example.com"},
		{"X-Forwarded-Proto", "https"},
		{"X-Real-IP", "203.0.113.9"},
		{"Forwarded", "for=203.0.113.9"},
	}

	for _, hdr := range headers {
		t.Run(hdr.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/workspaces", nil)
			req.RemoteAddr = "127.0.0.1:54321"
			req.Header.Set(hdr.name, hdr.value)
			if IsLocalRequest(req) {
				t.Fatalf("expected IsLocalRequest to be false when %s is set", hdr.name)
			}
		})
	}

	t.Run("empty_first_header_with_populated_second_value", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/workspaces", nil)
		req.RemoteAddr = "127.0.0.1:54321"
		req.Header.Add("X-Forwarded-Host", "   ")
		req.Header.Add("X-Forwarded-Host", "ops.example.com")
		if IsLocalRequest(req) {
			t.Fatalf("expected IsLocalRequest to be false when any X-Forwarded-Host value is non-empty")
		}
	})
}
