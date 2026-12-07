// Package netguard holds the shared SSRF primitives (host normalisation, cloud-metadata block list,
// loopback detection and the registry of Zenit Ops's own listen addresses). Each caller keeps its own
// policy on top of these.
package netguard

import (
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
)

var (
	selfListenMu    sync.RWMutex
	selfListenAddrs []string

	metadataPrefixes = []netip.Prefix{
		netip.MustParsePrefix("169.254.0.0/16"),     // IPv4 link-local & AWS/GCP/Azure IMDS
		netip.MustParsePrefix("fe80::/10"),          // IPv6 link-local
		netip.MustParsePrefix("fd00:ec2::254/128"),  // AWS IPv6 IMDS
		netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud metadata
	}
)

// NormalizeHost lowercases host and strips IPv6 brackets and trailing dots.
func NormalizeHost(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	h = strings.TrimRight(h, ".")
	return h
}

// EffectivePort returns u's explicit port or the scheme default (443 for https, else 80).
func EffectivePort(u *url.URL) string {
	if p := strings.TrimSpace(u.Port()); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

// IsBlockedMetadataHost reports cloud metadata hostnames and link-local/metadata IP literals.
func IsBlockedMetadataHost(host string) bool {
	h := NormalizeHost(host)
	switch h {
	case "metadata.google.internal", "metadata.goog", "metadata.internal", "instance-data", "169.254.169.254", "100.100.100.200", "fd00:ec2::254":
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return IsBlockedMetadataAddr(addr)
	}
	return false
}

// IsBlockedMetadataAddr reports link-local and cloud metadata addresses.
func IsBlockedMetadataAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	a := addr.Unmap()
	if a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() {
		return true
	}
	for _, pfx := range metadataPrefixes {
		if pfx.Contains(a) {
			return true
		}
	}
	return false
}

// IsLocalhostName matches names browsers always map to loopback without DNS.
func IsLocalhostName(host string) bool {
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

// IsLoopbackOrUnspecified reports localhost names and loopback/unspecified IP literals.
func IsLoopbackOrUnspecified(host string) bool {
	h := NormalizeHost(host)
	if IsLocalhostName(h) {
		return true
	}
	switch h {
	case "127.0.0.1", "::1", "0.0.0.0", "::":
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		a := addr.Unmap()
		return a.IsLoopback() || a.IsUnspecified()
	}
	return false
}

// canonicalPort strips leading zeros: Go's dialer and browsers treat "03333" as port 3333.
func canonicalPort(p string) string {
	p = strings.TrimSpace(p)
	if n, err := strconv.Atoi(p); err == nil && n >= 0 {
		return strconv.Itoa(n)
	}
	return p
}

// ParseHostPortSpec splits a listen spec ("127.0.0.1:4310", ":3333", "3333", "http://host:port").
func ParseHostPortSpec(spec string) (host, port string) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return "", ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			return NormalizeHost(u.Hostname()), canonicalPort(EffectivePort(u))
		}
	}
	if strings.HasPrefix(s, ":") {
		return "", canonicalPort(strings.TrimPrefix(s, ":"))
	}
	if h, p, err := net.SplitHostPort(s); err == nil {
		return NormalizeHost(h), canonicalPort(p)
	}
	if _, err := strconv.Atoi(s); err == nil {
		return "", canonicalPort(s)
	}
	return NormalizeHost(s), ""
}

// RegisterSelfListenAddr registers Zenit Ops's own HTTP listen address so SSRF guards block it.
// Passing an empty string clears previously registered addresses.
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

// IsSelfPort reports whether port is Zenit Ops's own port, from ZENIT_OPS_PORT, ZENIT_OPS_URL,
// extra (caller-specific listen specs) and the registry; 3333 only when none of these is set.
func IsSelfPort(port string, extra ...string) bool {
	p := canonicalPort(port)
	if p == "" {
		return false
	}

	hasExplicit := false
	if envPort := canonicalPort(os.Getenv("ZENIT_OPS_PORT")); envPort != "" {
		hasExplicit = true
		if p == envPort {
			return true
		}
	}
	if envURL := strings.TrimSpace(os.Getenv("ZENIT_OPS_URL")); envURL != "" {
		if _, ep := ParseHostPortSpec(envURL); ep != "" {
			hasExplicit = true
			if p == ep {
				return true
			}
		}
	}
	for _, spec := range extra {
		if _, rp := ParseHostPortSpec(spec); rp != "" {
			hasExplicit = true
			if p == rp {
				return true
			}
		}
	}

	selfListenMu.RLock()
	for _, spec := range selfListenAddrs {
		if _, rp := ParseHostPortSpec(spec); rp != "" {
			hasExplicit = true
			if p == rp {
				selfListenMu.RUnlock()
				return true
			}
		}
	}
	selfListenMu.RUnlock()

	if !hasExplicit {
		return p == "3333"
	}
	return false
}

// IsSelfHostPort reports whether host:port is Zenit Ops's own listen address (see IsSelfPort for extra).
func IsSelfHostPort(host, port string, extra ...string) bool {
	normHost := NormalizeHost(host)
	p := canonicalPort(port)
	if normHost == "" || p == "" {
		return false
	}
	if IsLoopbackOrUnspecified(normHost) && IsSelfPort(p, extra...) {
		return true
	}
	for _, spec := range extra {
		if rh, rp := ParseHostPortSpec(spec); rp != "" && rp == p && rh != "" && rh == normHost {
			return true
		}
	}
	selfListenMu.RLock()
	defer selfListenMu.RUnlock()
	for _, spec := range selfListenAddrs {
		if rh, rp := ParseHostPortSpec(spec); rp != "" && rp == p && rh != "" && rh == normHost {
			return true
		}
	}
	return false
}
