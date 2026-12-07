package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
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
			req.Host = "127.0.0.1:3333"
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
