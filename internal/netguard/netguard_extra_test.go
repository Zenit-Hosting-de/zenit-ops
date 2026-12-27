package netguard

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRegisterSelfListenAddrAndParseHostPortSpec(t *testing.T) {
	resetSelfState(t)

	// Whitespace-only clears previously registered addresses.
	RegisterSelfListenAddr("10.0.0.5:4310")
	RegisterSelfListenAddr("   \t  ")
	if len(selfListenAddrs) != 0 {
		t.Fatalf("expected whitespace registration to clear selfListenAddrs, got %v", selfListenAddrs)
	}
	if !IsSelfPort("3333") || IsSelfPort("4310") {
		t.Fatalf("expected default port 3333 to be restored after clearing")
	}

	// Duplicate registration (including surrounding whitespace) is deduplicated.
	RegisterSelfListenAddr("10.0.0.5:4310")
	RegisterSelfListenAddr("  10.0.0.5:4310  ")
	RegisterSelfListenAddr("my-zenit.internal:5555")
	RegisterSelfListenAddr("8888")
	RegisterSelfListenAddr("bare-host-no-port")
	RegisterSelfListenAddr("https://zenit-https.internal")
	RegisterSelfListenAddr("http://zenit-http.internal")
	if len(selfListenAddrs) != 6 {
		t.Fatalf("expected 6 unique registered addresses, got %d: %v", len(selfListenAddrs), selfListenAddrs)
	}

	// Hostname match is case-insensitive and ignores trailing dot.
	if !IsSelfHostPort("MY-ZENIT.INTERNAL.", "5555") {
		t.Error("expected hostname match for MY-ZENIT.INTERNAL.:5555")
	}
	if IsSelfHostPort("other.internal", "5555") {
		t.Error("did not expect non-matching hostname on registered port to match self")
	}
	if IsSelfHostPort("my-zenit.internal", "9999") {
		t.Error("did not expect matching hostname on different port to match self")
	}

	// Obfuscated and IPv4-mapped forms match registered canonical IP.
	for _, host := range []string{"0x0a000005", "10.5", "012.0.0.5", "::ffff:10.0.0.5"} {
		if !IsSelfHostPort(host, "4310") {
			t.Errorf("expected IsSelfHostPort(%q, 4310) = true", host)
		}
	}

	// Bare numeric port and implicit scheme ports are recognized.
	for _, port := range []string{"4310", "5555", "8888", "443", "80"} {
		if !IsSelfPort(port) {
			t.Errorf("expected IsSelfPort(%q) = true", port)
		}
	}
	if IsSelfPort("") || IsSelfPort("   ") || IsSelfPort("3333") {
		t.Error("expected empty, whitespace, and overridden default port 3333 to return false")
	}

	// Portless registered host alone does not override default 3333.
	ClearSelfListenAddrs()
	RegisterSelfListenAddr("bare-host-no-port")
	if !IsSelfPort("3333") {
		t.Error("expected default port 3333 to remain active when only portless host is registered")
	}
	if IsSelfHostPort("bare-host-no-port", "80") {
		t.Error("did not expect portless registration to match port 80")
	}

	// Wildcard listen does not match non-IP hostnames.
	ClearSelfListenAddrs()
	RegisterSelfListenAddr("0:7432")
	if IsSelfHostPort("example.com", "7432") {
		t.Error("did not expect wildcard listen to match public hostname")
	}
	if !IsSelfHostPort("127.0.0.1", "7432") {
		t.Error("expected wildcard listen 0:7432 to match 127.0.0.1:7432")
	}

	// IsSelfTarget edge cases.
	ClearSelfListenAddrs()
	if IsSelfTarget(nil) {
		t.Error("expected IsSelfTarget(nil) = false")
	}
	if IsSelfTarget(&url.URL{Scheme: "http", Path: "/no-host"}) {
		t.Error("expected IsSelfTarget with empty host = false")
	}
	if IsSelfHostPort("", "3333") || IsSelfHostPort("127.0.0.1", "") {
		t.Error("expected IsSelfHostPort with empty host or port = false")
	}

	// Default port resolution via IsSelfTarget with implicit http/https ports.
	RegisterSelfListenAddr("80")
	uHTTP, _ := url.Parse("http://localhost/api")
	if !IsSelfTarget(uHTTP) {
		t.Error("expected http://localhost/api to match registered port 80")
	}
	uHTTPS, _ := url.Parse("https://localhost/api")
	if IsSelfTarget(uHTTPS) {
		t.Error("did not expect https://localhost/api (443) to match registered port 80")
	}
	ClearSelfListenAddrs()
	RegisterSelfListenAddr("443")
	if !IsSelfTarget(uHTTPS) {
		t.Error("expected https://localhost/api to match registered port 443")
	}
	uIPv6, _ := url.Parse("https://[0:0:0:0:0:0:0:1]/api")
	if !IsSelfTarget(uIPv6) {
		t.Error("expected expanded IPv6 loopback on https default port to match 443")
	}

	// ZENIT_OPS_URL without port does not disable default 3333.
	ClearSelfListenAddrs()
	t.Setenv("ZENIT_OPS_URL", "bare-host-without-port")
	if !IsSelfPort("3333") {
		t.Error("expected portless ZENIT_OPS_URL to preserve default port 3333")
	}
	// ZENIT_OPS_URL with implicit https port sets explicit port 443.
	t.Setenv("ZENIT_OPS_URL", "https://zenit.example/ui")
	if !IsSelfPort("443") || IsSelfPort("3333") {
		t.Error("expected https ZENIT_OPS_URL to set explicit self port 443")
	}

	// parseHostPortSpec edge cases.
	specCases := []struct {
		spec     string
		wantHost string
		wantPort string
	}{
		{"", "", ""},
		{"   ", "", ""},
		{":8080", "", "8080"},
		{"8080", "", "8080"},
		{"127.0.0.1:4310", "127.0.0.1", "4310"},
		{"[::1]:4310", "::1", "4310"},
		{"[::]:4310", "::", "4310"},
		{"EXAMPLE.COM.:4310", "example.com", "4310"},
		{"http://example.com/path", "example.com", "80"},
		{"https://EXAMPLE.COM./path", "example.com", "443"},
		{"https://127.0.0.1:9443/api", "127.0.0.1", "9443"},
		{"http://[::1", "http://[::1", ""}, // malformed URL falls back
		{"example.com", "example.com", ""},
		{"10.0.0.5", "10.0.0.5", ""},
	}
	for _, tc := range specCases {
		gotHost, gotPort := parseHostPortSpec(tc.spec)
		if gotHost != tc.wantHost || gotPort != tc.wantPort {
			t.Errorf("parseHostPortSpec(%q) = (%q, %q), want (%q, %q)", tc.spec, gotHost, gotPort, tc.wantHost, tc.wantPort)
		}
	}
}

func TestValidateOutboundURL_EdgeCases(t *testing.T) {
	resetSelfState(t)

	// url.Parse failure.
	basePolicy := URLPolicy{AllowLoopback: true, BlockSelf: true, BlockMetadata: true}
	for _, bad := range []string{
		"http://[::1",
		"http://example.com/\x7f",
	} {
		if _, err := ValidateOutboundURL(bad, basePolicy); err == nil {
			t.Errorf("expected invalid URL %q to fail url.Parse", bad)
		}
	}

	// Additional IPv6, NAT64, IPv4-mapped, and link-local multicast metadata targets.
	metaBlocked := []string{
		"http://224.0.0.1/",
		"http://[ff02::2]/",
		"http://[fe80::1%25lo0]/",
		"http://[64:ff9b::127.0.0.1]/",
		"http://[64:ff9b::93.184.216.34]/",
		"http://[64:ff9b::1]/",
		"http://[::ffff:a9fe:a9fe%25eth0]/",
		"http://[0:0:0:0:0:ffff:6464:64c8]/", // 100.100.100.200
	}
	for _, raw := range metaBlocked {
		if _, err := ValidateOutboundURL(raw, basePolicy); err == nil {
			t.Errorf("expected metadata/NAT64/link-local URL %q to be blocked", raw)
		}
	}

	// LocalOnly with BlockMetadata=false exercises obfuscated IPv4 LocalOnly check.
	localNoMeta := URLPolicy{LocalOnly: true, BlockMetadata: false, BlockSelf: false}
	for _, raw := range []string{
		"http://0x5db8d822/", // 93.184.216.34
		"http://10.1/",       // 10.0.0.1
		"http://2852039166/", // 169.254.169.254
		"http://0/",          // 0.0.0.0
	} {
		if _, err := ValidateOutboundURL(raw, localNoMeta); err == nil {
			t.Errorf("expected obfuscated non-loopback URL %q to be blocked under LocalOnly=true", raw)
		}
	}
	for _, raw := range []string{
		"http://127.1:8080/",
		"http://0x7f000001:8080/",
		"http://0177.0.0.1:8080/",
		"http://[::ffff:7f00:1]:8080/",
		"http://[0:0:0:0:0:0:0:1]:8080/",
	} {
		if _, err := ValidateOutboundURL(raw, localNoMeta); err != nil {
			t.Errorf("expected loopback URL %q to pass LocalOnly=true, got: %v", raw, err)
		}
	}

	// !LocalOnly && !AllowLoopback with BlockMetadata=false, BlockSelf=false exercises
	// obfuscated and canonical loopback/unspecified branches.
	noLoopNoMeta := URLPolicy{LocalOnly: false, AllowLoopback: false, BlockMetadata: false, BlockSelf: false}
	for _, raw := range []string{
		"http://0.0.0.0/",
		"http://[::]/",
		"http://127.1/",
		"http://2130706433/",
		"http://0x7f000001/",
		"http://0177.0.0.1/",
		"http://0/",
		"http://0x0/",
		"http://00.00.00.00/",
	} {
		if _, err := ValidateOutboundURL(raw, noLoopNoMeta); err == nil {
			t.Errorf("expected loopback/unspecified URL %q to be blocked when AllowLoopback=false", raw)
		}
	}
	if _, err := ValidateOutboundURL("http://0x5db8d822/", noLoopNoMeta); err != nil {
		t.Errorf("expected obfuscated public IP to pass when BlockMetadata=false and AllowLoopback=false, got: %v", err)
	}
}

func TestParseObfuscatedIPv4AndMetadataEdgeCases(t *testing.T) {
	resetSelfState(t)

	valid := map[string]string{
		"00":                 "0.0.0.0",
		"0x000000007f000001": "127.0.0.1",
		"0xa9.254.0251.254":  "169.254.169.254",
		"0177.0x0.00.1":      "127.0.0.1",
		"010.0.0.1":          "8.0.0.1",
		"255.16777215":       "255.255.255.255",
		"255.255.65535":      "255.255.255.255",
		"169.254.169.0376":   "169.254.169.254",
		"10.5":               "10.0.0.5",
		"0x0a000005":         "10.0.0.5",
		"1.2.3..":            "1.2.0.3", // normalizeHost trims all trailing dots
	}
	for input, want := range valid {
		got, ok := ParseObfuscatedIPv4(input)
		if !ok || got.String() != want {
			t.Errorf("ParseObfuscatedIPv4(%q) = (%s, %v), want (%s, true)", input, got, ok, want)
		}
	}

	invalid := []string{
		"   ",
		"::1",                // canonical IPv6
		"64:ff9b::1",         // canonical NAT64 IPv6
		"fe80::1%eth0",       // canonical zoned IPv6
		"127..1",             // empty middle part
		".127.0.0.1",         // empty leading part
		"0X",                 // empty uppercase hex
		"0xgg",               // invalid hex digits
		"0x1g.0.0.1",         // invalid hex digit in 4-part form
		"040000000000",       // octal uint32 overflow (2^32)
		"0178.0.0.1",         // invalid octal digit
		"256.1",              // 2-part first byte overflow
		"1.16777216",         // 2-part second value > 0xffffff
		"1.0x1000000",        // 2-part hex overflow
		"256.0.1",            // 3-part first byte overflow
		"1.256.1",            // 3-part second byte overflow
		"1.2.65536",          // 3-part third value > 0xffff
		"1.2.0x10000",        // 3-part hex overflow
		"256.1.1.1",          // 4-part octet 0 overflow
		"1.256.1.1",          // 4-part octet 1 overflow
		"1.1.256.1",          // 4-part octet 2 overflow
		"0x100.0.0.1",        // 4-part hex octet overflow
		"0400.0.0.1",         // 4-part octal octet overflow
		"0x0000000100000000", // padded hex uint32 overflow
	}
	for _, input := range invalid {
		if got, ok := ParseObfuscatedIPv4(input); ok {
			t.Errorf("ParseObfuscatedIPv4(%q): expected ok=false, got %s", input, got)
		}
	}

	// Metadata helpers edge cases.
	if IsBlockedMetadataHost("") || IsBlockedMetadataHost("   ") {
		t.Error("expected empty/whitespace host not to be blocked as metadata")
	}
	if IsBlockedMetadataHost("foo.metadata.goog") {
		t.Error("did not expect unrelated subdomain of metadata.goog to match exact rule")
	}
	for _, h := range []string{
		"metadata.google.internal",
		"a.b.metadata.google.internal.",
		"metadata.goog",
		"metadata",
		"metadata.internal",
		"metadata.azure.internal",
		"instance-data",
		"224.0.0.1",
		"ff02::1",
		"64:ff9b::10.0.0.1",
	} {
		if !IsBlockedMetadataHost(h) {
			t.Errorf("expected IsBlockedMetadataHost(%q) = true", h)
		}
	}
	if IsBlockedMetadataAddr(netip.Addr{}) {
		t.Error("expected zero invalid netip.Addr not to be blocked")
	}
	if !IsBlockedMetadataAddr(netip.MustParseAddr("224.0.0.1")) {
		t.Error("expected IPv4 link-local multicast to be blocked")
	}
	if !IsBlockedMetadataAddr(netip.MustParseAddr("ff02::2%eth0")) {
		t.Error("expected zoned IPv6 link-local multicast to be blocked")
	}
	if !IsBlockedMetadataAddr(netip.MustParseAddr("64:ff9b::93.184.216.34")) {
		t.Error("expected NAT64 well-known prefix to be blocked even with public embedded IPv4")
	}

	// Helper coverage for local interface, unspecified, and loopback checks.
	if isLocalInterfaceIP(netip.Addr{}) {
		t.Error("expected invalid addr not to match local interface")
	}
	if isLocalInterfaceIP(netip.MustParseAddr("93.184.216.34")) {
		t.Error("expected public IP not to match local interface")
	}
	if !isUnspecifiedHost("") || !isUnspecifiedHost("0x0") || !isUnspecifiedHost("::ffff:0.0.0.0") {
		t.Error("expected empty, 0x0, and ::ffff:0.0.0.0 to be unspecified")
	}
	if isUnspecifiedHost("127.0.0.1") || isUnspecifiedHost("example.com") {
		t.Error("did not expect 127.0.0.1 or example.com to be unspecified")
	}
	if !isLoopbackOrUnspecifiedHost("127.1") || !isLoopbackOrUnspecifiedHost("0x0") || !isLoopbackOrUnspecifiedHost("::ffff:127.0.0.1") {
		t.Error("expected obfuscated/mapped loopback and unspecified hosts to match")
	}
	if isLoopbackOrUnspecifiedHost("93.184.216.34") || isLoopbackOrUnspecifiedHost("example.com") {
		t.Error("did not expect public host/IP to match loopback/unspecified")
	}
}

func TestIsCrossHostOrDowngrade_EdgeCases(t *testing.T) {
	u, _ := url.Parse("https://example.com/a")
	if IsCrossHostOrDowngrade(nil, u) || IsCrossHostOrDowngrade(u, nil) || IsCrossHostOrDowngrade(nil, nil) {
		t.Error("expected nil URL comparisons to return false")
	}

	cases := []struct {
		from string
		to   string
		want bool
	}{
		{"https://example.com./a", "https://EXAMPLE.COM/b", false},
		{"http://[::1]:80/a", "http://[::1]/b", false},
		{"http://example.com:8443/a", "https://example.com:8443/b", false},
		{"https://example.com:8443/a", "http://example.com:8443/b", true},
		{"http://example.com/a", "https://example.com/b", true},
		{"https://example.com/a", "http://example.com/b", true},
		{"https://a.example.com/a", "https://b.example.com/a", true},
	}
	for _, tc := range cases {
		fromURL, err := url.Parse(tc.from)
		if err != nil {
			t.Fatal(err)
		}
		toURL, err := url.Parse(tc.to)
		if err != nil {
			t.Fatal(err)
		}
		if got := IsCrossHostOrDowngrade(fromURL, toURL); got != tc.want {
			t.Errorf("IsCrossHostOrDowngrade(%s, %s) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestNewHardenedTransport_EdgeCases(t *testing.T) {
	resetSelfState(t)

	// Zero and negative dialTimeout default cleanly without panicking.
	for _, timeout := range []time.Duration{0, -time.Second} {
		tr := NewHardenedTransport(timeout, URLPolicy{
			AllowLoopback: true,
			BlockSelf:     true,
			BlockMetadata: true,
		})
		tr.CloseIdleConnections()
	}

	ctx := t.Context()

	// Invalid dial addresses (missing port, empty host).
	metaTr := NewHardenedTransport(time.Second, URLPolicy{
		AllowLoopback: true,
		BlockSelf:     true,
		BlockMetadata: true,
	})
	defer metaTr.CloseIdleConnections()

	for _, addr := range []string{
		"example.com",
		":8080",
		"metadata.azure.internal:80",
		"0xa9fea9fe:80",
		"[fe80::1]:80",
		"[64:ff9b::169.254.169.254]:80",
		"[::ffff:169.254.169.254]:80",
		"[fd00:ec2::254]:80",
		"100.100.100.200:80",
	} {
		conn, err := metaTr.DialContext(ctx, "tcp", addr)
		if err == nil {
			_ = conn.Close()
			t.Errorf("expected DialContext(%q) to be blocked", addr)
		}
	}

	// AllowLoopback=false blocks loopback hostname pre-lookup and loopback/unspecified IP post-lookup.
	noLoopTr := NewHardenedTransport(time.Second, URLPolicy{
		LocalOnly:     false,
		AllowLoopback: false,
		BlockSelf:     false,
		BlockMetadata: false,
	})
	defer noLoopTr.CloseIdleConnections()
	for _, addr := range []string{
		"localhost:80",
		"sub.localhost:80",
		"127.0.0.1:80",
		"[::1]:80",
		"0.0.0.0:80",
		"[::]:80",
	} {
		conn, err := noLoopTr.DialContext(ctx, "tcp", addr)
		if err == nil {
			_ = conn.Close()
			t.Errorf("expected no-loopback DialContext(%q) to be blocked", addr)
		}
	}

	// Pre-canceled context deterministically triggers DNS lookup failure.
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if conn, err := metaTr.DialContext(canceledCtx, "tcp", "example.com:80"); err == nil {
		_ = conn.Close()
		t.Error("expected DialContext with canceled context to fail DNS lookup")
	}

	// Dial failure path when resolved loopback IP refuses connection.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	closedAddr := ln.Addr().String()
	_ = ln.Close()
	if conn, err := metaTr.DialContext(ctx, "tcp", closedAddr); err == nil {
		_ = conn.Close()
		t.Errorf("expected DialContext(%q) to closed port to fail", closedAddr)
	}

	// Successful dial using IPv4-mapped IPv6 literal exercises unmap path.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "mapped-ok")
	}))
	defer srv.Close()
	srvURL, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	mappedURL := "http://[::ffff:127.0.0.1]:" + srvURL.Port() + "/"
	client := NewHardenedHTTPClient(5*time.Second, 3, URLPolicy{
		AllowLoopback: true,
		BlockSelf:     true,
		BlockMetadata: true,
	})
	defer client.CloseIdleConnections()
	resp, err := client.Get(mappedURL)
	if err != nil {
		t.Fatalf("expected request to %s to succeed, got: %v", mappedURL, err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || string(body) != "mapped-ok" {
		t.Fatalf("unexpected response from mapped IPv6 loopback: %d %q", resp.StatusCode, string(body))
	}
}

func TestNewHardenedHTTPClient_RedirectCapsAndHeaderStripping(t *testing.T) {
	resetSelfState(t)

	var finalHeaders http.Header
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		finalHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	var hop2Headers http.Header
	originSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/chain":
			rem, _ := strconv.Atoi(r.URL.Query().Get("rem"))
			if rem > 0 {
				http.Redirect(w, r, fmt.Sprintf("/chain?rem=%d", rem-1), http.StatusFound)
				return
			}
			w.WriteHeader(http.StatusOK)
		case "/hop1":
			http.Redirect(w, r, "/hop2", http.StatusFound)
		case "/hop2":
			hop2Headers = r.Header.Clone()
			http.Redirect(w, r, targetSrv.URL+"/landed", http.StatusFound)
		case "/to-obf":
			http.Redirect(w, r, "http://0xa9fea9fe/latest/meta-data/", http.StatusFound)
		case "/to-nat64":
			http.Redirect(w, r, "http://[64:ff9b::169.254.169.254]/", http.StatusFound)
		case "/to-meta-host":
			http.Redirect(w, r, "http://metadata.google.internal/", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer originSrv.Close()

	policy := URLPolicy{AllowLoopback: true, BlockSelf: true, BlockMetadata: true}

	// Cap = 1: 0 redirects OK, 1 redirect fails.
	oneClient := NewHardenedHTTPClient(5*time.Second, 1, policy)
	defer oneClient.CloseIdleConnections()
	if resp, err := oneClient.Get(originSrv.URL + "/chain?rem=0"); err != nil {
		t.Fatalf("expected 0 redirects to succeed with cap=1, got: %v", err)
	} else {
		resp.Body.Close()
	}
	if resp, err := oneClient.Get(originSrv.URL + "/chain?rem=1"); err == nil {
		resp.Body.Close()
		t.Fatal("expected 1 redirect to hit cap=1")
	} else if !strings.Contains(err.Error(), "stopped after 1 redirects") {
		t.Errorf("unexpected error for cap=1: %v", err)
	}

	// Cap = 3: 2 redirects succeed, 3 redirects fail.
	threeClient := NewHardenedHTTPClient(5*time.Second, 3, policy)
	defer threeClient.CloseIdleConnections()
	if resp, err := threeClient.Get(originSrv.URL + "/chain?rem=2"); err != nil {
		t.Fatalf("expected 2 redirects to succeed with cap=3, got: %v", err)
	} else {
		resp.Body.Close()
	}
	if resp, err := threeClient.Get(originSrv.URL + "/chain?rem=3"); err == nil {
		resp.Body.Close()
		t.Fatal("expected 3 redirects to hit cap=3")
	} else if !strings.Contains(err.Error(), "stopped after 3 redirects") {
		t.Errorf("unexpected error for cap=3: %v", err)
	}

	// Negative maxRedirects defaults to 10.
	negClient := NewHardenedHTTPClient(5*time.Second, -5, policy)
	defer negClient.CloseIdleConnections()
	if resp, err := negClient.Get(originSrv.URL + "/chain?rem=10"); err == nil {
		resp.Body.Close()
		t.Fatal("expected negative maxRedirects to default to 10")
	} else if !strings.Contains(err.Error(), "stopped after 10 redirects") {
		t.Errorf("unexpected error for negative maxRedirects: %v", err)
	}

	// Redirects to obfuscated IPv4, NAT64, and metadata hostname are blocked.
	for _, path := range []string{"/to-obf", "/to-nat64", "/to-meta-host"} {
		if resp, err := threeClient.Get(originSrv.URL + path); err == nil {
			resp.Body.Close()
			t.Errorf("expected redirect %s to be blocked", path)
		} else if !strings.Contains(err.Error(), "redirect blocked") {
			t.Errorf("expected redirect blocked error for %s, got: %v", path, err)
		}
	}

	// Multi-hop redirect preserves headers on same-origin hop, strips on cross-origin hop.
	req, err := http.NewRequest(http.MethodGet, originSrv.URL+"/hop1", nil)
	if err != nil {
		t.Fatal(err)
	}
	sensitiveRaw := map[string]string{
		"authorization":       "Bearer tok",
		"proxy-authorization": "Basic abc",
		"cookie":              "sid=xyz",
		"x-api-key":           "k1",
		"x-zenit-token":       "zt1",
		"private-token":       "pt1",
		"x-auth-token":        "at1",
		"x-access-token":      "act1",
	}
	for k, v := range sensitiveRaw {
		req.Header[k] = []string{v}
	}
	req.Header.Set("X-Safe-Header", "still-here")

	resp, err := threeClient.Do(req)
	if err != nil {
		t.Fatalf("multi-hop redirect failed: %v", err)
	}
	resp.Body.Close()

	for k := range sensitiveRaw {
		if hop2Headers.Get(k) == "" {
			t.Errorf("expected same-origin hop2 to keep %s", k)
		}
		if finalHeaders.Get(k) != "" {
			t.Errorf("expected cross-origin final hop to strip %s, got %q", k, finalHeaders.Get(k))
		}
	}
	if finalHeaders.Get("X-Safe-Header") != "still-here" {
		t.Errorf("expected X-Safe-Header to survive cross-origin redirect, got %q", finalHeaders.Get("X-Safe-Header"))
	}

	// Direct CheckRedirect: empty via slice succeeds; downgrade relative to origURL strips headers
	// even when prevURL and nextURL share scheme, host, and port.
	emptyViaURL, _ := url.Parse("https://example.com/ok")
	emptyViaReq := &http.Request{URL: emptyViaURL, Header: make(http.Header)}
	emptyViaReq.Header["x-api-key"] = []string{"keep-on-empty-via"}
	if err := threeClient.CheckRedirect(emptyViaReq, nil); err != nil {
		t.Fatalf("expected CheckRedirect with empty via to succeed, got: %v", err)
	}
	if len(emptyViaReq.Header["x-api-key"]) == 0 {
		t.Error("expected empty via CheckRedirect not to strip headers")
	}

	origURL, _ := url.Parse("https://example.com:8443/start")
	midURL, _ := url.Parse("http://example.com:8443/mid")
	endURL, _ := url.Parse("http://example.com:8443/end")
	endReq := &http.Request{URL: endURL, Header: make(http.Header)}
	for k, v := range sensitiveRaw {
		endReq.Header[k] = []string{v}
	}
	endReq.Header.Set("X-Safe-Header", "keep")
	via := []*http.Request{
		{URL: origURL, Header: make(http.Header)},
		{URL: midURL, Header: make(http.Header)},
	}
	if err := threeClient.CheckRedirect(endReq, via); err != nil {
		t.Fatalf("expected origURL downgrade check to pass validation, got: %v", err)
	}
	for k := range sensitiveRaw {
		if _, exists := endReq.Header[k]; exists {
			t.Errorf("expected downgrade vs origURL to strip non-canonical %s", k)
		}
	}
	if endReq.Header.Get("X-Safe-Header") != "keep" {
		t.Error("expected X-Safe-Header to remain after origURL downgrade stripping")
	}
}
