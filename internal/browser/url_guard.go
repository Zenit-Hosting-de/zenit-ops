package browser

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	browserSelfListenMu    sync.RWMutex
	browserSelfListenAddrs []string

	browserMetadataPrefixes = []netip.Prefix{
		netip.MustParsePrefix("169.254.0.0/16"),
		netip.MustParsePrefix("fe80::/10"),
		netip.MustParsePrefix("fd00:ec2::254/128"),
		netip.MustParsePrefix("100.100.100.200/32"),
	}
)

// RegisterSelfListenAddr registers Zenit Ops's own HTTP listen address (e.g. "127.0.0.1:4310" or ":3333")
// so headless browser navigation and audits cannot target Zenit Ops's own admin HTTP API.
// Passing an empty string clears previously registered addresses.
func RegisterSelfListenAddr(addr string) {
	browserSelfListenMu.Lock()
	defer browserSelfListenMu.Unlock()
	trimmed := strings.TrimSpace(addr)
	if trimmed == "" {
		browserSelfListenAddrs = nil
		return
	}
	for _, existing := range browserSelfListenAddrs {
		if existing == trimmed {
			return
		}
	}
	browserSelfListenAddrs = append(browserSelfListenAddrs, trimmed)
}

// ValidateTargetURL checks whether targetURL is safe for browser navigation/auditing:
// requires http(s) scheme, blocks cloud metadata/link-local hosts & IPs, and blocks Zenit Ops's own listen address.
func (m *Manager) ValidateTargetURL(ctx context.Context, targetURL string) error {
	_, err := m.validateNavigationURL(ctx, strings.TrimSpace(targetURL))
	return err
}

func (m *Manager) validateNavigationURL(ctx context.Context, rawURL string) (*url.URL, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed == nil {
		return nil, fmt.Errorf("invalid target URL %q: only http:// and https:// URLs with a host are allowed", rawURL)
	}
	scheme := strings.ToLower(strings.TrimSpace(parsed.Scheme))
	if (scheme != "http" && scheme != "https") || parsed.Host == "" {
		return nil, fmt.Errorf("invalid target URL %q: only http:// and https:// URLs with a host are allowed", rawURL)
	}
	host := browserNormalizeHost(parsed.Hostname())
	if host == "" {
		return nil, fmt.Errorf("invalid target URL %q: host is required", rawURL)
	}
	if browserIsBlockedMetadataHost(host) {
		return nil, fmt.Errorf("target URL %q blocked by cloud metadata/link-local SSRF policy", rawURL)
	}
	port := browserEffectivePort(parsed)
	if m.isSelfTarget(host, port) {
		return nil, fmt.Errorf("target URL %q blocked by self-SSRF policy (Zenit Ops internal API cannot be targeted)", rawURL)
	}

	// Best-effort DNS resolution check when host is not an IP literal to block DNS-rebinding to IMDS/link-local.
	if _, parseErr := netip.ParseAddr(host); parseErr != nil && host != "localhost" {
		if ctx == nil {
			ctx = context.Background()
		}
		lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		ips, lookupErr := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
		cancel()
		if lookupErr == nil {
			for _, ipAddr := range ips {
				if addr, ok := netip.AddrFromSlice(ipAddr.IP); ok {
					unmapped := addr.Unmap()
					if browserIsBlockedMetadataAddr(unmapped) {
						return nil, fmt.Errorf("resolved IP %s for %q blocked by cloud metadata/link-local SSRF policy", unmapped.String(), host)
					}
					if (unmapped.IsLoopback() || unmapped.IsUnspecified()) && m.isSelfPort(port) {
						return nil, fmt.Errorf("resolved loopback target %s:%s blocked by self-SSRF policy", unmapped.String(), port)
					}
				}
			}
		}
	}

	return parsed, nil
}

func browserNormalizeHost(host string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	h = strings.TrimRight(h, ".")
	h = strings.TrimPrefix(h, "[")
	h = strings.TrimSuffix(h, "]")
	return h
}

func browserEffectivePort(u *url.URL) string {
	if p := strings.TrimSpace(u.Port()); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

func browserIsBlockedMetadataHost(host string) bool {
	h := browserNormalizeHost(host)
	switch h {
	case "metadata.google.internal", "metadata.goog", "metadata.internal", "instance-data", "169.254.169.254", "100.100.100.200", "fd00:ec2::254":
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return browserIsBlockedMetadataAddr(addr)
	}
	return false
}

func browserIsBlockedMetadataAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	a := addr.Unmap()
	if a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() {
		return true
	}
	for _, pfx := range browserMetadataPrefixes {
		if pfx.Contains(a) {
			return true
		}
	}
	return false
}

func browserIsLoopbackOrUnspecified(host string) bool {
	h := browserNormalizeHost(host)
	switch h {
	case "127.0.0.1", "localhost", "::1", "0.0.0.0", "::":
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		a := addr.Unmap()
		return a.IsLoopback() || a.IsUnspecified()
	}
	return false
}

func browserParseHostPortSpec(spec string) (host, port string) {
	s := strings.TrimSpace(spec)
	if s == "" {
		return "", ""
	}
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			return browserNormalizeHost(u.Hostname()), browserEffectivePort(u)
		}
	}
	if strings.HasPrefix(s, ":") {
		return "", strings.TrimPrefix(s, ":")
	}
	if h, p, err := net.SplitHostPort(s); err == nil {
		return browserNormalizeHost(h), strings.TrimSpace(p)
	}
	if _, err := strconv.Atoi(s); err == nil {
		return "", s
	}
	return browserNormalizeHost(s), ""
}

func (m *Manager) isSelfPort(port string) bool {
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
		if _, ep := browserParseHostPortSpec(envURL); ep != "" {
			hasExplicit = true
			if p == ep {
				return true
			}
		}
	}
	if m != nil {
		m.stateMu.RLock()
		instAddr := m.selfListenAddr
		m.stateMu.RUnlock()
		if instAddr != "" {
			if _, ip := browserParseHostPortSpec(instAddr); ip != "" {
				hasExplicit = true
				if p == ip {
					return true
				}
			}
		}
	}
	browserSelfListenMu.RLock()
	for _, spec := range browserSelfListenAddrs {
		if _, rp := browserParseHostPortSpec(spec); rp != "" {
			hasExplicit = true
			if p == rp {
				browserSelfListenMu.RUnlock()
				return true
			}
		}
	}
	browserSelfListenMu.RUnlock()

	if !hasExplicit {
		return p == "3333"
	}
	return false
}

func (m *Manager) isSelfTarget(host, port string) bool {
	normHost := browserNormalizeHost(host)
	p := strings.TrimSpace(port)
	if normHost == "" || p == "" {
		return false
	}
	if browserIsLoopbackOrUnspecified(normHost) && m.isSelfPort(p) {
		return true
	}
	if m != nil {
		m.stateMu.RLock()
		instAddr := m.selfListenAddr
		m.stateMu.RUnlock()
		if instAddr != "" {
			if ih, ip := browserParseHostPortSpec(instAddr); ip != "" && ip == p && ih != "" && ih == normHost {
				return true
			}
		}
	}
	browserSelfListenMu.RLock()
	defer browserSelfListenMu.RUnlock()
	for _, spec := range browserSelfListenAddrs {
		if rh, rp := browserParseHostPortSpec(spec); rp != "" && rp == p && rh != "" && rh == normHost {
			return true
		}
	}
	return false
}
