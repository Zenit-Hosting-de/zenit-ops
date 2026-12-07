package environments

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
)

const (
	healthProbeTimeout      = 8 * time.Second
	healthProbeMaxBodyBytes = 4 * 1024 // 4 KiB
	healthProbeMaxRedirects = 5
)

var (
	_, ipv4LinkLocalNet, _ = net.ParseCIDR("169.254.0.0/16")
	awsIPv6IMDS            = net.ParseIP("fd00:ec2::254")
)

// HealthProbeResult captures the outcome of a live HTTP health check against an environment.
type HealthProbeResult struct {
	OK         bool      `json:"ok"`
	URL        string    `json:"url"`
	StatusCode int       `json:"statusCode,omitempty"`
	StatusText string    `json:"statusText,omitempty"`
	LatencyMs  int64     `json:"latencyMs"`
	FinalURL   string    `json:"finalUrl,omitempty"`
	Error      string    `json:"error,omitempty"`
	CheckedAt  time.Time `json:"checkedAt"`
}

// ProbeHealth executes an HTTP GET health check against env.HealthURL (or env.BaseURL as fallback),
// blocking cloud metadata / IMDS and link-local addresses.
func ProbeHealth(ctx context.Context, env Environment) HealthProbeResult {
	checkedAt := time.Now().UTC()
	target := strings.TrimSpace(env.HealthURL)
	if target == "" {
		target = strings.TrimSpace(env.BaseURL)
	}
	res := HealthProbeResult{
		OK:        false,
		URL:       target,
		CheckedAt: checkedAt,
	}
	if target == "" {
		res.Error = "no healthUrl or baseUrl configured for environment"
		return res
	}

	if err := validateHealthProbeURL(target); err != nil {
		res.Error = err.Error()
		return res
	}

	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, healthProbeTimeout)
	defer cancel()

	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 0,
	}
	transport := &http.Transport{
		DisableKeepAlives: true,
		DialContext: func(dctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			if err := validateHealthProbeHost(host); err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(dctx, host)
			if err != nil {
				return nil, err
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("failed to resolve host %q", host)
			}
			// Checked at dial time so every redirect hop is covered too.
			if netguard.IsSelfHostPort(host, port) {
				return nil, errors.New("blocked health probe target (Zenit Ops selbst)")
			}
			for _, ipAddr := range ips {
				if isBlockedHealthProbeIP(ipAddr.IP) {
					return nil, fmt.Errorf("blocked health probe target IP %s (cloud metadata / link-local)", ipAddr.IP.String())
				}
				if netguard.IsSelfHostPort(ipAddr.IP.String(), port) {
					return nil, errors.New("blocked health probe target (Zenit Ops selbst)")
				}
			}
			// Dial the first resolved safe IP directly to prevent DNS rebinding.
			return dialer.DialContext(dctx, network, net.JoinHostPort(ips[0].IP.String(), port))
		},
	}

	client := &http.Client{
		Timeout:   healthProbeTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= healthProbeMaxRedirects {
				return errors.New("stopped after too many redirects")
			}
			return validateHealthProbeURL(req.URL.String())
		},
	}

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, target, nil)
	if err != nil {
		res.Error = fmt.Sprintf("invalid health probe request: %v", err)
		return res
	}
	req.Header.Set("User-Agent", "ZenitOps-HealthProbe/1.0")
	req.Header.Set("Accept", "*/*")

	start := time.Now()
	resp, err := client.Do(req)
	res.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		return res
	}
	defer resp.Body.Close()

	// Drain up to 4 KiB and discard the rest so we never pull large payloads into memory.
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, healthProbeMaxBodyBytes))

	res.StatusCode = resp.StatusCode
	res.StatusText = http.StatusText(resp.StatusCode)
	if res.StatusText == "" {
		res.StatusText = resp.Status
	}
	if resp.Request != nil && resp.Request.URL != nil {
		res.FinalURL = resp.Request.URL.String()
	}
	res.OK = resp.StatusCode >= 200 && resp.StatusCode < 400
	return res
}

func validateHealthProbeURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("invalid health url: %w", err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported url scheme %q (only http and https are allowed)", u.Scheme)
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return errors.New("health url host is required")
	}
	return validateHealthProbeHost(host)
}

func validateHealthProbeHost(host string) error {
	clean := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if clean == "" {
		return errors.New("health url host is required")
	}
	if clean == "169.254.169.254" ||
		clean == "metadata.google.internal" ||
		strings.HasSuffix(clean, ".metadata.google.internal") ||
		clean == "metadata.goog" ||
		clean == "metadata" {
		return fmt.Errorf("blocked health probe host %q (cloud metadata / IMDS)", host)
	}
	if ip := net.ParseIP(clean); ip != nil {
		if isBlockedHealthProbeIP(ip) {
			return fmt.Errorf("blocked health probe IP %q (cloud metadata / link-local)", ip.String())
		}
	}
	return nil
}

func isBlockedHealthProbeIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		if ipv4LinkLocalNet != nil && ipv4LinkLocalNet.Contains(ip4) {
			return true
		}
		return false
	}
	if ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return true
	}
	if awsIPv6IMDS != nil && ip.Equal(awsIPv6IMDS) {
		return true
	}
	return false
}
