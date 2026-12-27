package server

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestAuthTokenPersistencePermissions(t *testing.T) {
	t.Run("creates_nested_dir_and_token_with_private_modes", func(t *testing.T) {
		t.Setenv("ZENIT_OPS_TOKEN", "")
		base := t.TempDir()
		dataDir := filepath.Join(base, "nested", "data")

		auth, err := NewAuthenticator(dataDir)
		if err != nil {
			t.Fatalf("NewAuthenticator: %v", err)
		}
		tok := auth.Token()
		if len(tok) != 8 {
			t.Fatalf("token len = %d, want 8 (%q)", len(tok), tok)
		}
		for i := 0; i < len(tok); i++ {
			if !strings.ContainsRune(tokenAlphabet, rune(tok[i])) {
				t.Fatalf("token %q contains unexpected char %q", tok, tok[i])
			}
		}

		wantPath := filepath.Join(dataDir, ".access_token")
		if auth.TokenPath() != wantPath {
			t.Fatalf("TokenPath() = %q, want %q", auth.TokenPath(), wantPath)
		}

		dirInfo, err := os.Stat(dataDir)
		if err != nil {
			t.Fatalf("stat dataDir: %v", err)
		}
		if got := dirInfo.Mode().Perm(); got != 0o700 {
			t.Fatalf("dataDir perm = %04o, want 0700", got)
		}

		fileInfo, err := os.Stat(wantPath)
		if err != nil {
			t.Fatalf("stat token file: %v", err)
		}
		if got := fileInfo.Mode().Perm(); got != 0o600 {
			t.Fatalf(".access_token perm = %04o, want 0600", got)
		}

		raw, err := os.ReadFile(wantPath)
		if err != nil {
			t.Fatalf("read token file: %v", err)
		}
		if string(raw) != tok+"\n" {
			t.Fatalf("token file content = %q, want %q", string(raw), tok+"\n")
		}

		entries, err := os.ReadDir(dataDir)
		if err != nil {
			t.Fatalf("readdir dataDir: %v", err)
		}
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), ".tmp") {
				t.Fatalf("unexpected leftover temp file: %s", entry.Name())
			}
		}
	})

	t.Run("rewrites_whitespace_token_atomically_with_0600", func(t *testing.T) {
		t.Setenv("ZENIT_OPS_TOKEN", "")
		dir := t.TempDir()
		tokenPath := filepath.Join(dir, ".access_token")
		if err := os.WriteFile(tokenPath, []byte("   \n\t "), 0o644); err != nil {
			t.Fatalf("seed empty token file: %v", err)
		}

		auth, err := NewAuthenticator(dir)
		if err != nil {
			t.Fatalf("NewAuthenticator: %v", err)
		}
		if len(auth.Token()) != 8 {
			t.Fatalf("expected regenerated 8-char token, got %q", auth.Token())
		}

		info, err := os.Stat(tokenPath)
		if err != nil {
			t.Fatalf("stat token file: %v", err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("rewritten .access_token perm = %04o, want 0600", got)
		}

		raw, err := os.ReadFile(tokenPath)
		if err != nil {
			t.Fatalf("read rewritten token file: %v", err)
		}
		if string(raw) != auth.Token()+"\n" {
			t.Fatalf("rewritten token content = %q, want %q", string(raw), auth.Token()+"\n")
		}
	})

	t.Run("reuses_trimmed_existing_token", func(t *testing.T) {
		t.Setenv("ZENIT_OPS_TOKEN", "")
		dir := t.TempDir()
		tokenPath := filepath.Join(dir, ".access_token")
		if err := os.WriteFile(tokenPath, []byte("  KEEP2345 \r\n"), 0o600); err != nil {
			t.Fatalf("seed token file: %v", err)
		}

		auth, err := NewAuthenticator(dir)
		if err != nil {
			t.Fatalf("NewAuthenticator: %v", err)
		}
		if auth.Token() != "KEEP2345" {
			t.Fatalf("Token() = %q, want KEEP2345", auth.Token())
		}
		if auth.TokenPath() != tokenPath {
			t.Fatalf("TokenPath() = %q, want %q", auth.TokenPath(), tokenPath)
		}
	})

	t.Run("env_override_skips_disk_persistence", func(t *testing.T) {
		t.Setenv("ZENIT_OPS_TOKEN", "  ENVTOK99  ")
		dir := filepath.Join(t.TempDir(), "should-not-exist")

		auth, err := NewAuthenticator(dir)
		if err != nil {
			t.Fatalf("NewAuthenticator: %v", err)
		}
		if auth.Token() != "ENVTOK99" {
			t.Fatalf("Token() = %q, want ENVTOK99", auth.Token())
		}
		if auth.TokenPath() != "" {
			t.Fatalf("TokenPath() = %q, want empty when using env override", auth.TokenPath())
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("expected dataDir not to be created on env override, stat err = %v", err)
		}
	})

	t.Run("errors_when_datadir_is_regular_file", func(t *testing.T) {
		t.Setenv("ZENIT_OPS_TOKEN", "")
		filePath := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(filePath, []byte("x"), 0o600); err != nil {
			t.Fatalf("create blocking file: %v", err)
		}
		if _, err := NewAuthenticator(filePath); err == nil {
			t.Fatal("expected error when dataDir is a regular file")
		}
	})
}

func TestStreamTicketEdgeCases(t *testing.T) {
	t.Run("nil_authenticator", func(t *testing.T) {
		var auth *Authenticator
		if _, err := auth.IssueStreamTicket(); err == nil {
			t.Fatal("expected error from nil Authenticator.IssueStreamTicket")
		}
		if auth.ConsumeStreamTicket("anything") {
			t.Fatal("expected false from nil Authenticator.ConsumeStreamTicket")
		}
	})

	t.Run("whitespace_trim_and_unknown_ticket", func(t *testing.T) {
		auth := NewAuthenticatorWithToken("TICKET01")
		if auth.ConsumeStreamTicket("does-not-exist") {
			t.Fatal("expected unknown ticket to fail")
		}
		tk, err := auth.IssueStreamTicket()
		if err != nil {
			t.Fatalf("IssueStreamTicket: %v", err)
		}
		if !auth.ConsumeStreamTicket("  " + tk + "\t\n") {
			t.Fatal("expected trimmed valid ticket to succeed")
		}
		if auth.ConsumeStreamTicket(tk) {
			t.Fatal("expected already-consumed ticket to fail")
		}
	})

	t.Run("ttl_boundary_and_no_resurrection", func(t *testing.T) {
		base := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
		now := base
		auth := NewAuthenticatorWithToken("TICKET02")
		auth.ticketNow = func() time.Time { return now }

		tkValid, err := auth.IssueStreamTicket()
		if err != nil {
			t.Fatalf("IssueStreamTicket (valid): %v", err)
		}
		now = base.Add(streamTicketTTL - time.Nanosecond)
		if !auth.ConsumeStreamTicket(tkValid) {
			t.Fatal("expected ticket to remain valid 1ns before TTL")
		}

		now = base
		tkExp, err := auth.IssueStreamTicket()
		if err != nil {
			t.Fatalf("IssueStreamTicket (exp): %v", err)
		}
		now = base.Add(streamTicketTTL)
		if auth.ConsumeStreamTicket(tkExp) {
			t.Fatal("expected ticket to expire exactly at TTL")
		}
		// Moving clock backward must not resurrect the deleted expired ticket.
		now = base
		if auth.ConsumeStreamTicket(tkExp) {
			t.Fatal("expected deleted expired ticket not to be resurrected")
		}
	})

	t.Run("issue_purges_expired_and_evicts_oldest_at_cap", func(t *testing.T) {
		now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
		auth := NewAuthenticatorWithToken("TICKET03")
		auth.ticketNow = func() time.Time { return now }

		stale, err := auth.IssueStreamTicket()
		if err != nil {
			t.Fatalf("IssueStreamTicket (stale): %v", err)
		}
		now = now.Add(streamTicketTTL + time.Second)
		fresh, err := auth.IssueStreamTicket()
		if err != nil {
			t.Fatalf("IssueStreamTicket (fresh): %v", err)
		}
		auth.ticketsMu.Lock()
		_, stalePresent := auth.tickets[stale]
		_, freshPresent := auth.tickets[fresh]
		auth.ticketsMu.Unlock()
		if stalePresent {
			t.Fatal("expected expired ticket to be purged during IssueStreamTicket")
		}
		if !freshPresent {
			t.Fatal("expected fresh ticket to remain after purge")
		}
		// Consume fresh ticket so we start cleanly for oldest-eviction verification.
		if !auth.ConsumeStreamTicket(fresh) {
			t.Fatal("expected fresh ticket to be consumable")
		}

		issued := make([]string, maxActiveStreamTickets+1)
		for i := range issued {
			now = now.Add(time.Millisecond)
			tk, err := auth.IssueStreamTicket()
			if err != nil {
				t.Fatalf("IssueStreamTicket[%d]: %v", i, err)
			}
			issued[i] = tk
		}
		if auth.ConsumeStreamTicket(issued[0]) {
			t.Fatal("expected oldest ticket to be evicted when cap is exceeded")
		}
		if !auth.ConsumeStreamTicket(issued[1]) {
			t.Fatal("expected second-oldest ticket to survive eviction")
		}
		if !auth.ConsumeStreamTicket(issued[len(issued)-1]) {
			t.Fatal("expected newest ticket to survive eviction")
		}
	})

	t.Run("concurrent_consume_allows_single_winner", func(t *testing.T) {
		auth := NewAuthenticatorWithToken("TICKET04")
		tk, err := auth.IssueStreamTicket()
		if err != nil {
			t.Fatalf("IssueStreamTicket: %v", err)
		}

		const workers = 16
		start := make(chan struct{})
		var winners atomic.Int32
		var wg sync.WaitGroup
		wg.Add(workers)
		for i := 0; i < workers; i++ {
			go func() {
				defer wg.Done()
				<-start
				if auth.ConsumeStreamTicket(tk) {
					winners.Add(1)
				}
			}()
		}
		close(start)
		wg.Wait()

		if got := winners.Load(); got != 1 {
			t.Fatalf("concurrent ConsumeStreamTicket winners = %d, want 1", got)
		}
	})

	t.Run("middleware_ticket_edge_cases_and_rate_limit", func(t *testing.T) {
		auth := NewAuthenticatorWithToken("TICKET05")
		protected := auth.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusOK)
		}))

		// Blank ticket falls through to regular token verification.
		reqBlankNoTok := httptest.NewRequest(http.MethodGet, "/api/events/ws?ticket=%20%20", nil)
		reqBlankNoTok.RemoteAddr = "192.168.1.70:40000"
		recBlankNoTok := httptest.NewRecorder()
		protected.ServeHTTP(recBlankNoTok, reqBlankNoTok)
		if recBlankNoTok.Code != http.StatusUnauthorized {
			t.Fatalf("blank ticket without token: got %d, want 401", recBlankNoTok.Code)
		}

		reqBlankWithTok := httptest.NewRequest(http.MethodGet, "/api/events/ws?ticket=%20%20", nil)
		reqBlankWithTok.RemoteAddr = "192.168.1.70:40001"
		reqBlankWithTok.Header.Set("Authorization", "Bearer TICKET05")
		recBlankWithTok := httptest.NewRecorder()
		protected.ServeHTTP(recBlankWithTok, reqBlankWithTok)
		if recBlankWithTok.Code != http.StatusOK {
			t.Fatalf("blank ticket with valid Bearer token: got %d, want 200", recBlankWithTok.Code)
		}

		// Invalid ticket is rejected even when a valid Bearer header is also present.
		reqInvalidWithTok := httptest.NewRequest(http.MethodGet, "/api/events/stream?ticket=bogus", nil)
		reqInvalidWithTok.RemoteAddr = "192.168.1.71:40000"
		reqInvalidWithTok.Header.Set("Authorization", "Bearer TICKET05")
		recInvalidWithTok := httptest.NewRecorder()
		protected.ServeHTTP(recInvalidWithTok, reqInvalidWithTok)
		if recInvalidWithTok.Code != http.StatusUnauthorized {
			t.Fatalf("invalid ticket with Bearer header: got %d, want 401", recInvalidWithTok.Code)
		}

		// Non-stream SSH route rejects stream ticket.
		tk, err := auth.IssueStreamTicket()
		if err != nil {
			t.Fatalf("IssueStreamTicket: %v", err)
		}
		reqNonStream := httptest.NewRequest(http.MethodGet, "/api/ssh/host-1/exec?ticket="+tk, nil)
		reqNonStream.RemoteAddr = "192.168.1.72:40000"
		recNonStream := httptest.NewRecorder()
		protected.ServeHTTP(recNonStream, reqNonStream)
		if recNonStream.Code != http.StatusUnauthorized {
			t.Fatalf("non-stream ssh exec with ticket: got %d, want 401", recNonStream.Code)
		}

		// Repeated invalid tickets trigger rate limiting (429 + Retry-After).
		for i := 0; i < defaultAuthMaxFailures; i++ {
			req := httptest.NewRequest(http.MethodGet, "/api/events/ws?ticket=bad-ticket", nil)
			req.RemoteAddr = "192.168.1.73:40000"
			rec := httptest.NewRecorder()
			protected.ServeHTTP(rec, req)
			want := http.StatusUnauthorized
			if i == defaultAuthMaxFailures-1 {
				want = http.StatusTooManyRequests
			}
			if rec.Code != want {
				t.Fatalf("attempt %d: got status %d, want %d", i+1, rec.Code, want)
			}
			if want == http.StatusTooManyRequests && rec.Header().Get("Retry-After") == "" {
				t.Fatal("expected Retry-After header on 429 response")
			}
		}
	})
}

func TestTrustedProxyParsing(t *testing.T) {
	t.Run("isTrustedReverseProxy_matrix", func(t *testing.T) {
		if isTrustedReverseProxy(nil) {
			t.Fatal("expected nil request not to be trusted")
		}
		t.Setenv("ZENIT_TRUST_PROXY", "")
		for _, addr := range []string{"127.0.0.1:4444", "127.0.0.5:8080", "127.0.0.1", "[::1]:4444", "::1"} {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = addr
			if !isTrustedReverseProxy(req) {
				t.Errorf("expected loopback addr %q to be trusted", addr)
			}
		}
		for _, addr := range []string{"", "10.0.0.5:4444", "192.168.1.10:4444"} {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = addr
			if isTrustedReverseProxy(req) {
				t.Errorf("expected addr %q not to be trusted when env unset", addr)
			}
		}

		for _, env := range []string{"1", "true", "TRUE", " Yes ", "On"} {
			t.Setenv("ZENIT_TRUST_PROXY", env)
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = "10.0.0.5:4444"
			if !isTrustedReverseProxy(req) {
				t.Errorf("ZENIT_TRUST_PROXY=%q: expected trusted", env)
			}
		}
		for _, env := range []string{"0", "false", "no", "off", "maybe"} {
			t.Setenv("ZENIT_TRUST_PROXY", env)
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = "10.0.0.5:4444"
			if isTrustedReverseProxy(req) {
				t.Errorf("ZENIT_TRUST_PROXY=%q: expected untrusted", env)
			}
		}
	})

	t.Run("forwardedClientIP_edge_cases", func(t *testing.T) {
		cases := []struct {
			name   string
			values []string
			want   string
		}{
			{"empty", nil, ""},
			{"only_invalid", []string{"", "   , garbage, 999.999.999.999"}, ""},
			{"bracketed_ipv6", []string{"[2001:0db8:0000::0001]"}, "2001:db8::1"},
			{"skip_invalid_and_loopback_from_right", []string{"198.51.100.1, 203.0.113.5, garbage, 127.0.0.1, ::1"}, "203.0.113.5"},
			{"all_loopback_picks_rightmost", []string{"127.0.0.1, ::1"}, "::1"},
			{"trailing_empty_header_falls_back_to_prev", []string{"198.51.100.9, 203.0.113.8", "  , invalid "}, "203.0.113.8"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				if got := forwardedClientIP(tc.values); got != tc.want {
					t.Fatalf("forwardedClientIP(%v) = %q, want %q", tc.values, got, tc.want)
				}
			})
		}
	})

	t.Run("forwardedProto", func(t *testing.T) {
		if got := forwardedProto(nil); got != "" {
			t.Fatalf("forwardedProto(nil) = %q, want empty", got)
		}
		cases := []struct {
			raw  string
			want string
		}{
			{"https", "https"},
			{"HTTPS, http", "https"},
			{" http , https ", "http"},
			{"ftp", ""},
			{"wss", ""},
			{"", ""},
		}
		for _, tc := range cases {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			if tc.raw != "" {
				req.Header.Set("X-Forwarded-Proto", tc.raw)
			}
			if got := forwardedProto(req); got != tc.want {
				t.Errorf("forwardedProto(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		}
	})

	t.Run("parseValidForwardedHost", func(t *testing.T) {
		cases := []struct {
			name     string
			raw      string
			isTLS    bool
			wantHost string
			wantPort string
			wantOK   bool
		}{
			{"http_default_port", "Ops.Example.COM", false, "ops.example.com", "80", true},
			{"https_default_port", "ops.example.com", true, "ops.example.com", "443", true},
			{"explicit_port_first_value", "ops.example.com:8443, evil.example", true, "ops.example.com", "8443", true},
			{"ipv6_with_port", "[::1]:8443", true, "::1", "8443", true},
			{"empty", "", false, "", "", false},
			{"reject_path", "ops.example.com/evil", true, "", "", false},
			{"reject_query", "ops.example.com?x=1", true, "", "", false},
			{"reject_fragment", "ops.example.com#frag", true, "", "", false},
			{"reject_userinfo", "user@ops.example.com", true, "", "", false},
			{"reject_backslash", `ops.example.com\evil`, true, "", "", false},
			{"reject_whitespace", "ops.example.com bad", true, "", "", false},
			{"reject_port_zero", "ops.example.com:0", true, "", "", false},
			{"reject_port_overflow", "ops.example.com:65536", true, "", "", false},
			{"reject_port_non_numeric", "ops.example.com:abc", true, "", "", false},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				host, port, ok := parseValidForwardedHost(tc.raw, tc.isTLS)
				if ok != tc.wantOK || host != tc.wantHost || port != tc.wantPort {
					t.Fatalf("parseValidForwardedHost(%q, %v) = (%q, %q, %v), want (%q, %q, %v)",
						tc.raw, tc.isTLS, host, port, ok, tc.wantHost, tc.wantPort, tc.wantOK)
				}
			})
		}
	})

	t.Run("clientRateLimitKey_edge_cases", func(t *testing.T) {
		if got := clientRateLimitKey(nil); got != "" {
			t.Fatalf("clientRateLimitKey(nil) = %q, want empty", got)
		}
		t.Setenv("ZENIT_TRUST_PROXY", "")

		reqRealIPv6 := httptest.NewRequest(http.MethodGet, "/", nil)
		reqRealIPv6.RemoteAddr = "127.0.0.1:50000"
		reqRealIPv6.Header.Set("X-Real-IP", "[2001:0db8::0002]")
		if got := clientRateLimitKey(reqRealIPv6); got != "2001:db8::2" {
			t.Fatalf("bracketed IPv6 X-Real-IP = %q, want 2001:db8::2", got)
		}

		reqBareIPv6 := httptest.NewRequest(http.MethodGet, "/", nil)
		reqBareIPv6.RemoteAddr = "[2001:0db8::0009]"
		if got := clientRateLimitKey(reqBareIPv6); got != "2001:db8::9" {
			t.Fatalf("bare bracketed IPv6 RemoteAddr = %q, want 2001:db8::9", got)
		}
	})

	t.Run("origin_honors_forwarded_headers_only_for_trusted_proxy", func(t *testing.T) {
		t.Setenv("ZENIT_TRUST_PROXY", "")

		trustedReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3333/api/workspaces", nil)
		trustedReq.RemoteAddr = "127.0.0.1:50000"
		trustedReq.Header.Set("X-Forwarded-Host", "ops.example.com")
		trustedReq.Header.Set("X-Forwarded-Proto", "https")
		if !isAllowedOriginWithConfig(trustedReq, "https://ops.example.com", 3333, "", "") {
			t.Fatal("expected trusted proxy forwarded https origin to be allowed")
		}
		if isAllowedOriginWithConfig(trustedReq, "http://ops.example.com", 3333, "", "") {
			t.Fatal("expected scheme mismatch against X-Forwarded-Proto to be rejected")
		}

		invalidHostReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3333/api/workspaces", nil)
		invalidHostReq.RemoteAddr = "127.0.0.1:50000"
		invalidHostReq.Header.Set("X-Forwarded-Host", "ops.example.com/evil")
		invalidHostReq.Header.Set("X-Forwarded-Proto", "https")
		if isAllowedOriginWithConfig(invalidHostReq, "https://ops.example.com", 3333, "", "") {
			t.Fatal("expected invalid X-Forwarded-Host to be rejected")
		}

		untrustedReq := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3333/api/workspaces", nil)
		untrustedReq.RemoteAddr = "192.168.1.99:50000"
		untrustedReq.Header.Set("X-Forwarded-Host", "ops.example.com")
		untrustedReq.Header.Set("X-Forwarded-Proto", "https")
		if isAllowedOriginWithConfig(untrustedReq, "https://ops.example.com", 3333, "", "") {
			t.Fatal("expected untrusted peer X-Forwarded-Host to be ignored")
		}
	})
}

func TestSecurityHeadersPolicies(t *testing.T) {
	srv := New(Dependencies{
		Auth:    NewAuthenticatorWithToken("SEC12345"),
		Port:    3333,
		Version: "test",
	})
	handler := srv.Handler()

	assertCommonHeaders := func(t *testing.T, h http.Header) {
		t.Helper()
		want := map[string]string{
			"X-Content-Type-Options":  "nosniff",
			"X-Frame-Options":         "SAMEORIGIN",
			"Referrer-Policy":         "no-referrer",
			"Permissions-Policy":      "camera=(), microphone=(), geolocation=(), payment=()",
			"Content-Security-Policy": contentSecurityPolicy,
		}
		for k, v := range want {
			if got := h.Get(k); got != v {
				t.Errorf("header %s = %q, want %q", k, got, v)
			}
		}
		hasVaryOrigin := false
		for _, v := range h.Values("Vary") {
			for _, tok := range strings.Split(v, ",") {
				if strings.EqualFold(strings.TrimSpace(tok), "Origin") {
					hasVaryOrigin = true
				}
			}
		}
		if !hasVaryOrigin {
			t.Errorf("expected Vary header to include Origin, got %v", h.Values("Vary"))
		}
	}

	t.Run("api_plain_http_no_hsts_and_no_store", func(t *testing.T) {
		t.Setenv("ZENIT_TRUST_PROXY", "")
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3333/api/health", nil)
		req.RemoteAddr = "127.0.0.1:45000"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
		assertCommonHeaders(t, rec.Header())
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("Cache-Control = %q, want no-store", got)
		}
		if got := rec.Header().Get("Strict-Transport-Security"); got != "" {
			t.Errorf("unexpected HSTS on plain HTTP: %q", got)
		}
	})

	t.Run("non_api_sets_headers_without_forced_no_store", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:3333/", nil)
		req.RemoteAddr = "127.0.0.1:45001"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		assertCommonHeaders(t, rec.Header())
		if got := rec.Header().Get("Cache-Control"); got == "no-store" {
			t.Errorf("non-API route should not force Cache-Control: no-store")
		}
	})

	t.Run("hsts_matrix", func(t *testing.T) {
		cases := []struct {
			name       string
			envProxy   string
			remoteAddr string
			fwdProto   string
			directTLS  bool
			wantHSTS   bool
		}{
			{"direct_tls", "", "192.168.1.50:45000", "", true, true},
			{"loopback_proxy_https", "", "127.0.0.1:45000", "https", false, true},
			{"env_trusted_proxy_https", "true", "10.0.0.2:45000", "https", false, true},
			{"loopback_proxy_http", "", "127.0.0.1:45000", "http", false, false},
			{"loopback_proxy_invalid_proto", "", "127.0.0.1:45000", "ftp", false, false},
			{"untrusted_proxy_https", "", "192.168.1.50:45000", "https", false, false},
		}
		const wantHSTSVal = "max-age=31536000; includeSubDomains"
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				t.Setenv("ZENIT_TRUST_PROXY", tc.envProxy)
				req := httptest.NewRequest(http.MethodGet, "http://ops.example/api/health", nil)
				req.RemoteAddr = tc.remoteAddr
				if tc.fwdProto != "" {
					req.Header.Set("X-Forwarded-Proto", tc.fwdProto)
				}
				if tc.directTLS {
					req.TLS = &tls.ConnectionState{}
				}
				rec := httptest.NewRecorder()
				handler.ServeHTTP(rec, req)
				assertCommonHeaders(t, rec.Header())
				got := rec.Header().Get("Strict-Transport-Security")
				if tc.wantHSTS && got != wantHSTSVal {
					t.Errorf("Strict-Transport-Security = %q, want %q", got, wantHSTSVal)
				}
				if !tc.wantHSTS && got != "" {
					t.Errorf("Strict-Transport-Security = %q, want empty", got)
				}
			})
		}
	})

	t.Run("preflight_and_csrf_reject_preserve_headers_and_block_cors", func(t *testing.T) {
		reqAllowed := httptest.NewRequest(http.MethodOptions, "http://127.0.0.1:3333/api/workspaces", nil)
		reqAllowed.RemoteAddr = "127.0.0.1:45002"
		reqAllowed.Header.Set("Origin", "http://127.0.0.1:3333")
		recAllowed := httptest.NewRecorder()
		handler.ServeHTTP(recAllowed, reqAllowed)
		if recAllowed.Code != http.StatusNoContent {
			t.Fatalf("allowed OPTIONS status = %d, want 204", recAllowed.Code)
		}
		assertCommonHeaders(t, recAllowed.Header())
		if got := recAllowed.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:3333" {
			t.Errorf("ACAO = %q, want http://127.0.0.1:3333", got)
		}

		reqBlocked := httptest.NewRequest(http.MethodOptions, "http://127.0.0.1:3333/api/workspaces", nil)
		reqBlocked.RemoteAddr = "127.0.0.1:45003"
		reqBlocked.Header.Set("Origin", "https://evil.example")
		recBlocked := httptest.NewRecorder()
		handler.ServeHTTP(recBlocked, reqBlocked)
		if recBlocked.Code != http.StatusForbidden {
			t.Fatalf("disallowed OPTIONS status = %d, want 403", recBlocked.Code)
		}
		assertCommonHeaders(t, recBlocked.Header())
		if got := recBlocked.Header().Get("Access-Control-Allow-Origin"); got != "" {
			t.Errorf("unexpected ACAO on blocked origin: %q", got)
		}

		reqCSRF := httptest.NewRequest(http.MethodPost, "http://127.0.0.1:3333/api/workspaces", nil)
		reqCSRF.RemoteAddr = "127.0.0.1:45004"
		reqCSRF.Header.Set("Sec-Fetch-Site", "cross-site")
		recCSRF := httptest.NewRecorder()
		handler.ServeHTTP(recCSRF, reqCSRF)
		if recCSRF.Code != http.StatusForbidden {
			t.Fatalf("cross-site POST status = %d, want 403", recCSRF.Code)
		}
		assertCommonHeaders(t, recCSRF.Header())
	})
}
