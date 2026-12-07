package mcp

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/apistudio"
)

func TestServiceHealthURLRejectsNumericAndUnresolvableHosts(t *testing.T) {
	srv, err := NewServer(Options{DataDir: t.TempDir(), WorkspacePath: t.TempDir(), Version: "guard-test"})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()
	srv.SetDaemonURL("http://127.0.0.1:4310")

	for _, raw := range []string{
		"http://2130706433:4310/api/health",
		"http://127.0.0.1:04310/api/health",
		"http://localhost.:4310/api/health",
		"http://2130706433:8080/health",
		"http://0x7f000001:8080/health",
		"http://0x7f.1:8080/health",
		"http://0177.0.0.1:8080/health",
		"http://127.1:8080/health",
		"http://2852039166/latest/meta-data/",
		"http://does-not-exist.invalid:8080/health",
	} {
		if _, err := srv.validateServiceHealthURL(raw); err == nil {
			t.Errorf("validateServiceHealthURL(%q) = nil, want blocked", raw)
		}
	}
	if _, err := srv.validateServiceHealthURL("http://127.0.0.1:8080/health"); err != nil {
		t.Errorf("canonical loopback dev port must stay allowed, got %v", err)
	}
}

// The stdio MCP process has no registered self address, so redirect hops and port spellings
// must be checked against the daemon URL as well.
func TestAPIRequestBlocksSelfViaRedirectAndPortSpelling(t *testing.T) {
	t.Setenv("ZENIT_OPS_URL", "")
	t.Setenv("ZENIT_OPS_PORT", "")
	apistudio.RegisterSelfListenAddr("")

	var selfHits atomic.Int32
	self := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selfHits.Add(1)
	}))
	defer self.Close()
	dev := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, self.URL+"/api/workspaces", http.StatusTemporaryRedirect)
	}))
	defer dev.Close()

	srv, err := NewServer(Options{DataDir: t.TempDir(), WorkspacePath: t.TempDir(), Version: "guard-test"})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()
	srv.SetDaemonURL(self.URL)

	_, selfPort, _ := net.SplitHostPort(self.Listener.Addr().String())
	for _, u := range []string{dev.URL + "/login", "http://127.0.0.1:0" + selfPort + "/api/workspaces"} {
		args, _ := json.Marshal(map[string]any{"method": "POST", "url": u, "body": "{}"})
		if res := srv.toolAPIRequest(context.Background(), args); !res.IsError {
			t.Errorf("toolAPIRequest(%q) must be blocked, got %+v", u, res)
		}
	}
	if n := selfHits.Load(); n != 0 {
		t.Fatalf("daemon received %d request(s) through zenit_api_request, want 0", n)
	}
}
