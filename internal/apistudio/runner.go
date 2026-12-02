package apistudio

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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
	defaultExecuteTimeout = 10 * time.Second
	maxExecuteTimeout     = 30 * time.Second
	maxResponseBodyBytes  = 256 * 1024 // 256 KiB
	maxRedirects          = 10
)

var (
	selfListenMu    sync.RWMutex
	selfListenAddrs []string

	blockedMetadataPrefixes = []netip.Prefix{
		netip.MustParsePrefix("169.254.0.0/16"),   // IPv4 link-local & AWS/GCP/Azure IMDS
		netip.MustParsePrefix("fe80::/10"),        // IPv6 link-local
		netip.MustParsePrefix("fd00:ec2::254/128"), // AWS IPv6 IMDS
		netip.MustParsePrefix("100.100.100.200/32"), // Alibaba Cloud metadata
	}
)

// RegisterSelfListenAddr registers Zenit Ops's own HTTP listen address (for example
// "127.0.0.1:4310", ":3333", or "http://127.0.0.1:3333") so SSRF guards prevent
// API Studio and MCP tools from calling Zenit Ops's own admin HTTP API.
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

// IsSelfTarget reports whether u targets Zenit Ops's own HTTP listen address or port.
func IsSelfTarget(u *url.URL) bool {
	if u == nil {
		return false
	}
	host := normalizeHost(u.Hostname())
	if host == "" {
		return false
	}
	port := effectiveURLPort(u)
	return isSelfHostPort(host, port)
}

// Execute runs a live HTTP request with bounded timeouts, bounded response reads,
// cloud metadata & self-SSRF blocking, optional loopback-only SSRF protection,
// JSON pretty-printing, and automated assertions.
func Execute(ctx context.Context, req ExecuteRequest, localOnly bool) ExecuteResponse {
	method := strings.ToUpper(strings.TrimSpace(req.Method))
	rawURL := strings.TrimSpace(req.URL)

	resp := ExecuteResponse{
		ID:         newRandomID("exec"),
		Timestamp:  time.Now().UTC(),
		Method:     method,
		URL:        rawURL,
		Headers:    make(map[string]string),
		Assertions: make([]AssertionResult, 0, len(req.Assertions)),
		AllPassed:  false,
	}

	if !isValidHTTPMethod(method) {
		resp.Error = fmt.Sprintf("invalid HTTP method %q (allowed: GET, POST, PUT, PATCH, DELETE, HEAD, OPTIONS)", req.Method)
		return resp
	}

	parsedURL, err := validateRequestURL(rawURL, localOnly)
	if err != nil {
		resp.Error = err.Error()
		return resp
	}

	timeout := defaultExecuteTimeout
	if req.TimeoutMs > 0 {
		timeout = time.Duration(req.TimeoutMs) * time.Millisecond
		if timeout > maxExecuteTimeout {
			timeout = maxExecuteTimeout
		}
	}

	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var bodyReader io.Reader
	if req.Body != "" {
		bodyReader = strings.NewReader(req.Body)
	}

	httpReq, err := http.NewRequestWithContext(reqCtx, method, parsedURL.String(), bodyReader)
	if err != nil {
		resp.Error = fmt.Sprintf("build request: %v", err)
		return resp
	}

	for k, v := range req.Headers {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		httpReq.Header.Set(key, v)
	}
	if req.Body != "" && httpReq.Header.Get("Content-Type") == "" {
		trimmed := strings.TrimSpace(req.Body)
		if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Valid([]byte(trimmed)) {
			httpReq.Header.Set("Content-Type", "application/json")
		}
	}

	dialer := &net.Dialer{Timeout: timeout, KeepAlive: 15 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(dialCtx context.Context, network, addr string) (net.Conn, error) {
			host, port, splitErr := net.SplitHostPort(addr)
			if splitErr != nil {
				return nil, fmt.Errorf("invalid dial address %q: %w", addr, splitErr)
			}
			normHost := normalizeHost(host)
			if isBlockedMetadataHost(normHost) {
				return nil, fmt.Errorf("host %q blocked by cloud metadata/link-local SSRF policy", normHost)
			}
			if isSelfHostPort(normHost, port) {
				return nil, fmt.Errorf("target %s:%s blocked by self-SSRF policy", normHost, port)
			}

			ips, lookupErr := net.DefaultResolver.LookupIPAddr(dialCtx, normHost)
			if lookupErr != nil {
				return nil, lookupErr
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("no IP addresses resolved for %q", normHost)
			}
			for _, ipAddr := range ips {
				parsed, ok := netip.AddrFromSlice(ipAddr.IP)
				if !ok {
					continue
				}
				unmapped := parsed.Unmap()
				if isBlockedMetadataAddr(unmapped) {
					return nil, fmt.Errorf("resolved IP %s for %q blocked by cloud metadata/link-local SSRF policy", unmapped.String(), normHost)
				}
				if localOnly && !unmapped.IsLoopback() {
					return nil, fmt.Errorf("resolved IP %s for %q blocked by localOnly SSRF policy", unmapped.String(), normHost)
				}
				if (unmapped.IsLoopback() || unmapped.IsUnspecified()) && isSelfPort(port) {
					return nil, fmt.Errorf("resolved loopback target %s:%s blocked by self-SSRF policy", unmapped.String(), port)
				}
			}

			// Pin the validated IP so DNS rebinding cannot occur between lookup and connect.
			var lastErr error
			for _, ipAddr := range ips {
				conn, dErr := dialer.DialContext(dialCtx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if dErr == nil {
					return conn, nil
				}
				lastErr = dErr
			}
			return nil, lastErr
		},
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			if _, vErr := validateRequestURL(nextReq.URL.String(), localOnly); vErr != nil {
				return fmt.Errorf("redirect blocked: %w", vErr)
			}
			return nil
		},
	}

	start := time.Now()
	httpResp, err := client.Do(httpReq)
	resp.LatencyMs = time.Since(start).Milliseconds()
	if resp.LatencyMs < 0 {
		resp.LatencyMs = 0
	}
	if err != nil {
		resp.Error = fmt.Sprintf("request failed: %v", err)
		return resp
	}
	defer httpResp.Body.Close()

	resp.StatusCode = httpResp.StatusCode
	resp.StatusText = http.StatusText(httpResp.StatusCode)
	if resp.StatusText == "" {
		resp.StatusText = httpResp.Status
	}

	for k, vals := range httpResp.Header {
		resp.Headers[k] = strings.Join(vals, ", ")
	}

	rawBody, readErr := io.ReadAll(io.LimitReader(httpResp.Body, maxResponseBodyBytes+1))
	if readErr != nil {
		resp.Error = fmt.Sprintf("read response body: %v", readErr)
		return resp
	}

	if len(rawBody) > maxResponseBodyBytes {
		resp.BodyTruncated = true
		rawBody = rawBody[:maxResponseBodyBytes]
	}
	resp.SizeBytes = len(rawBody)

	rawBodyStr := string(rawBody)
	resp.Body = rawBodyStr

	contentType := strings.ToLower(httpResp.Header.Get("Content-Type"))
	trimmedBody := bytes.TrimSpace(rawBody)

	var parsedJSON any
	hasParsedJSON := false
	if !resp.BodyTruncated && len(trimmedBody) > 0 {
		looksJSON := strings.Contains(contentType, "json") || trimmedBody[0] == '{' || trimmedBody[0] == '['
		if looksJSON && json.Valid(trimmedBody) {
			resp.IsJSON = true
			var pretty bytes.Buffer
			if indentErr := json.Indent(&pretty, trimmedBody, "", "  "); indentErr == nil {
				resp.Body = pretty.String()
			}
			dec := json.NewDecoder(bytes.NewReader(trimmedBody))
			dec.UseNumber()
			if decErr := dec.Decode(&parsedJSON); decErr == nil {
				hasParsedJSON = true
			}
		}
	} else if resp.BodyTruncated && strings.Contains(contentType, "json") {
		resp.IsJSON = true
	}

	allPassed := true
	for _, spec := range req.Assertions {
		res := evaluateAssertion(spec, resp, rawBodyStr, httpResp.Header, parsedJSON, hasParsedJSON)
		if !res.Passed {
			allPassed = false
		}
		resp.Assertions = append(resp.Assertions, res)
	}
	resp.AllPassed = resp.Error == "" && allPassed

	return resp
}

func validateRequestURL(rawURL string, localOnly bool) (*url.URL, error) {
	if rawURL == "" {
		return nil, errors.New("url is required")
	}
	u, err := url.Parse(rawURL)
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
	if isBlockedMetadataHost(host) {
		return nil, fmt.Errorf("host %q blocked by cloud metadata/link-local SSRF policy", host)
	}
	if IsSelfTarget(u) {
		return nil, fmt.Errorf("target %q blocked by self-SSRF policy (Zenit Ops internal API cannot be targeted)", u.Host)
	}
	if localOnly && !isLoopbackHost(host) {
		return nil, fmt.Errorf("host %q blocked by localOnly SSRF policy (only 127.0.0.1, localhost, and ::1 are allowed)", host)
	}
	return u, nil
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

func isBlockedMetadataHost(host string) bool {
	h := normalizeHost(host)
	switch h {
	case "metadata.google.internal", "metadata.goog", "metadata.internal", "instance-data", "169.254.169.254", "100.100.100.200", "fd00:ec2::254":
		return true
	}
	if addr, err := netip.ParseAddr(h); err == nil {
		return isBlockedMetadataAddr(addr)
	}
	return false
}

func isBlockedMetadataAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return false
	}
	a := addr.Unmap()
	if a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() {
		return true
	}
	for _, pfx := range blockedMetadataPrefixes {
		if pfx.Contains(a) {
			return true
		}
	}
	return false
}

func isLoopbackOrUnspecifiedHost(host string) bool {
	h := normalizeHost(host)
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

func isSelfPort(port string) bool {
	p := strings.TrimSpace(port)
	if p == "" {
		return false
	}
	if p == "4310" || p == "3333" {
		return true
	}
	if envPort := strings.TrimSpace(os.Getenv("ZENIT_OPS_PORT")); envPort != "" && p == envPort {
		return true
	}
	if envURL := strings.TrimSpace(os.Getenv("ZENIT_OPS_URL")); envURL != "" {
		if _, ep := parseHostPortSpec(envURL); ep != "" && p == ep {
			return true
		}
	}
	selfListenMu.RLock()
	defer selfListenMu.RUnlock()
	for _, spec := range selfListenAddrs {
		if _, rp := parseHostPortSpec(spec); rp != "" && p == rp {
			return true
		}
	}
	return false
}

func isSelfHostPort(host, port string) bool {
	normHost := normalizeHost(host)
	p := strings.TrimSpace(port)
	if normHost == "" || p == "" {
		return false
	}
	if isLoopbackOrUnspecifiedHost(normHost) && isSelfPort(p) {
		return true
	}
	selfListenMu.RLock()
	defer selfListenMu.RUnlock()
	for _, spec := range selfListenAddrs {
		rh, rp := parseHostPortSpec(spec)
		if rp != "" && rp == p && rh != "" && rh == normHost {
			return true
		}
	}
	return false
}

func isLoopbackHost(host string) bool {
	switch normalizeHost(host) {
	case "127.0.0.1", "localhost", "::1":
		return true
	default:
		return false
	}
}

func evaluateAssertion(
	spec AssertionSpec,
	resp ExecuteResponse,
	rawBodyStr string,
	respHeaders http.Header,
	parsedJSON any,
	hasParsedJSON bool,
) AssertionResult {
	res := AssertionResult{Spec: spec}
	kind := strings.ToLower(strings.TrimSpace(spec.Type))

	switch kind {
	case "status_eq":
		res.Actual = strconv.Itoa(resp.StatusCode)
		want, err := strconv.Atoi(strings.TrimSpace(spec.Expected))
		if err != nil {
			res.Passed = false
			res.Message = fmt.Sprintf("invalid expected status %q", spec.Expected)
			return res
		}
		if resp.StatusCode == want {
			res.Passed = true
			res.Message = fmt.Sprintf("status %d equals %d", resp.StatusCode, want)
		} else {
			res.Passed = false
			res.Message = fmt.Sprintf("expected status %d, got %d", want, resp.StatusCode)
		}

	case "status_2xx":
		res.Actual = strconv.Itoa(resp.StatusCode)
		if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
			res.Passed = true
			res.Message = fmt.Sprintf("status %d is 2xx", resp.StatusCode)
		} else {
			res.Passed = false
			res.Message = fmt.Sprintf("expected 2xx status, got %d", resp.StatusCode)
		}

	case "body_contains":
		if strings.Contains(resp.Body, spec.Expected) || strings.Contains(rawBodyStr, spec.Expected) {
			res.Passed = true
			res.Actual = "matched"
			res.Message = fmt.Sprintf("body contains %q", spec.Expected)
		} else {
			res.Passed = false
			res.Actual = "not found"
			res.Message = fmt.Sprintf("body does not contain %q", spec.Expected)
		}

	case "json_field_eq":
		if !hasParsedJSON {
			res.Passed = false
			res.Actual = ""
			res.Message = "response body is not valid JSON"
			return res
		}
		val, found := lookupJSONPath(parsedJSON, spec.Target)
		if !found {
			res.Passed = false
			res.Actual = ""
			res.Message = fmt.Sprintf("JSON path %q not found", spec.Target)
			return res
		}
		actualStr := stringifyJSONValue(val)
		res.Actual = actualStr
		if actualStr == spec.Expected {
			res.Passed = true
			res.Message = fmt.Sprintf("JSON field %q equals %q", spec.Target, spec.Expected)
		} else {
			res.Passed = false
			res.Message = fmt.Sprintf("JSON field %q expected %q, got %q", spec.Target, spec.Expected, actualStr)
		}

	case "latency_lt_ms":
		res.Actual = strconv.FormatInt(resp.LatencyMs, 10)
		threshold, err := strconv.ParseInt(strings.TrimSpace(spec.Expected), 10, 64)
		if err != nil {
			res.Passed = false
			res.Message = fmt.Sprintf("invalid latency threshold %q", spec.Expected)
			return res
		}
		if resp.LatencyMs < threshold {
			res.Passed = true
			res.Message = fmt.Sprintf("latency %dms < %dms", resp.LatencyMs, threshold)
		} else {
			res.Passed = false
			res.Message = fmt.Sprintf("latency %dms is not < %dms", resp.LatencyMs, threshold)
		}

	case "header_exists":
		target := strings.TrimSpace(spec.Target)
		if target == "" {
			target = strings.TrimSpace(spec.Expected)
		}
		if target == "" {
			res.Passed = false
			res.Message = "header name is required"
			return res
		}
		targetLower := strings.ToLower(target)
		for k, vals := range respHeaders {
			if strings.ToLower(k) == targetLower {
				res.Passed = true
				res.Actual = strings.Join(vals, ", ")
				res.Message = fmt.Sprintf("header %q is present", target)
				return res
			}
		}
		res.Passed = false
		res.Actual = ""
		res.Message = fmt.Sprintf("header %q not found", target)

	default:
		res.Passed = false
		res.Message = fmt.Sprintf("unsupported assertion type %q", spec.Type)
	}

	return res
}

func lookupJSONPath(root any, path string) (any, bool) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, false
	}
	parts := strings.Split(path, ".")
	cur := root
	for _, part := range parts {
		if part == "" {
			return nil, false
		}
		switch node := cur.(type) {
		case map[string]any:
			next, ok := node[part]
			if !ok {
				return nil, false
			}
			cur = next
		case []any:
			idx, err := strconv.Atoi(part)
			if err != nil || idx < 0 || idx >= len(node) {
				return nil, false
			}
			cur = node[idx]
		default:
			return nil, false
		}
	}
	return cur, true
}

func stringifyJSONValue(val any) string {
	switch v := val.(type) {
	case nil:
		return "null"
	case string:
		return v
	case json.Number:
		return v.String()
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		b, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprintf("%v", v)
		}
		return string(b)
	}
}

func newRandomID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}
