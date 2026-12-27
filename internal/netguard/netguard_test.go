package netguard

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func resetSelfState(t *testing.T) {
	t.Helper()
	ClearSelfListenAddrs()
	t.Setenv("ZENIT_OPS_PORT", "")
	t.Setenv("ZENIT_OPS_URL", "")
	t.Cleanup(ClearSelfListenAddrs)
}

func TestValidateOutboundURL_BlocksMetadataAndObfuscated(t *testing.T) {
	resetSelfState(t)
	policy := URLPolicy{
		AllowLoopback: true,
		BlockSelf:     true,
		BlockMetadata: true,
	}

	blocked := []string{
		// Metadata hostnames
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://METADATA.GOOGLE.INTERNAL./computeMetadata/v1/",
		"http://sub.metadata.google.internal/",
		"http://metadata.goog/",
		"http://metadata/",
		"http://metadata.internal/",
		"http://metadata.azure.internal/metadata/instance",
		"http://instance-data/latest/meta-data/",
		// Cloud IMDS & link-local IPs
		"http://169.254.169.254/latest/meta-data/",
		"http://169.254.169.254./latest/meta-data/",
		"http://169.254.0.1/",
		"http://169.254.255.254/",
		"http://100.100.100.200/latest/meta-data/",
		"http://[fd00:ec2::254]/latest/meta-data/",
		"http://[fe80::1]/",
		"http://[fe80::1%25eth0]/",
		"http://[ff02::1]/",
		// Unspecified addresses
		"http://0.0.0.0/",
		"http://0.0.0.0:8080/",
		"http://[::]/",
		"http://[::]:8080/",
		// IPv4-mapped IPv6
		"http://[::ffff:169.254.169.254]/latest/meta-data/",
		"http://[::ffff:a9fe:a9fe]/latest/meta-data/",
		"http://[0:0:0:0:0:ffff:169.254.169.254]/",
		"http://[::ffff:100.100.100.200]/",
		"http://[::ffff:0.0.0.0]/",
		"http://[::ffff:0:0]/",
		"http://[::ffff:169.254.169.254%25eth0]/",
		// NAT64 well-known prefix (RFC 6052)
		"http://[64:ff9b::169.254.169.254]/latest/meta-data/",
		"http://[64:ff9b::a9fe:a9fe]/latest/meta-data/",
		"http://[64:ff9b::169.254.169.254%25eth0]/",
		// Obfuscated decimal / hex / octal / shorthand IPv4
		"http://2852039166/latest/meta-data/",
		"http://2852039166./latest/meta-data/",
		"http://0xa9fea9fe/latest/meta-data/",
		"http://0XA9FEA9FE/latest/meta-data/",
		"http://0x00a9fea9fe/latest/meta-data/",
		"http://0xa9.0xfe.0xa9.0xfe/",
		"http://0251.0376.0251.0376/",
		"http://0251.0376.0251.0376./",
		"http://169.254.43518/",
		"http://169.16689662/",
		"http://1684300900/",
		"http://0/",
		"http://0x0/",
		"http://00.00.00.00/",
		"http://127.1:8080/",
		"http://2130706433:8080/",
		"http://0x7f000001:8080/",
		"http://0177.0.0.1:8080/",
	}

	for _, raw := range blocked {
		if _, err := ValidateOutboundURL(raw, policy); err == nil {
			t.Errorf("expected URL %q to be blocked, but it was allowed", raw)
		}
	}
}

func TestValidateOutboundURL_RejectsUnsupportedSchemes(t *testing.T) {
	resetSelfState(t)
	policy := URLPolicy{AllowLoopback: true, BlockMetadata: true, BlockSelf: true}

	bad := []string{
		"",
		"   ",
		"file:///etc/passwd",
		"gopher://127.0.0.1:70/",
		"ftp://example.com/file",
		"javascript:alert(1)",
		"data:text/plain,hello",
		"http:///missing-host",
		"http:127.0.0.1:8080",
	}

	for _, raw := range bad {
		if _, err := ValidateOutboundURL(raw, policy); err == nil {
			t.Errorf("expected URL %q to be rejected, but it succeeded", raw)
		}
	}
}

func TestValidateOutboundURL_BlocksSelfTargets(t *testing.T) {
	resetSelfState(t)
	policy := URLPolicy{AllowLoopback: true, BlockSelf: true, BlockMetadata: true}

	// Default port 3333 when no env/addr is registered.
	defaultSelfURLs := []string{
		"http://127.0.0.1:3333/api/health",
		"http://localhost:3333/api/health",
		"http://sub.localhost:3333/api/health",
		"http://[::1]:3333/api/health",
		"http://[::ffff:127.0.0.1]:3333/api/health",
		"http://0.0.0.0:3333/api/health",
		"http://[::]:3333/api/health",
	}
	for _, raw := range defaultSelfURLs {
		if _, err := ValidateOutboundURL(raw, policy); err == nil {
			t.Errorf("expected default self URL %q to be blocked", raw)
		}
	}

	// Another loopback port is allowed when BlockMetadata=true, BlockSelf=true, AllowLoopback=true.
	if _, err := ValidateOutboundURL("http://127.0.0.1:4567/api/health", policy); err != nil {
		t.Errorf("expected non-self loopback URL to be allowed, got: %v", err)
	}

	// Explicit registered listen addr overrides default 3333.
	RegisterSelfListenAddr("10.0.0.5:4310")
	for _, raw := range []string{
		"http://10.0.0.5:4310/api",
		"http://127.0.0.1:4310/api",
		"http://localhost:4310/api",
		"http://[::1]:4310/api",
		"http://0.0.0.0:4310/api",
		"http://[::ffff:10.0.0.5]:4310/api",
	} {
		if _, err := ValidateOutboundURL(raw, policy); err == nil {
			t.Errorf("expected registered self URL %q to be blocked", raw)
		}
	}
	if _, err := ValidateOutboundURL("http://127.0.0.1:3333/api", policy); err != nil {
		t.Errorf("expected default port 3333 to be allowed once explicit listen addr is registered, got: %v", err)
	}

	// Passing empty string clears registered addresses.
	RegisterSelfListenAddr("")
	if !IsSelfPort("3333") || IsSelfPort("4310") {
		t.Fatalf("expected RegisterSelfListenAddr(\"\") to clear registered addresses and restore default 3333")
	}

	// ZENIT_OPS_PORT env override.
	t.Setenv("ZENIT_OPS_PORT", "5432")
	if !IsSelfPort("5432") || IsSelfPort("3333") {
		t.Fatalf("expected ZENIT_OPS_PORT=5432 to be active self port")
	}
	if _, err := ValidateOutboundURL("http://localhost:5432/api", policy); err == nil {
		t.Errorf("expected ZENIT_OPS_PORT URL to be blocked")
	}

	// ZENIT_OPS_URL env override.
	t.Setenv("ZENIT_OPS_PORT", "")
	t.Setenv("ZENIT_OPS_URL", "http://127.0.0.1:6543")
	if !IsSelfPort("6543") || IsSelfPort("3333") {
		t.Fatalf("expected ZENIT_OPS_URL port 6543 to be active self port")
	}
	if _, err := ValidateOutboundURL("http://[::1]:6543/api", policy); err == nil {
		t.Errorf("expected ZENIT_OPS_URL target to be blocked")
	}

	// Unspecified targeting self port is blocked even when BlockMetadata=false.
	noMetaPolicy := URLPolicy{AllowLoopback: true, BlockSelf: true, BlockMetadata: false}
	for _, raw := range []string{
		"http://0.0.0.0:6543/api",
		"http://[::]:6543/api",
		"http://0:6543/api",
	} {
		if _, err := ValidateOutboundURL(raw, noMetaPolicy); err == nil {
			t.Errorf("expected unspecified self URL %q to be blocked with BlockSelf=true", raw)
		}
	}
}

func TestValidateOutboundURL_WildcardSelfListenBlocksLocalInterfaceIPs(t *testing.T) {
	resetSelfState(t)
	policy := URLPolicy{AllowLoopback: true, BlockSelf: true, BlockMetadata: true}

	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatalf("net.InterfaceAddrs: %v", err)
	}
	var localIPs []netip.Addr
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
			u := parsed.WithZone("").Unmap()
			if !u.IsUnspecified() {
				localIPs = append(localIPs, u)
			}
		}
	}
	if len(localIPs) == 0 {
		t.Skip("no local interface IPs available")
	}

	for _, listenSpec := range []string{"0.0.0.0:7432", "[::]:7432", ":7432"} {
		ClearSelfListenAddrs()
		RegisterSelfListenAddr(listenSpec)
		for _, ip := range localIPs {
			target := "http://" + net.JoinHostPort(ip.String(), "7432") + "/api/health"
			if !IsSelfHostPort(ip.String(), "7432") {
				t.Errorf("listen %q: expected IsSelfHostPort(%q, 7432) = true", listenSpec, ip.String())
			}
			if _, err := ValidateOutboundURL(target, policy); err == nil {
				t.Errorf("listen %q: expected URL %q to be blocked", listenSpec, target)
			}
		}
		// Non-local public IP on the same port should NOT be treated as self.
		if IsSelfHostPort("93.184.216.34", "7432") {
			t.Errorf("listen %q: did not expect public IP 93.184.216.34:7432 to match self", listenSpec)
		}
		if _, err := ValidateOutboundURL("http://93.184.216.34:7432/ok", policy); err != nil {
			t.Errorf("listen %q: expected public IP on same port to be allowed, got: %v", listenSpec, err)
		}
	}
}

func TestValidateOutboundURL_LoopbackAndLocalOnlyPolicies(t *testing.T) {
	resetSelfState(t)

	noLoopback := URLPolicy{
		LocalOnly:     false,
		AllowLoopback: false,
		BlockSelf:     true,
		BlockMetadata: true,
	}
	for _, raw := range []string{
		"http://localhost:8080/",
		"http://LOCALHOST./",
		"http://api.localhost:8080/",
		"http://127.0.0.1:8080/",
		"http://127.12.34.56/",
		"http://[::1]:8080/",
		"http://[::ffff:127.0.0.1]:8080/",
	} {
		if _, err := ValidateOutboundURL(raw, noLoopback); err == nil {
			t.Errorf("expected loopback URL %q to be blocked when AllowLoopback=false", raw)
		}
	}
	if _, err := ValidateOutboundURL("https://example.com/", noLoopback); err != nil {
		t.Errorf("expected public hostname to be allowed when AllowLoopback=false, got: %v", err)
	}
	if _, err := ValidateOutboundURL("http://93.184.216.34/", noLoopback); err != nil {
		t.Errorf("expected public IP to be allowed when AllowLoopback=false, got: %v", err)
	}

	localOnly := URLPolicy{
		LocalOnly:     true,
		BlockSelf:     true,
		BlockMetadata: true,
	}
	for _, raw := range []string{
		"http://93.184.216.34/",
		"http://10.0.0.1/",
		"http://192.168.1.1/",
		"http://[2001:db8::1]/",
	} {
		if _, err := ValidateOutboundURL(raw, localOnly); err == nil {
			t.Errorf("expected non-loopback literal IP %q to be blocked when LocalOnly=true", raw)
		}
	}
	for _, raw := range []string{
		"http://127.0.0.1:8080/",
		"http://localhost:8080/",
		"http://[::1]:8080/",
		"http://[::ffff:127.0.0.1]:8080/",
		"http://local-dev.example/", // non-literal hostname deferred to dial time
	} {
		if _, err := ValidateOutboundURL(raw, localOnly); err != nil {
			t.Errorf("expected %q to pass ValidateOutboundURL under LocalOnly=true, got: %v", raw, err)
		}
	}
}

func TestParseObfuscatedIPv4AndMetadataHelpers(t *testing.T) {
	resetSelfState(t)

	valid := map[string]string{
		"2852039166":           "169.254.169.254",
		"0xa9fea9fe":           "169.254.169.254",
		"0XA9.0xFE.0xa9.0xfe":  "169.254.169.254",
		"0251.0376.0251.0376":  "169.254.169.254",
		"169.254.43518":        "169.254.169.254",
		"169.16689662":         "169.254.169.254",
		"127.1":                "127.0.0.1",
		"0":                    "0.0.0.0",
		"0x7f000001":           "127.0.0.1",
		"0177.0.0.1":           "127.0.0.1",
		"0251.0376.0251.0376.": "169.254.169.254",
	}
	for input, want := range valid {
		got, ok := ParseObfuscatedIPv4(input)
		if !ok {
			t.Errorf("ParseObfuscatedIPv4(%q): expected ok=true", input)
			continue
		}
		if got.String() != want {
			t.Errorf("ParseObfuscatedIPv4(%q): got %s, want %s", input, got, want)
		}
		if !IsBlockedMetadataHost(input) {
			t.Errorf("IsBlockedMetadataHost(%q): expected true", input)
		}
	}

	if got, ok := ParseObfuscatedIPv4("0xffffffff"); !ok || got.String() != "255.255.255.255" {
		t.Errorf("ParseObfuscatedIPv4(0xffffffff): got (%s, %v), want (255.255.255.255, true)", got, ok)
	}

	notObfuscated := []string{
		"",
		"example.com",
		"169.254.169.254", // canonical dotted-quad
		"127.0.0.1",       // canonical dotted-quad
		"93.184.216.34",   // canonical dotted-quad
		"08.0.0.1",        // invalid octal digit
		"0x",              // empty hex
		"0x100000000",     // hex uint32 overflow
		"4294967296",      // uint32 overflow
		"1.2.3.4.5",       // too many parts
		"1.2.3.256",       // octet overflow
		"127.-1.0.1",      // sign not allowed
		"1_0.0.0.1",       // underscore not allowed
	}
	for _, input := range notObfuscated {
		if got, ok := ParseObfuscatedIPv4(input); ok {
			t.Errorf("ParseObfuscatedIPv4(%q): expected ok=false, got %s", input, got)
		}
	}

	if !IsBlockedMetadataAddr(netip.MustParseAddr("::ffff:169.254.169.254")) {
		t.Error("expected IPv4-mapped IMDS IPv6 address to be blocked")
	}
	if !IsBlockedMetadataAddr(netip.MustParseAddr("64:ff9b::169.254.169.254")) {
		t.Error("expected NAT64 well-known prefix IMDS IPv6 address to be blocked")
	}
	if !IsBlockedMetadataAddr(netip.MustParseAddr("fd00:ec2::254%eth0")) {
		t.Error("expected zoned AWS IPv6 IMDS address to be blocked")
	}
	if !IsBlockedMetadataAddr(netip.MustParseAddr("0.0.0.0")) || !IsBlockedMetadataAddr(netip.MustParseAddr("::")) {
		t.Error("expected unspecified addresses to be blocked")
	}
	if IsBlockedMetadataAddr(netip.MustParseAddr("93.184.216.34")) {
		t.Error("did not expect public IP to be blocked as metadata")
	}
	if IsBlockedMetadataHost("example.com") {
		t.Error("did not expect example.com to be blocked as metadata")
	}
	if IsBlockedMetadataHost("93.184.216.34") {
		t.Error("did not expect 93.184.216.34 to be blocked as metadata")
	}
}

func TestIsCrossHostOrDowngrade(t *testing.T) {
	cases := []struct {
		from string
		to   string
		want bool
	}{
		{"https://example.com/a", "https://example.com/b", false},
		{"https://example.com/a", "https://EXAMPLE.COM:443/b", false},
		{"https://example.com/a", "https://other.example.com/b", true},
		{"https://example.com:8443/a", "https://example.com:9443/b", true},
		{"https://example.com:8443/a", "http://example.com:8443/b", true},
		{"http://example.com/a", "https://example.com/b", true},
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

func TestNewHardenedHTTPClient_AllowsNonSelfLoopback(t *testing.T) {
	resetSelfState(t)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, "ok")
	}))
	defer srv.Close()

	client := NewHardenedHTTPClient(5*time.Second, 5, URLPolicy{
		AllowLoopback: true,
		BlockSelf:     true,
		BlockMetadata: true,
	})
	defer client.CloseIdleConnections()

	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("expected request to non-self loopback httptest.Server to succeed, got: %v", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Fatalf("unexpected response: %d %q", resp.StatusCode, string(body))
	}
}

func TestNewHardenedHTTPClient_BlocksRedirectsToMetadataAndSelf(t *testing.T) {
	resetSelfState(t)

	// Register a fake self server so we can redirect to it.
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer selfSrv.Close()
	selfURL, err := url.Parse(selfSrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	RegisterSelfListenAddr(selfURL.Host)

	redirSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/to-meta":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
		case "/to-self":
			http.Redirect(w, r, selfSrv.URL+"/api/secret", http.StatusFound)
		case "/loop":
			n, _ := strconv.Atoi(r.URL.Query().Get("n"))
			http.Redirect(w, r, fmt.Sprintf("/loop?n=%d", n+1), http.StatusFound)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer redirSrv.Close()

	client := NewHardenedHTTPClient(5*time.Second, 3, URLPolicy{
		AllowLoopback: true,
		BlockSelf:     true,
		BlockMetadata: true,
	})
	defer client.CloseIdleConnections()

	if resp, err := client.Get(redirSrv.URL + "/to-meta"); err == nil {
		resp.Body.Close()
		t.Fatal("expected redirect to 169.254.169.254 to be blocked")
	} else if !strings.Contains(err.Error(), "redirect blocked") {
		t.Errorf("expected redirect blocked error for metadata target, got: %v", err)
	}

	if resp, err := client.Get(redirSrv.URL + "/to-self"); err == nil {
		resp.Body.Close()
		t.Fatal("expected redirect to self port to be blocked")
	} else if !strings.Contains(err.Error(), "redirect blocked") {
		t.Errorf("expected redirect blocked error for self target, got: %v", err)
	}

	if resp, err := client.Get(redirSrv.URL + "/loop?n=0"); err == nil {
		resp.Body.Close()
		t.Fatal("expected redirect loop to fail after limit")
	} else if !strings.Contains(err.Error(), "stopped after 3 redirects") {
		t.Errorf("expected max redirect error (3), got: %v", err)
	}

	// Default maxRedirects when <= 0 is 10.
	defaultClient := NewHardenedHTTPClient(5*time.Second, 0, URLPolicy{
		AllowLoopback: true,
		BlockSelf:     true,
		BlockMetadata: true,
	})
	defer defaultClient.CloseIdleConnections()
	if resp, err := defaultClient.Get(redirSrv.URL + "/loop?n=0"); err == nil {
		resp.Body.Close()
		t.Fatal("expected default redirect loop to fail after 10 redirects")
	} else if !strings.Contains(err.Error(), "stopped after 10 redirects") {
		t.Errorf("expected default max redirect error (10), got: %v", err)
	}
}

func TestNewHardenedHTTPClient_StripsSensitiveHeadersOnCrossHostRedirect(t *testing.T) {
	resetSelfState(t)

	var targetHeaders http.Header
	targetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHeaders = r.Header.Clone()
		w.WriteHeader(http.StatusOK)
	}))
	defer targetSrv.Close()

	var sameOriginHeaders http.Header
	originSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/same":
			http.Redirect(w, r, "/final", http.StatusFound)
		case "/final":
			sameOriginHeaders = r.Header.Clone()
			w.WriteHeader(http.StatusOK)
		case "/cross":
			http.Redirect(w, r, targetSrv.URL+"/landing", http.StatusFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer originSrv.Close()

	client := NewHardenedHTTPClient(5*time.Second, 5, URLPolicy{
		AllowLoopback: true,
		BlockSelf:     true,
		BlockMetadata: true,
	})
	defer client.CloseIdleConnections()

	sensitiveHeaders := []string{
		"Authorization",
		"Proxy-Authorization",
		"Cookie",
		"X-API-Key",
		"X-Zenit-Token",
		"Private-Token",
		"X-Auth-Token",
		"X-Access-Token",
	}
	setSensitive := func(req *http.Request) {
		req.Header.Set("Authorization", "Bearer top-secret")
		req.Header.Set("Proxy-Authorization", "Basic cHJveHk6c2VjcmV0")
		req.Header.Set("Cookie", "session=abc123")
		req.Header.Set("X-API-Key", "api-key-123")
		req.Header.Set("X-Zenit-Token", "zenit-tok-123")
		req.Header.Set("Private-Token", "priv-tok-123")
		req.Header.Set("X-Auth-Token", "auth-tok-123")
		req.Header.Set("X-Access-Token", "access-tok-123")
		req.Header.Set("X-Custom-Header", "keep-me")
	}

	// Same-origin redirect keeps headers.
	sameReq, err := http.NewRequest(http.MethodGet, originSrv.URL+"/same", nil)
	if err != nil {
		t.Fatal(err)
	}
	setSensitive(sameReq)
	resp, err := client.Do(sameReq)
	if err != nil {
		t.Fatalf("same-origin redirect failed: %v", err)
	}
	resp.Body.Close()

	for _, hdr := range append(sensitiveHeaders, "X-Custom-Header") {
		if sameOriginHeaders.Get(hdr) == "" {
			t.Errorf("expected same-origin redirect to preserve %s", hdr)
		}
	}

	// Cross-origin redirect strips sensitive headers (while keeping non-sensitive ones).
	crossReq, err := http.NewRequest(http.MethodGet, originSrv.URL+"/cross", nil)
	if err != nil {
		t.Fatal(err)
	}
	setSensitive(crossReq)
	resp, err = client.Do(crossReq)
	if err != nil {
		t.Fatalf("cross-origin redirect failed: %v", err)
	}
	resp.Body.Close()

	for _, hdr := range sensitiveHeaders {
		if got := targetHeaders.Get(hdr); got != "" {
			t.Errorf("expected cross-origin redirect to strip %s, got %q", hdr, got)
		}
	}
	if got := targetHeaders.Get("X-Custom-Header"); got != "keep-me" {
		t.Errorf("expected non-sensitive header to remain, got %q", got)
	}

	// Verify https -> http downgrade strips headers (including non-canonical casing) via CheckRedirect directly.
	origURL, _ := url.Parse("https://example.com:8443/start")
	nextURL, _ := url.Parse("http://example.com:8443/end")
	origReq := &http.Request{URL: origURL, Header: make(http.Header)}
	nextReq := &http.Request{URL: nextURL, Header: make(http.Header)}
	setSensitive(nextReq)
	nextReq.Header["x-zenit-token"] = []string{"non-canonical-secret"}
	if err := client.CheckRedirect(nextReq, []*http.Request{origReq}); err != nil {
		t.Fatalf("expected downgrade check to pass URL validation and strip headers, got: %v", err)
	}
	for _, hdr := range sensitiveHeaders {
		if got := nextReq.Header.Get(hdr); got != "" {
			t.Errorf("expected https->http downgrade redirect to strip %s, got %q", hdr, got)
		}
	}
	if _, ok := nextReq.Header["x-zenit-token"]; ok {
		t.Errorf("expected https->http downgrade redirect to strip non-canonical x-zenit-token")
	}
}

func TestNewHardenedTransport_ProxyNilAndDialGuards(t *testing.T) {
	resetSelfState(t)

	tr := NewHardenedTransport(2*time.Second, URLPolicy{
		LocalOnly:     true,
		BlockSelf:     true,
		BlockMetadata: true,
	})
	defer tr.CloseIdleConnections()

	if tr.Proxy != nil {
		t.Fatal("expected NewHardenedTransport to set Proxy to nil")
	}

	ctx := t.Context()
	for _, addr := range []string{
		"169.254.169.254:80",
		"metadata.google.internal:80",
		"2852039166:80",
		"93.184.216.34:80",
		"127.0.0.1:3333",
		"[::1]:3333",
		"0.0.0.0:3333",
	} {
		conn, err := tr.DialContext(ctx, "tcp", addr)
		if err == nil {
			_ = conn.Close()
			t.Errorf("expected DialContext(%q) to be blocked", addr)
		}
	}
}

func TestSelfListenRegistry_ThreadSafety(t *testing.T) {
	resetSelfState(t)
	policy := URLPolicy{AllowLoopback: true, BlockSelf: true, BlockMetadata: true}

	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				port := 4000 + ((id + j) % 10)
				addr := fmt.Sprintf("127.0.0.1:%d", port)
				RegisterSelfListenAddr(addr)
				_ = IsSelfPort(strconv.Itoa(port))
				_ = IsSelfHostPort("localhost", strconv.Itoa(port))
				u, _ := url.Parse("http://" + addr + "/api")
				_ = IsSelfTarget(u)
				_, _ = ValidateOutboundURL("http://127.0.0.1:9999/ok", policy)
				if j%50 == 0 {
					ClearSelfListenAddrs()
				}
			}
		}(i)
	}
	wg.Wait()
}
