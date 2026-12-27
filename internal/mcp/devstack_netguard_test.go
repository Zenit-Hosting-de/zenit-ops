package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
)

func newTestDevStackServer(t *testing.T) *Server {
	t.Helper()
	t.Setenv("ZENIT_OPS_PORT", "")
	t.Setenv("ZENIT_OPS_URL", "")
	netguard.ClearSelfListenAddrs()
	t.Cleanup(netguard.ClearSelfListenAddrs)

	srv, err := NewServer(Options{
		DataDir:       t.TempDir(),
		WorkspacePath: t.TempDir(),
		Version:       "devstack-netguard-test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	return srv
}

func TestDevStackValidateServiceHealthURL(t *testing.T) {
	srv := newTestDevStackServer(t)
	srv.SetDaemonURL("http://127.0.0.1:4310")

	allowed := []string{
		"http://127.0.0.1:8080/health",
		"http://localhost:8080/health",
		"http://localhost.:8080/health",
		"http://[::1]:8080/health",
		"https://127.0.0.1:8443/ready",
		"http://[::ffff:127.0.0.1]:8080/health",
		"  http://127.0.0.1:8080/health  ",
	}
	for _, raw := range allowed {
		if _, err := srv.validateServiceHealthURL(raw); err != nil {
			t.Errorf("validateServiceHealthURL(%q) unexpectedly failed: %v", raw, err)
		}
	}

	rejected := []struct {
		name string
		raw  string
	}{
		{"empty", ""},
		{"file scheme", "file:///etc/passwd"},
		{"non-loopback ipv4 private", "http://10.0.0.1:8080/health"},
		{"non-loopback ipv4 public", "http://8.8.8.8/health"},
		{"non-loopback ipv6", "http://[2001:db8::1]:8080/health"},
		{"non-loopback hostname", "http://example.com/health"},
		{"nip.io hostname", "http://127.0.0.1.nip.io/health"},
		{"unspecified ipv4", "http://0.0.0.0:8080/health"},
		{"unspecified ipv6", "http://[::]:8080/health"},
		{"obfuscated loopback hex", "http://0x7f000001:8080/health"},
		{"obfuscated loopback decimal", "http://2130706433:8080/health"},
		{"aws imds ipv4", "http://169.254.169.254/latest/meta-data/"},
		{"aws imds mapped ipv6", "http://[::ffff:169.254.169.254]/latest/meta-data/"},
		{"aws imds ipv6", "http://[fd00:ec2::254]/latest/meta-data/"},
		{"link-local ipv6", "http://[fe80::1]/health"},
		{"alibaba metadata", "http://100.100.100.200/latest/meta-data/"},
		{"gcp metadata hostname", "http://metadata.google.internal/computeMetadata/v1/"},
		{"gcp metadata subdomain", "http://sub.metadata.google.internal/computeMetadata/v1/"},
		{"azure metadata hostname", "http://metadata.azure.internal/metadata/instance"},
		{"self default port 3333", "http://127.0.0.1:3333/api/health"},
		{"self daemonURL ipv4", "http://127.0.0.1:4310/api/health"},
		{"self daemonURL localhost", "http://localhost:4310/api/workspaces"},
		{"self daemonURL ipv6", "http://[::1]:4310/api/health"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := srv.validateServiceHealthURL(tc.raw); err == nil {
				t.Fatalf("validateServiceHealthURL(%q) succeeded, expected rejection", tc.raw)
			}
			// Ensure toolServiceLogs rejects upfront with IsError.
			rawArgs, _ := json.Marshal(map[string]any{"healthUrl": tc.raw})
			if tc.raw != "" {
				if res := srv.toolServiceLogs(context.Background(), rawArgs); !res.IsError {
					t.Fatalf("toolServiceLogs(%q) did not return error", tc.raw)
				}
			}
		})
	}
}

func TestProbeHTTPHealthDetailedLoopbackAndStatus(t *testing.T) {
	srv := newTestDevStackServer(t)

	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer okSrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	ok, code, latencyMs, errMsg := srv.probeHTTPHealthDetailed(ctx, " "+okSrv.URL+" ")
	if !ok || code != http.StatusOK || errMsg != "" {
		t.Fatalf("expected 200 OK probe, got ok=%v code=%d latencyMs=%d err=%q", ok, code, latencyMs, errMsg)
	}
	if latencyMs < 1 {
		t.Fatalf("expected measurable latencyMs >= 1, got %d", latencyMs)
	}

	failSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer failSrv.Close()

	ok, code, _, errMsg = srv.probeHTTPHealthDetailed(ctx, failSrv.URL)
	if ok || code != http.StatusServiceUnavailable || errMsg != "" {
		t.Fatalf("expected 503 non-OK without transport error, got ok=%v code=%d err=%q", ok, code, errMsg)
	}

	// Ensure loopback-to-loopback redirect works cleanly.
	redirOK := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, okSrv.URL, http.StatusFound)
	}))
	defer redirOK.Close()

	ok, code, _, errMsg = srv.probeHTTPHealthDetailed(ctx, redirOK.URL)
	if !ok || code != http.StatusOK || errMsg != "" {
		t.Fatalf("expected loopback redirect probe to succeed with 200, got ok=%v code=%d err=%q", ok, code, errMsg)
	}

	// Verify caller context deadline exceeding the 2s dial timeout is preserved.
	slowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slowSrv.Close()

	slowCtx, slowCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer slowCancel()
	ok, code, latencyMs, errMsg = srv.probeHTTPHealthDetailed(slowCtx, slowSrv.URL)
	if !ok || code != http.StatusOK || errMsg != "" {
		t.Fatalf("expected 3s context deadline to allow 2.2s response, got ok=%v code=%d latencyMs=%d err=%q", ok, code, latencyMs, errMsg)
	}
}

func TestProbeHTTPHealthDetailedRedirectsAndGuards(t *testing.T) {
	srv := newTestDevStackServer(t)
	srv.SetDaemonURL("http://127.0.0.1:4310")

	blockedTargets := []struct {
		name   string
		target string
	}{
		{"imds", "http://169.254.169.254/latest/meta-data/"},
		{"non-loopback ip", "http://10.0.0.1:8080/health"},
		{"non-loopback host", "http://example.com/health"},
		{"self daemonURL", "http://127.0.0.1:4310/api/health"},
		{"self default port", "http://127.0.0.1:3333/api/health"},
	}

	for _, tc := range blockedTargets {
		t.Run(tc.name, func(t *testing.T) {
			redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, tc.target, http.StatusFound)
			}))
			defer redirSrv.Close()

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			ok, code, _, errMsg := srv.probeHTTPHealthDetailed(ctx, redirSrv.URL)
			if ok || code != 0 {
				t.Fatalf("redirect to %s should fail before connecting, got ok=%v code=%d err=%q", tc.target, ok, code, errMsg)
			}
			if !strings.Contains(strings.ToLower(errMsg), "block") {
				t.Fatalf("expected block error message for redirect to %s, got %q", tc.target, errMsg)
			}
		})
	}

	// Verify max redirects limit (5).
	loopSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var hop int
		_, _ = fmt.Sscanf(r.URL.Query().Get("hop"), "%d", &hop)
		if hop >= 10 {
			w.WriteHeader(http.StatusOK)
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/?hop=%d", hop+1), http.StatusFound)
	}))
	defer loopSrv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ok, code, _, errMsg := srv.probeHTTPHealthDetailed(ctx, loopSrv.URL+"/?hop=0")
	if ok || code != 0 || errMsg == "" {
		t.Fatalf("expected redirect limit failure, got ok=%v code=%d err=%q", ok, code, errMsg)
	}
	if !strings.Contains(strings.ToLower(errMsg), "redirect") {
		t.Fatalf("expected redirect limit error message, got %q", errMsg)
	}
}

func TestProbeHTTPHealthDetailedSelfSSRF(t *testing.T) {
	srv := newTestDevStackServer(t)

	hit := false
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		w.WriteHeader(http.StatusOK)
	}))
	defer selfSrv.Close()

	// Register self listen address in netguard directly (without setting srv.daemonURL).
	netguard.RegisterSelfListenAddr(selfSrv.Listener.Addr().String())

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	ok, code, _, errMsg := srv.probeHTTPHealthDetailed(ctx, selfSrv.URL+"/api/health")
	if ok || code != 0 || !strings.Contains(strings.ToLower(errMsg), "self-ssrf") {
		t.Fatalf("expected netguard self-SSRF rejection, got ok=%v code=%d err=%q", ok, code, errMsg)
	}
	if hit {
		t.Fatalf("self server should never have been reached")
	}

	// Redirect from a separate loopback server to the registered self listen address must also be blocked.
	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, selfSrv.URL+"/api/health", http.StatusFound)
	}))
	defer redirSrv.Close()

	parsedSelf, err := url.Parse(selfSrv.URL)
	if err != nil {
		t.Fatalf("url.Parse(selfSrv.URL): %v", err)
	}
	ok, code, _, errMsg = srv.probeHTTPHealthDetailed(ctx, redirSrv.URL)
	if ok || code != 0 || !strings.Contains(strings.ToLower(errMsg), "self-ssrf") {
		t.Fatalf("expected redirect to %s to be blocked by self-SSRF, got ok=%v code=%d err=%q", parsedSelf.Host, ok, code, errMsg)
	}
	if hit {
		t.Fatalf("self server should never have been reached via redirect")
	}
}
