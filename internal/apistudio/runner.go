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
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultExecuteTimeout = 10 * time.Second
	maxExecuteTimeout     = 30 * time.Second
	maxResponseBodyBytes  = 256 * 1024 // 256 KiB
	maxRedirects          = 10
)

// Execute runs a live HTTP request with bounded timeouts, bounded response reads,
// optional loopback-only SSRF protection, JSON pretty-printing, and automated assertions.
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

	client := &http.Client{
		Timeout: timeout,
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
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return nil, errors.New("url host is required")
	}
	if localOnly && !isLoopbackHost(host) {
		return nil, fmt.Errorf("host %q blocked by localOnly SSRF policy (only 127.0.0.1, localhost, and ::1 are allowed)", host)
	}
	return u, nil
}

func isLoopbackHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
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
