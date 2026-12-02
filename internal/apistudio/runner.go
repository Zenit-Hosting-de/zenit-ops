package apistudio

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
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
	"path/filepath"
	"regexp"
	"sort"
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

	reDotEnvKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

	blockedMetadataPrefixes = []netip.Prefix{
		netip.MustParsePrefix("169.254.0.0/16"),     // IPv4 link-local & AWS/GCP/Azure IMDS
		netip.MustParsePrefix("fe80::/10"),          // IPv6 link-local
		netip.MustParsePrefix("fd00:ec2::254/128"),  // AWS IPv6 IMDS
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

// interpolateVars replaces {{varName}} placeholders with values from vars.
func interpolateVars(s string, vars map[string]string) string {
	if s == "" || len(vars) == 0 || !strings.Contains(s, "{{") {
		return s
	}
	return reTemplateVar.ReplaceAllStringFunc(s, func(match string) string {
		m := reTemplateVar.FindStringSubmatch(match)
		if len(m) < 2 {
			return match
		}
		if val, ok := vars[m[1]]; ok {
			return val
		}
		return match
	})
}

func resolveExecuteRequest(req ExecuteRequest) (method, finalURL, body string, headers map[string]string, auth *APIAuthConfig) {
	vars := req.Variables
	method = strings.ToUpper(strings.TrimSpace(req.Method))
	finalURL = strings.TrimSpace(interpolateVars(req.URL, vars))

	if len(req.QueryParams) > 0 && finalURL != "" {
		if u, err := url.Parse(finalURL); err == nil {
			q := u.Query()
			keys := make([]string, 0, len(req.QueryParams))
			for k := range req.QueryParams {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				ik := strings.TrimSpace(interpolateVars(k, vars))
				if ik == "" {
					continue
				}
				iv := interpolateVars(req.QueryParams[k], vars)
				q.Set(ik, iv)
			}
			u.RawQuery = q.Encode()
			finalURL = u.String()
		}
	}

	body = interpolateVars(req.Body, vars)

	headers = make(map[string]string, len(req.Headers))
	for k, v := range req.Headers {
		key := strings.TrimSpace(interpolateVars(k, vars))
		if key == "" {
			continue
		}
		headers[key] = interpolateVars(v, vars)
	}

	if req.Auth != nil {
		a := *req.Auth
		a.Type = strings.ToLower(strings.TrimSpace(a.Type))
		a.Token = interpolateVars(a.Token, vars)
		a.Username = interpolateVars(a.Username, vars)
		a.Password = interpolateVars(a.Password, vars)
		a.HeaderName = strings.TrimSpace(interpolateVars(a.HeaderName, vars))
		a.Value = interpolateVars(a.Value, vars)
		auth = &a
	}
	return method, finalURL, body, headers, auth
}

func applyAuthToHeaders(h http.Header, auth *APIAuthConfig) {
	if auth == nil {
		return
	}
	switch strings.ToLower(strings.TrimSpace(auth.Type)) {
	case "", "none":
		return
	case "bearer":
		if auth.Token != "" {
			h.Set("Authorization", "Bearer "+auth.Token)
		}
	case "basic":
		if auth.Username != "" || auth.Password != "" {
			creds := base64.StdEncoding.EncodeToString([]byte(auth.Username + ":" + auth.Password))
			h.Set("Authorization", "Basic "+creds)
		}
	case "api_key":
		hdr := strings.TrimSpace(auth.HeaderName)
		if hdr == "" {
			hdr = "X-API-Key"
		}
		if auth.Value != "" {
			h.Set(hdr, auth.Value)
		}
	}
}

// ExportCURL formats an ExecuteRequest as a copy-pastable POSIX cURL command.
func ExportCURL(req ExecuteRequest) string {
	method, finalURL, body, headers, auth := resolveExecuteRequest(req)
	if method == "" {
		method = "GET"
	}

	parts := []string{"curl"}
	if req.FollowRedirects == nil || *req.FollowRedirects {
		parts = append(parts, "-L")
	}
	parts = append(parts, "-X", method)

	mergedHeaders := make(map[string]string, len(headers)+2)
	for k, v := range headers {
		mergedHeaders[k] = v
	}

	if auth != nil {
		switch auth.Type {
		case "bearer":
			if auth.Token != "" {
				mergedHeaders["Authorization"] = "Bearer " + auth.Token
			}
		case "basic":
			if auth.Username != "" || auth.Password != "" {
				parts = append(parts, "-u", shellSingleQuote(auth.Username+":"+auth.Password))
			}
		case "api_key":
			hdr := auth.HeaderName
			if hdr == "" {
				hdr = "X-API-Key"
			}
			if auth.Value != "" {
				mergedHeaders[hdr] = auth.Value
			}
		}
	}

	if body != "" {
		hasCT := false
		for k := range mergedHeaders {
			if strings.EqualFold(k, "Content-Type") {
				hasCT = true
				break
			}
		}
		if !hasCT {
			trimmed := strings.TrimSpace(body)
			if (strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[")) && json.Valid([]byte(trimmed)) {
				mergedHeaders["Content-Type"] = "application/json"
			}
		}
	}

	hdrKeys := make([]string, 0, len(mergedHeaders))
	for k := range mergedHeaders {
		hdrKeys = append(hdrKeys, k)
	}
	sort.Strings(hdrKeys)
	for _, k := range hdrKeys {
		parts = append(parts, "-H", shellSingleQuote(k+": "+mergedHeaders[k]))
	}

	if body != "" {
		parts = append(parts, "--data-raw", shellSingleQuote(body))
	}

	parts = append(parts, shellSingleQuote(finalURL))
	return strings.Join(parts, " ")
}

func shellSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func loadWorkspaceDotEnvFallback(wsPath string) map[string]string {
	out := make(map[string]string)
	wsPath = strings.TrimSpace(wsPath)
	if wsPath == "" {
		return out
	}
	for _, fname := range []string{".env", ".env.local"} {
		raw, err := os.ReadFile(filepath.Join(wsPath, fname))
		if err != nil || len(raw) == 0 {
			continue
		}
		content := strings.ReplaceAll(string(raw), "\r\n", "\n")
		lines := strings.Split(content, "\n")
		for _, rawLine := range lines {
			line := strings.TrimSpace(rawLine)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if strings.HasPrefix(line, "export ") {
				line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
			}
			eqIdx := strings.IndexByte(line, '=')
			if eqIdx <= 0 {
				continue
			}
			key := strings.TrimSpace(line[:eqIdx])
			if !reDotEnvKey.MatchString(key) {
				continue
			}
			val := strings.TrimSpace(line[eqIdx+1:])
			if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
				val = val[1 : len(val)-1]
			} else {
				for i := 0; i < len(val); i++ {
					if val[i] == '#' && i > 0 && (val[i-1] == ' ' || val[i-1] == '\t') {
						val = strings.TrimSpace(val[:i])
						break
					}
				}
			}
			out[key] = val
		}
	}
	return out
}

// Execute runs a live HTTP request with bounded timeouts, bounded response reads,
// {{var}} interpolation, structured auth, cloud metadata & self-SSRF blocking,
// optional loopback-only SSRF protection, cross-host redirect header stripping,
// JSON pretty-printing, and automated assertions.
func Execute(ctx context.Context, req ExecuteRequest, localOnly bool) ExecuteResponse {
	method, rawURL, body, interpHeaders, interpAuth := resolveExecuteRequest(req)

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
	if body != "" {
		bodyReader = strings.NewReader(body)
	}

	httpReq, err := http.NewRequestWithContext(reqCtx, method, parsedURL.String(), bodyReader)
	if err != nil {
		resp.Error = fmt.Sprintf("build request: %v", err)
		return resp
	}

	for k, v := range interpHeaders {
		httpReq.Header.Set(k, v)
	}
	applyAuthToHeaders(httpReq.Header, interpAuth)
	if body != "" && httpReq.Header.Get("Content-Type") == "" {
		trimmed := strings.TrimSpace(body)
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

	followRedirects := req.FollowRedirects == nil || *req.FollowRedirects
	client := &http.Client{
		Timeout:   timeout,
		Transport: transport,
		CheckRedirect: func(nextReq *http.Request, via []*http.Request) error {
			if !followRedirects {
				return http.ErrUseLastResponse
			}
			if len(via) >= maxRedirects {
				return fmt.Errorf("stopped after %d redirects", maxRedirects)
			}
			if _, vErr := validateRequestURL(nextReq.URL.String(), localOnly); vErr != nil {
				return fmt.Errorf("redirect blocked: %w", vErr)
			}
			if len(via) > 0 {
				prevURL := via[len(via)-1].URL
				origURL := via[0].URL
				if isCrossHostOrDowngrade(prevURL, nextReq.URL) || isCrossHostOrDowngrade(origURL, nextReq.URL) {
					nextReq.Header.Del("Authorization")
					nextReq.Header.Del("Proxy-Authorization")
					nextReq.Header.Del("Cookie")
					nextReq.Header.Del("X-API-Key")
				}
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

func isCrossHostOrDowngrade(prev, next *url.URL) bool {
	if prev == nil || next == nil {
		return false
	}
	if normalizeHost(prev.Hostname()) != normalizeHost(next.Hostname()) {
		return true
	}
	if effectiveURLPort(prev) != effectiveURLPort(next) {
		return true
	}
	if strings.EqualFold(prev.Scheme, "https") && strings.EqualFold(next.Scheme, "http") {
		return true
	}
	return false
}

func isSelfPort(port string) bool {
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
		return p == "3333"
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

	case "body_not_contains":
		if strings.Contains(resp.Body, spec.Expected) || strings.Contains(rawBodyStr, spec.Expected) {
			res.Passed = false
			res.Actual = "found"
			res.Message = fmt.Sprintf("body unexpectedly contains %q", spec.Expected)
		} else {
			res.Passed = true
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

	case "json_field_exists":
		if !hasParsedJSON {
			res.Passed = false
			res.Actual = ""
			res.Message = "response body is not valid JSON"
			return res
		}
		targetPath := strings.TrimSpace(spec.Target)
		if targetPath == "" {
			targetPath = strings.TrimSpace(spec.Expected)
		}
		val, found := lookupJSONPath(parsedJSON, targetPath)
		if !found {
			res.Passed = false
			res.Actual = ""
			res.Message = fmt.Sprintf("JSON path %q does not exist", targetPath)
			return res
		}
		res.Passed = true
		res.Actual = stringifyJSONValue(val)
		res.Message = fmt.Sprintf("JSON field %q exists", targetPath)

	case "regex_match":
		pattern := spec.Expected
		if pattern == "" {
			res.Passed = false
			res.Message = "regex pattern is required"
			return res
		}
		re, err := regexp.Compile(pattern)
		if err != nil {
			res.Passed = false
			res.Message = fmt.Sprintf("invalid regex %q: %v", pattern, err)
			return res
		}
		haystack := rawBodyStr
		if targetPath := strings.TrimSpace(spec.Target); targetPath != "" {
			if !hasParsedJSON {
				res.Passed = false
				res.Message = "response body is not valid JSON for targeted regex_match"
				return res
			}
			val, found := lookupJSONPath(parsedJSON, targetPath)
			if !found {
				res.Passed = false
				res.Message = fmt.Sprintf("JSON path %q not found", targetPath)
				return res
			}
			haystack = stringifyJSONValue(val)
		}
		if matched := re.FindString(haystack); matched != "" || re.MatchString(haystack) {
			res.Passed = true
			res.Actual = matched
			res.Message = fmt.Sprintf("matched regex %q", pattern)
		} else if targetPath := strings.TrimSpace(spec.Target); targetPath == "" && re.MatchString(resp.Body) {
			res.Passed = true
			res.Actual = re.FindString(resp.Body)
			res.Message = fmt.Sprintf("matched regex %q", pattern)
		} else {
			res.Passed = false
			res.Actual = "no match"
			res.Message = fmt.Sprintf("did not match regex %q", pattern)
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

	case "header_eq":
		target := strings.TrimSpace(spec.Target)
		if target == "" {
			res.Passed = false
			res.Message = "header name is required"
			return res
		}
		targetLower := strings.ToLower(target)
		for k, vals := range respHeaders {
			if strings.ToLower(k) == targetLower {
				actual := strings.Join(vals, ", ")
				res.Actual = actual
				if actual == spec.Expected {
					res.Passed = true
					res.Message = fmt.Sprintf("header %q equals %q", target, spec.Expected)
				} else {
					res.Passed = false
					res.Message = fmt.Sprintf("header %q expected %q, got %q", target, spec.Expected, actual)
				}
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
