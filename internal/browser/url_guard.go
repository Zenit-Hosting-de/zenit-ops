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

	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
)

var (
	browserSelfListenMu    sync.RWMutex
	browserSelfListenAddrs []string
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
// requires http(s) scheme, blocks cloud metadata/link-local/unspecified/obfuscated hosts & IPs,
// fails closed on DNS lookup errors for non-literal hostnames, and blocks Zenit Ops's own listen address.
func (m *Manager) ValidateTargetURL(ctx context.Context, targetURL string) error {
	_, err := m.validateNavigationURL(ctx, strings.TrimSpace(targetURL))
	return err
}

func (m *Manager) validateNavigationURL(ctx context.Context, rawURL string) (*url.URL, error) {
	parsed, err := netguard.ValidateOutboundURL(strings.TrimSpace(rawURL), netguard.URLPolicy{
		AllowLoopback: true,
		BlockMetadata: true,
	})
	if err != nil {
		return nil, err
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

	// Fail closed on DNS lookup errors for non-literal hostnames to block DNS-rebinding to IMDS/link-local/self.
	if _, isIP := browserParseAnyIP(host); !isIP && !browserIsLoopbackHostname(host) {
		if ctx == nil {
			ctx = context.Background()
		}
		lookupCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		ips, lookupErr := net.DefaultResolver.LookupIPAddr(lookupCtx, host)
		cancel()
		if lookupErr != nil {
			return nil, fmt.Errorf("DNS lookup failed for %q: %w", host, lookupErr)
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("no IP addresses resolved for %q", host)
		}
		for _, ipAddr := range ips {
			addr, ok := netip.AddrFromSlice(ipAddr.IP)
			if !ok {
				return nil, fmt.Errorf("invalid resolved IP %q for %q", ipAddr.IP.String(), host)
			}
			unmapped := addr.WithZone("").Unmap()
			if netguard.IsBlockedMetadataAddr(unmapped) {
				return nil, fmt.Errorf("resolved IP %s for %q blocked by cloud metadata/link-local/unspecified SSRF policy", unmapped.String(), host)
			}
			if m.isSelfTarget(unmapped.String(), port) {
				return nil, fmt.Errorf("resolved target %s:%s blocked by self-SSRF policy", unmapped.String(), port)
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

func browserIsLoopbackHostname(normHost string) bool {
	return normHost == "localhost" || strings.HasSuffix(normHost, ".localhost")
}

func browserParseAnyIP(normHost string) (netip.Addr, bool) {
	if addr, err := netip.ParseAddr(normHost); err == nil {
		return addr.WithZone("").Unmap(), true
	}
	return netguard.ParseObfuscatedIPv4(normHost)
}

func browserIsBlockedMetadataHost(host string) bool {
	return netguard.IsBlockedMetadataHost(browserNormalizeHost(host))
}

func browserIsBlockedMetadataAddr(addr netip.Addr) bool {
	return netguard.IsBlockedMetadataAddr(addr)
}

func browserIsLoopbackOrUnspecified(host string) bool {
	h := browserNormalizeHost(host)
	if browserIsLoopbackHostname(h) {
		return true
	}
	if addr, ok := browserParseAnyIP(h); ok {
		return addr.IsLoopback() || addr.IsUnspecified()
	}
	return false
}

func browserIsUnspecifiedHost(normHost string) bool {
	if normHost == "" || normHost == "0.0.0.0" || normHost == "::" {
		return true
	}
	if addr, ok := browserParseAnyIP(normHost); ok {
		return addr.IsUnspecified()
	}
	return false
}

func browserIsLocalInterfaceIP(target netip.Addr) bool {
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
		return netguard.IsSelfPort(p)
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

	hostAddr, hostIsIP := browserParseAnyIP(normHost)
	hasBrowserExplicit := false
	wildcardMatched := false
	checkSpec := func(spec string, countsAsBrowserExplicit bool) bool {
		rh, rp := browserParseHostPortSpec(spec)
		if rp == "" {
			return false
		}
		if countsAsBrowserExplicit {
			hasBrowserExplicit = true
		}
		if rp != p {
			return false
		}
		if browserIsUnspecifiedHost(rh) {
			wildcardMatched = true
			return false
		}
		if rh == normHost {
			return true
		}
		if hostIsIP {
			if specAddr, specIsIP := browserParseAnyIP(rh); specIsIP && specAddr == hostAddr {
				return true
			}
		}
		return false
	}

	if envURL := strings.TrimSpace(os.Getenv("ZENIT_OPS_URL")); envURL != "" && checkSpec(envURL, false) {
		return true
	}
	if m != nil {
		m.stateMu.RLock()
		instAddr := m.selfListenAddr
		m.stateMu.RUnlock()
		if instAddr != "" && checkSpec(instAddr, true) {
			return true
		}
	}
	browserSelfListenMu.RLock()
	for _, spec := range browserSelfListenAddrs {
		if checkSpec(spec, true) {
			browserSelfListenMu.RUnlock()
			return true
		}
	}
	browserSelfListenMu.RUnlock()

	if wildcardMatched && hostIsIP && browserIsLocalInterfaceIP(hostAddr) {
		return true
	}
	if !hasBrowserExplicit && netguard.IsSelfHostPort(normHost, p) {
		return true
	}
	return false
}
