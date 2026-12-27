package netguard

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultSelfPort     = "3333"
	defaultDialTimeout  = 10 * time.Second
	defaultMaxRedirects = 10
)

var (
	selfListenMu    sync.RWMutex
	selfListenAddrs []string

	blockedMetadataPrefixes = []netip.Prefix{
		netip.MustParsePrefix("169.254.0.0/16"),     // IPv4 link-local & AWS/GCP/Azure IMDS
		netip.MustParsePrefix("fe80::/10"),          // IPv6 link-local
		netip.MustParsePrefix("fd00:ec2::254/128"),  // AWS IPv6 IMDS
		netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud metadata
		netip.MustParsePrefix("64:ff9b::/96"),       // NAT64 well-known prefix (RFC 6052)
	}
)

// URLPolicy configures outbound URL and dial-time SSRF restrictions.
type URLPolicy struct {
	// LocalOnly requires resolved targets to be loopback addresses.
	// Non-loopback literal IPs are rejected by ValidateOutboundURL; non-literal
	// hostnames are validated at dial time.
	LocalOnly bool
	// AllowLoopback permits loopback hostnames and IP addresses when LocalOnly is false.
	AllowLoopback bool
	// BlockSelf blocks requests targeting Zenit Ops's own HTTP listen address or port.
	BlockSelf bool
	// BlockMetadata blocks cloud metadata hostnames, obfuscated numeric IPv4 literals,
	// link-local/IMDS prefixes, and unspecified addresses (0.0.0.0, ::).
	BlockMetadata bool
}

// RegisterSelfListenAddr registers Zenit Ops's own HTTP listen address (for example
// "127.0.0.1:4310", ":3333", or "http://127.0.0.1:3333") so SSRF guards prevent
// outbound clients from calling Zenit Ops's own admin HTTP API.
// Passing an empty (or whitespace-only) string clears previously registered addresses.
func RegisterSelfListenAddr(addr string) {
	selfListenMu.Lock()
	defer selfListenMu.Unlock()
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		selfListenAddrs = nil
		return
	}
	for _, existing := range selfListenAddrs {
		if existing == trimmed {
			return
		}
	}
	selfListenAddrs = append(selfListenAddrs, trimmed)
}

// ClearSelfListenAddrs removes all registered Zenit Ops listen addresses.
func ClearSelfListenAddrs() {
	selfListenMu.Lock()
	defer selfListenMu.Unlock()
	selfListenAddrs = nil
}

// IsSelfTarget reports whether u targets Zenit Ops's own HTTP listen address or port.
func IsSelfTarget(u *url.URL) bool {
	if u == nil {
		return false
	}
	host := normalizeHost(u.Hostname())
	if host == "" {
		return false
	}
	return IsSelfHostPort(host, effectiveURLPort(u))
}

// IsSelfPort reports whether port matches Zenit Ops's configured listen port
// (ZENIT_OPS_PORT, ZENIT_OPS_URL, or registered self listen addresses), falling
// back to "3333" when no explicit port is configured.
func IsSelfPort(port string) bool {
	p := strings.TrimSpace(port)
	if p == "" {
		return false
	}

	hasExplicit := false
	if envPort := strings.TrimSpace(os.Getenv("ZENIT_OPS_PORT")); envPort != "" {
		hasExplicit = true
		if p == envPort {
			return true
		}
	}
	if envURL := strings.TrimSpace(os.Getenv("ZENIT_OPS_URL")); envURL != "" {
		if _, ep := parseHostPortSpec(envURL); ep != "" {
			hasExplicit = true
			if p == ep {
				return true
			}
		}
	}

	selfListenMu.RLock()
	for _, spec := range selfListenAddrs {
		if _, rp := parseHostPortSpec(spec); rp != "" {
			hasExplicit = true
			if p == rp {
				selfListenMu.RUnlock()
				return true
			}
		}
	}
	selfListenMu.RUnlock()

	if !hasExplicit {
		return p == defaultSelfPort
	}
	return false
}

// IsSelfHostPort reports whether host:port targets Zenit Ops's own HTTP listener.
func IsSelfHostPort(host, port string) bool {
	normHost := normalizeHost(host)
	p := strings.TrimSpace(port)
	if normHost == "" || p == "" {
		return false
	}
	if isLoopbackOrUnspecifiedHost(normHost) && IsSelfPort(p) {
		return true
	}

	hostAddr, hostIsIP := parseAnyIP(normHost)

	wildcardMatched := false
	selfListenMu.RLock()
	for _, spec := range selfListenAddrs {
		rh, rp := parseHostPortSpec(spec)
		if rp == "" || rp != p {
			continue
		}
		if isUnspecifiedHost(rh) {
			wildcardMatched = true
			continue
		}
		if rh == normHost {
			selfListenMu.RUnlock()
			return true
		}
		if hostIsIP {
			if specAddr, specIsIP := parseAnyIP(rh); specIsIP && specAddr == hostAddr {
				selfListenMu.RUnlock()
				return true
			}
		}
	}
	selfListenMu.RUnlock()

	if wildcardMatched && hostIsIP && isLocalInterfaceIP(hostAddr) {
		return true
	}
	return false
}

// ValidateOutboundURL parses and validates rawURL according to policy.
func ValidateOutboundURL(rawURL string, policy URLPolicy) (*url.URL, error) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return nil, errors.New("url is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return nil, fmt.Errorf("invalid url: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("unsupported url scheme %q (only http:// and https:// are allowed)", u.Scheme)
	}
	host := normalizeHost(u.Hostname())
	if host == "" {
		return nil, errors.New("url host is required")
	}

	parsedAddr, isCanonicalIP := parseCanonicalAddr(host)
	var obfAddr netip.Addr
	isObfuscatedIP := false
	if !isCanonicalIP {
		obfAddr, isObfuscatedIP = ParseObfuscatedIPv4(host)
	}

	if policy.BlockMetadata {
		if isMetadataHostname(host) {
			return nil, fmt.Errorf("host %q blocked by cloud metadata/link-local SSRF policy", host)
		}
		if isObfuscatedIP {
			return nil, fmt.Errorf("host %q (%s) blocked by obfuscated numeric IP SSRF policy", host, obfAddr.String())
		}
		if isCanonicalIP && IsBlockedMetadataAddr(parsedAddr) {
			return nil, fmt.Errorf("host %q blocked by cloud metadata/link-local/unspecified SSRF policy", host)
		}
	}

	if policy.BlockSelf && IsSelfTarget(u) {
		return nil, fmt.Errorf("target %q blocked by self-SSRF policy (Zenit Ops internal API cannot be targeted)", u.Host)
	}

	if policy.LocalOnly {
		if isCanonicalIP && !parsedAddr.IsLoopback() {
			return nil, fmt.Errorf("host %q blocked by localOnly SSRF policy (only loopback addresses are allowed)", host)
		}
		if isObfuscatedIP && !obfAddr.IsLoopback() {
			return nil, fmt.Errorf("host %q (%s) blocked by localOnly SSRF policy (only loopback addresses are allowed)", host, obfAddr.String())
		}
	} else if !policy.AllowLoopback {
		if isLoopbackHostname(host) {
			return nil, fmt.Errorf("host %q blocked by loopback SSRF policy", host)
		}
		if isCanonicalIP && (parsedAddr.IsLoopback() || parsedAddr.IsUnspecified()) {
			return nil, fmt.Errorf("host %q blocked by loopback SSRF policy", host)
		}
		if isObfuscatedIP && (obfAddr.IsLoopback() || obfAddr.IsUnspecified()) {
			return nil, fmt.Errorf("host %q (%s) blocked by loopback SSRF policy", host, obfAddr.String())
		}
	}

	return u, nil
}

// IsBlockedMetadataHost reports whether host matches a cloud metadata hostname,
// an obfuscated numeric IPv4 literal, or a link-local/IMDS/unspecified IP address.
func IsBlockedMetadataHost(host string) bool {
	h := normalizeHost(host)
	if h == "" {
		return false
	}
	if isMetadataHostname(h) {
		return true
	}
	if addr, ok := parseCanonicalAddr(h); ok {
		return IsBlockedMetadataAddr(addr)
	}
	if _, ok := ParseObfuscatedIPv4(h); ok {
		return true
	}
	return false
}

// IsBlockedMetadataAddr reports whether addr is a link-local, cloud metadata/IMDS,
// or unspecified address (after stripping any zone and unmapping IPv4-mapped IPv6).
func IsBlockedMetadataAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	a := addr.WithZone("").Unmap()
	if a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsUnspecified() {
		return true
	}
	for _, pfx := range blockedMetadataPrefixes {
		if pfx.Contains(a) {
			return true
		}
	}
	return false
}

// ParseObfuscatedIPv4 parses non-canonical IPv4 numeric literals accepted by
// POSIX inet_aton (decimal integer, hex, octal, or shorthand 1–3 part forms).
// Canonical dotted-quad literals accepted by netip.ParseAddr return ok=false.
func ParseObfuscatedIPv4(host string) (netip.Addr, bool) {
	h := normalizeHost(host)
	if h == "" {
		return netip.Addr{}, false
	}
	if _, err := netip.ParseAddr(h); err == nil {
		return netip.Addr{}, false
	}

	parts := strings.Split(h, ".")
	if len(parts) < 1 || len(parts) > 4 {
		return netip.Addr{}, false
	}

	vals := make([]uint32, len(parts))
	for i, part := range parts {
		v, ok := parseInetAtonPart(part)
		if !ok {
			return netip.Addr{}, false
		}
		vals[i] = v
	}

	var ip uint32
	switch len(vals) {
	case 1:
		ip = vals[0]
	case 2:
		if vals[0] > 0xff || vals[1] > 0xffffff {
			return netip.Addr{}, false
		}
		ip = vals[0]<<24 | vals[1]
	case 3:
		if vals[0] > 0xff || vals[1] > 0xff || vals[2] > 0xffff {
			return netip.Addr{}, false
		}
		ip = vals[0]<<24 | vals[1]<<16 | vals[2]
	case 4:
		if vals[0] > 0xff || vals[1] > 0xff || vals[2] > 0xff || vals[3] > 0xff {
			return netip.Addr{}, false
		}
		ip = vals[0]<<24 | vals[1]<<16 | vals[2]<<8 | vals[3]
	}

	return netip.AddrFrom4([4]byte{
		byte(ip >> 24),
		byte(ip >> 16),
		byte(ip >> 8),
		byte(ip),
	}), true
}

// IsCrossHostOrDowngrade reports whether redirecting from -> to changes host,
// changes effective port, or downgrades from https to http.
func IsCrossHostOrDowngrade(from, to *url.URL) bool {
	if from == nil || to == nil {
		return false
	}
	if normalizeHost(from.Hostname()) != normalizeHost(to.Hostname()) {
		return true
	}
	if effectiveURLPort(from) != effectiveURLPort(to) {
		return true
	}
	if strings.EqualFold(from.Scheme, "https") && strings.EqualFold(to.Scheme, "http") {
		return true
	}
	return false
}

// NewHardenedTransport returns an http.Transport with Proxy disabled and a
// DialContext that resolves DNS via net.DefaultResolver.LookupIPAddr, validates
// every resolved IP against policy, and dials the validated IP directly to
// prevent DNS rebinding.
//
// Connections remain reusable for the lifetime of the transport; callers that
// create ephemeral transports should call CloseIdleConnections when done.
func NewHardenedTransport(dialTimeout time.Duration, policy URLPolicy) *http.Transport {
	if dialTimeout <= 0 {
		dialTimeout = defaultDialTimeout
	}
	dialer := &net.Dialer{
		Timeout:   dialTimeout,
		KeepAlive: 15 * time.Second,
	}
	return &http.Transport{
		Proxy: nil,
		DialContext: func(dialCtx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, fmt.Errorf("invalid dial address %q: %w", addr, err)
			}
			normHost := normalizeHost(host)
			if normHost == "" {
				return nil, errors.New("dial host is required")
			}

			if policy.BlockMetadata {
				if isMetadataHostname(normHost) {
					return nil, fmt.Errorf("host %q blocked by cloud metadata/link-local SSRF policy", normHost)
				}
				if obfAddr, ok := ParseObfuscatedIPv4(normHost); ok {
					return nil, fmt.Errorf("host %q (%s) blocked by obfuscated numeric IP SSRF policy", normHost, obfAddr.String())
				}
			}
			if policy.BlockSelf && IsSelfHostPort(normHost, port) {
				return nil, fmt.Errorf("target %s:%s blocked by self-SSRF policy", normHost, port)
			}
			if !policy.LocalOnly && !policy.AllowLoopback && isLoopbackHostname(normHost) {
				return nil, fmt.Errorf("host %q blocked by loopback SSRF policy", normHost)
			}

			ips, err := net.DefaultResolver.LookupIPAddr(dialCtx, normHost)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("no IP addresses resolved for %q", normHost)
			}

			for _, ipAddr := range ips {
				parsed, ok := netip.AddrFromSlice(ipAddr.IP)
				if !ok {
					return nil, fmt.Errorf("invalid resolved IP %q for %q", ipAddr.IP.String(), normHost)
				}
				unmapped := parsed.WithZone("").Unmap()
				if policy.BlockMetadata && IsBlockedMetadataAddr(unmapped) {
					return nil, fmt.Errorf("resolved IP %s for %q blocked by cloud metadata/link-local/unspecified SSRF policy", unmapped.String(), normHost)
				}
				if policy.LocalOnly && !unmapped.IsLoopback() {
					return nil, fmt.Errorf("resolved IP %s for %q blocked by localOnly SSRF policy", unmapped.String(), normHost)
				}
				if !policy.AllowLoopback && !policy.LocalOnly && (unmapped.IsLoopback() || unmapped.IsUnspecified()) {
					return nil, fmt.Errorf("resolved IP %s for %q blocked by loopback SSRF policy", unmapped.String(), normHost)
				}
				if policy.BlockSelf && (unmapped.IsLoopback() || unmapped.IsUnspecified()) && IsSelfPort(port) {
					return nil, fmt.Errorf("resolved target %s:%s blocked by self-SSRF policy", unmapped.String(), port)
				}
				if policy.BlockSelf && IsSelfHostPort(unmapped.String(), port) {
					return nil, fmt.Errorf("resolved target %s:%s blocked by self-SSRF policy", unmapped.String(), port)
				}
			}

			// Dial the validated IP directly so DNS rebinding cannot occur between lookup and connect.
			var lastErr error
			for _, ipAddr := range ips {
				targetIP := ipAddr.String()
				if parsed, ok := netip.AddrFromSlice(ipAddr.IP); ok && ipAddr.Zone == "" {
					targetIP = parsed.Unmap().String()
				}
				conn, dErr := dialer.DialContext(dialCtx, network, net.JoinHostPort(targetIP, port))
				if dErr == nil {
					return conn, nil
				}
				lastErr = dErr
			}
			return nil, lastErr
		},
	}
}

// NewHardenedHTTPClient returns an http.Client backed by NewHardenedTransport.
// Its CheckRedirect enforces maxRedirects (default 10 if <= 0), re-validates each
// redirect target via ValidateOutboundURL, and strips Authorization,
// Proxy-Authorization, Cookie, X-API-Key, X-Zenit-Token, Private-Token,
// X-Auth-Token, and X-Access-Token headers on cross-host redirects or
// https -> http downgrades.
//
// The underlying transport keeps connections usable for the client's lifetime;
// callers creating ephemeral clients should call CloseIdleConnections when done.
func NewHardenedHTTPClient(timeout time.Duration, maxRedirects int, policy URLPolicy) *http.Client {
	if maxRedirects <= 0 {
		maxRedirects = defaultMaxRedirects
	}
	transport := NewHardenedTransport(timeout, policy)
	return &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			if _, err := ValidateOutboundURL(nextReq.URL.String(), policy); err != nil {
				return fmt.Errorf("redirect blocked: %w", err)
			}
			if len(via) > 0 {
				prevURL := via[len(via)-1].URL
				origURL := via[0].URL
				if IsCrossHostOrDowngrade(prevURL, nextReq.URL) || IsCrossHostOrDowngrade(origURL, nextReq.URL) {
					stripSensitiveHeaders(nextReq.Header)
				}
			}
			return nil
		},
	}
}

func stripSensitiveHeaders(h http.Header) {
	for k := range h {
		switch strings.ToLower(k) {
		case "authorization",
			"proxy-authorization",
			"cookie",
			"x-api-key",
			"x-zenit-token",
			"private-token",
			"x-auth-token",
			"x-access-token":
			delete(h, k)
		}
	}
}

func parseInetAtonPart(part string) (uint32, bool) {
	if part == "" {
		return 0, false
	}
	if strings.HasPrefix(part, "0x") || strings.HasPrefix(part, "0X") {
		digits := part[2:]
		if digits == "" {
			return 0, false
		}
		for i := 0; i < len(digits); i++ {
			c := digits[i]
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return 0, false
			}
		}
		v, err := strconv.ParseUint(digits, 16, 32)
		if err != nil || v > math.MaxUint32 {
			return 0, false
		}
		return uint32(v), true
	}
	if len(part) > 1 && part[0] == '0' {
		for i := 0; i < len(part); i++ {
			if part[i] < '0' || part[i] > '7' {
				return 0, false
			}
		}
		v, err := strconv.ParseUint(part, 8, 32)
		if err != nil || v > math.MaxUint32 {
			return 0, false
		}
		return uint32(v), true
	}
	for i := 0; i < len(part); i++ {
		if part[i] < '0' || part[i] > '9' {
			return 0, false
		}
	}
	v, err := strconv.ParseUint(part, 10, 32)
	if err != nil || v > math.MaxUint32 {
		return 0, false
	}
	return uint32(v), true
}

func normalizeHost(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	h = strings.TrimRight(h, ".")
	return h
}

func effectiveURLPort(u *url.URL) string {
	if p := strings.TrimSpace(u.Port()); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

func isMetadataHostname(normHost string) bool {
	if normHost == "metadata.google.internal" || strings.HasSuffix(normHost, ".metadata.google.internal") {
		return true
	}
	switch normHost {
	case "metadata.goog", "metadata", "metadata.internal", "metadata.azure.internal", "instance-data":
		return true
	}
	return false
}

func isLoopbackHostname(normHost string) bool {
	return normHost == "localhost" || strings.HasSuffix(normHost, ".localhost")
}

func parseCanonicalAddr(normHost string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(normHost)
	if err != nil {
		return netip.Addr{}, false
	}
	return addr.WithZone("").Unmap(), true
}

func parseAnyIP(normHost string) (netip.Addr, bool) {
	if addr, ok := parseCanonicalAddr(normHost); ok {
		return addr, true
	}
	return ParseObfuscatedIPv4(normHost)
}

func isLoopbackOrUnspecifiedHost(normHost string) bool {
	if isLoopbackHostname(normHost) {
		return true
	}
	if normHost == "127.0.0.1" || normHost == "::1" || normHost == "0.0.0.0" || normHost == "::" {
		return true
	}
	if addr, ok := parseAnyIP(normHost); ok {
		return addr.IsLoopback() || addr.IsUnspecified()
	}
	return false
}

func isUnspecifiedHost(normHost string) bool {
	if normHost == "" || normHost == "0.0.0.0" || normHost == "::" {
		return true
	}
	if addr, ok := parseAnyIP(normHost); ok {
		return addr.IsUnspecified()
	}
	return false
}

func isLocalInterfaceIP(target netip.Addr) bool {
	if !target.IsValid() {
		return false
	}
	t := target.WithZone("").Unmap()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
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
			if parsed.WithZone("").Unmap() == t {
				return true
			}
		}
	}
	return false
}

func parseHostPortSpec(spec string) (host, port string) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return "", ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			return normalizeHost(u.Hostname()), effectiveURLPort(u)
		}
	}
	if strings.HasPrefix(s, ":") {
		return "", strings.TrimPrefix(s, ":")
	}
	if h, p, err := net.SplitHostPort(s); err == nil {
		return normalizeHost(h), strings.TrimSpace(p)
	}
	if _, err := strconv.Atoi(s); err == nil {
		return "", s
	}
	return normalizeHost(s), ""
}
