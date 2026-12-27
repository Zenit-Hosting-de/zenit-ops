package environments

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
)

const (
	healthProbeTimeout      = 8 * time.Second
	healthProbeMaxBodyBytes = 4 * 1024 // 4 KiB
	healthProbeMaxRedirects = 5
)

var healthProbeURLPolicy = netguard.URLPolicy{
	AllowLoopback: true,
	BlockSelf:     true,
	BlockMetadata: true,
}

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
// delegating SSRF validation (cloud metadata/IMDS, link-local, and Zenit Ops self-targets) to netguard.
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

	if _, err := netguard.ValidateOutboundURL(target, healthProbeURLPolicy); err != nil {
		res.Error = err.Error()
		return res
	}

	if ctx == nil {
		ctx = context.Background()
	}
	probeCtx, cancel := context.WithTimeout(ctx, healthProbeTimeout)
	defer cancel()

	client := netguard.NewHardenedHTTPClient(healthProbeTimeout, healthProbeMaxRedirects, healthProbeURLPolicy)
	if tr, ok := client.Transport.(*http.Transport); ok {
		tr.DisableKeepAlives = true
		defer tr.CloseIdleConnections()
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
