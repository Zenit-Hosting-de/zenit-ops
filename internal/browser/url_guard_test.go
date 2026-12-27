package browser

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/gorilla/websocket"
)

func TestValidateTargetURLHardenedSSRFAndFailClosedDNS(t *testing.T) {
	t.Setenv("ZENIT_OPS_PORT", "")
	t.Setenv("ZENIT_OPS_URL", "")
	RegisterSelfListenAddr("")
	t.Cleanup(func() { RegisterSelfListenAddr("") })

	mgr := NewManager(t.TempDir())
	defer func() { _ = mgr.Close() }()

	ctx := context.Background()

	blocked := []struct {
		name string
		url  string
	}{
		// Metadata hostnames (delegated to netguard)
		{"metadata bare", "http://metadata/"},
		{"metadata azure", "http://metadata.azure.internal/metadata/instance"},
		{"metadata google subdomain", "http://sub.metadata.google.internal/computeMetadata/v1/"},
		{"metadata google trailing dot", "http://metadata.google.internal./computeMetadata/v1/"},
		// IPv6 zone IDs (WithZone("") stripping)
		{"fe80 zone id", "http://[fe80::1%25eth0]/"},
		{"fd00 ec2 zone id", "http://[fd00:ec2::254%25eth0]/latest/meta-data/"},
		{"nat64 zone id", "http://[64:ff9b::169.254.169.254%25eth0]/"},
		{"unspecified ipv6 zone id", "http://[::%25eth0]:4200/"},
		{"loopback ipv6 zone id self port", "http://[::1%25lo]:3333/api/health"},
		// NAT64 well-known prefix (64:ff9b::/96)
		{"nat64 imds dotted", "http://[64:ff9b::169.254.169.254]/latest/meta-data/"},
		{"nat64 imds hex", "http://[64:ff9b::a9fe:a9fe]/"},
		// Unspecified addresses (IsUnspecified)
		{"unspecified ipv4 any port", "http://0.0.0.0:4200/"},
		{"unspecified ipv6 any port", "http://[::]:4200/"},
		// Obfuscated numeric IPv4 literals (ParseObfuscatedIPv4)
		{"decimal imds", "http://2852039166/latest/meta-data/"},
		{"octal imds", "http://0251.0376.0251.0376/"},
		{"hex imds", "http://0xa9fea9fe/"},
		{"shorthand hex loopback", "http://0x7f.1:3333/"},
		{"octal loopback", "http://0177.0.0.1:4200/"},
		// RFC 6761 subdomain of localhost targeting default self port
		{"localhost subdomain self port", "http://app.localhost:3333/api/workspaces"},
		// Fail-closed DNS lookup for unresolvable non-literal hostnames
		{"unresolvable hostname fail closed", "http://definitely-unresolvable.invalid:4200/"},
	}

	for _, tc := range blocked {
		t.Run(tc.name, func(t *testing.T) {
			err := mgr.ValidateTargetURL(ctx, tc.url)
			if err == nil {
				t.Fatalf("ValidateTargetURL(%q) = nil, want block error", tc.url)
			}
			if tc.name == "unresolvable hostname fail closed" && !strings.Contains(strings.ToLower(err.Error()), "dns lookup failed") {
				t.Fatalf("expected DNS lookup failed error, got: %v", err)
			}
		})
	}

	// Valid loopback URLs (real local httptest server + RFC 6761 *.localhost) remain allowed.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	for _, allowed := range []string{
		srv.URL,
		"http://127.0.0.1:4200/",
		"http://localhost:4200/",
		"http://app.localhost:4200/",
		"http://[::1%25lo]:4200/",
	} {
		if err := mgr.ValidateTargetURL(ctx, allowed); err != nil {
			t.Errorf("ValidateTargetURL(%q) unexpected error: %v", allowed, err)
		}
	}

	// Helper checks for metadata, NAT64, zone ID, unspecified, and obfuscated IPv4.
	for _, h := range []string{
		"metadata",
		"metadata.azure.internal",
		"foo.metadata.google.internal",
		"64:ff9b::169.254.169.254",
		"64:ff9b::a9fe:a9fe%eth0",
		"fe80::1%eth0",
		"0.0.0.0",
		"::",
		"0251.0376.0251.0376",
		"2852039166",
		"0xa9fea9fe",
	} {
		if !browserIsBlockedMetadataHost(h) {
			t.Errorf("browserIsBlockedMetadataHost(%q) = false, want true", h)
		}
	}
	for _, addr := range []string{"64:ff9b::1", "fe80::1%eth0", "0.0.0.0", "::"} {
		if !browserIsBlockedMetadataAddr(netip.MustParseAddr(addr)) {
			t.Errorf("browserIsBlockedMetadataAddr(%q) = false, want true", addr)
		}
	}
}

func TestIsSelfTargetWildcardAndLocalInterfaceIP(t *testing.T) {
	t.Setenv("ZENIT_OPS_PORT", "")
	t.Setenv("ZENIT_OPS_URL", "")
	RegisterSelfListenAddr("")
	t.Cleanup(func() { RegisterSelfListenAddr("") })

	mgr := NewManager("")
	defer func() { _ = mgr.Close() }()

	var nonLoopbackLocal netip.Addr
	addrs, err := net.InterfaceAddrs()
	if err == nil {
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if ip == nil {
				continue
			}
			if parsed, ok := netip.AddrFromSlice(ip); ok {
				clean := parsed.WithZone("").Unmap()
				if !clean.IsLoopback() && !clean.IsUnspecified() && !browserIsBlockedMetadataAddr(clean) {
					nonLoopbackLocal = clean
					break
				}
			}
		}
	}

	mgr.SetSelfListenAddr("0.0.0.0:59993")
	if !mgr.isSelfTarget("127.0.0.1", "59993") {
		t.Error("expected loopback target on wildcard self port to be blocked")
	}
	if !mgr.isSelfTarget("::1%lo", "59993") {
		t.Error("expected zone-qualified loopback target on wildcard self port to be blocked")
	}
	if nonLoopbackLocal.IsValid() {
		if !mgr.isSelfTarget(nonLoopbackLocal.String(), "59993") {
			t.Errorf("expected local interface IP %s on wildcard self port 59993 to be blocked", nonLoopbackLocal)
		}
		if mgr.isSelfTarget(nonLoopbackLocal.String(), "59994") {
			t.Errorf("expected local interface IP %s on non-self port 59994 not to be blocked", nonLoopbackLocal)
		}
	}
	// Non-local IP must not match wildcard listener.
	if mgr.isSelfTarget("198.51.100.42", "59993") {
		t.Error("expected non-local IP 198.51.100.42 not to match wildcard listener")
	}

	// Mapped IPv4 / zone-ID equality for explicit non-loopback self listener.
	mgr.SetSelfListenAddr("10.0.0.5:59995")
	if !mgr.isSelfTarget("::ffff:10.0.0.5", "59995") {
		t.Error("expected IPv4-mapped IPv6 matching explicit self listener IP to be blocked")
	}
}

func TestManagerCloseAndLoadingFinishedWaitGroupRace(t *testing.T) {
	sess := newMockCDPSession(t, func(_ *websocket.Conn, req cdpRequest) (any, *cdpError, bool) {
		if req.Method == "Network.getResponseBody" {
			return map[string]any{"body": `{"err":"boom"}`}, nil, false
		}
		return map[string]any{}, nil, false
	}, nil)

	mgr := NewManager("")

	var wg sync.WaitGroup
	wg.Add(3)

	// Hammer Network.loadingFinished concurrently with multiple Close() calls to ensure no WaitGroup Add/Wait race.
	go func() {
		defer wg.Done()
		for i := 0; i < 200; i++ {
			mgr.handleCDPEvent(sess, "Network.responseReceived", json.RawMessage(`{"requestId":"r1","type":"Fetch","response":{"url":"http://127.0.0.1/fail","status":500,"mimeType":"application/json"}}`))
			mgr.handleCDPEvent(sess, "Network.loadingFinished", json.RawMessage(`{"requestId":"r1"}`))
		}
	}()

	for g := 0; g < 2; g++ {
		go func() {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				_ = mgr.Close()
			}
		}()
	}

	wg.Wait()
	_ = sess.close()
	_ = mgr.Close()
}
