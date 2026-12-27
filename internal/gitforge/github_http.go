package gitforge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

// --- Internal HTTP helpers ---

type githubAPIError struct {
	StatusCode int
	Message    string
}

func (e *githubAPIError) Error() string {
	if e.Message != "" {
		return fmt.Sprintf("github API error (%d): %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("github API error (%d)", e.StatusCode)
}

func (c *GitHubClient) doJSON(ctx context.Context, method, path string, reqBody any, out any) error {
	_, err := c.doJSONWithHeaders(ctx, method, path, reqBody, out)
	return err
}

func (c *GitHubClient) doJSONWithHeaders(ctx context.Context, method, path string, reqBody any, out any) (http.Header, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	var bodyReader io.Reader
	if reqBody != nil {
		encoded, err := json.Marshal(reqBody)
		if err != nil {
			return nil, fmt.Errorf("marshal request body: %w", err)
		}
		bodyReader = bytes.NewReader(encoded)
	}

	fullURL := c.apiBaseURL + path
	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	c.applyHeaders(req, reqBody != nil)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.Header, githubReadAPIError(resp)
	}

	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return resp.Header, nil
	}

	if err := json.NewDecoder(io.LimitReader(resp.Body, githubMaxJSONBodyBytes)).Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return resp.Header, nil
		}
		return resp.Header, fmt.Errorf("decode github response: %w", err)
	}
	return resp.Header, nil
}

func (c *GitHubClient) fetchJobLogTail(ctx context.Context, path string, maxBytes int) (string, error) {
	out, _, err := c.fetchJobLogTailWithTrunc(ctx, path, maxBytes)
	return out, err
}

func (c *GitHubClient) fetchJobLogTailWithTrunc(ctx context.Context, path string, maxBytes int) (string, bool, error) {
	if ctx == nil {
		ctx = context.Background()
	}

	fullURL := c.apiBaseURL + path
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return "", false, fmt.Errorf("create log request: %w", err)
	}
	c.applyHeaders(req, false)

	// Shared pooled transport with redirect policy that strips GitHub auth + Accept headers
	// when redirecting to external pre-signed log storage hosts (e.g. Azure Blob Storage).
	logClient := newHardenedHTTPClient(githubHTTPTimeout, c.inst.InsecureSkipVerify, true)

	resp, err := logClient.Do(req)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", false, githubReadAPIError(resp)
	}

	rawTail, truncated, err := githubReadTailWithTrunc(resp.Body, maxBytes)
	if err != nil {
		return "", false, fmt.Errorf("read job log: %w", err)
	}
	trimmed := githubTailUTF8(rawTail, maxBytes)
	return trimmed, truncated || len(trimmed) < len(rawTail), nil
}

func (c *GitHubClient) applyHeaders(req *http.Request, hasBody bool) {
	req.Header.Set("Accept", githubAcceptHeader)
	req.Header.Set("X-GitHub-Api-Version", githubAPIVersion)
	req.Header.Set("User-Agent", githubUserAgent)
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if hasBody {
		req.Header.Set("Content-Type", "application/json")
	}
}

func githubReadAPIError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, githubMaxErrorBodyBytes))
	msg := ""
	var ghErr struct {
		Message string `json:"message"`
		Errors  []struct {
			Resource string `json:"resource"`
			Field    string `json:"field"`
			Code     string `json:"code"`
			Message  string `json:"message"`
		} `json:"errors"`
	}
	if json.Unmarshal(body, &ghErr) == nil && ghErr.Message != "" {
		msg = ghErr.Message
		var details []string
		for _, item := range ghErr.Errors {
			if item.Message != "" {
				details = append(details, item.Message)
			} else if item.Field != "" && item.Code != "" {
				details = append(details, fmt.Sprintf("%s %s", item.Field, item.Code))
			}
		}
		if len(details) > 0 {
			msg = fmt.Sprintf("%s (%s)", msg, strings.Join(details, "; "))
		}
	} else {
		trimmed := strings.TrimSpace(string(body))
		if trimmed != "" {
			if len(trimmed) > 300 {
				trimmed = gitops.TruncateUTF8(trimmed, 300)
			}
			msg = trimmed
		} else {
			msg = http.StatusText(resp.StatusCode)
		}
	}
	return &githubAPIError{
		StatusCode: resp.StatusCode,
		Message:    msg,
	}
}

// --- Auth token resolution ---

type ghCLITokenCacheEntry struct {
	token     string
	expiresAt time.Time
}

var (
	ghCLITokenCacheMu sync.Mutex
	ghCLITokenCache   = make(map[string]ghCLITokenCacheEntry)
	ghCLITokenFetcher = fetchGHCLITokenExec
)

func githubExtractHost(inst InstanceConfig) string {
	raw := strings.TrimSpace(inst.BaseURL)
	if raw == "" {
		raw = strings.TrimSpace(inst.APIBaseURL)
	}
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + strings.TrimLeft(raw, "/")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(u.Hostname()))
}

func githubIsDotComHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "", "github.com", "www.github.com", "api.github.com":
		return true
	default:
		return false
	}
}

func githubIsLoopbackHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "localhost", "127.0.0.1", "::1":
		return true
	default:
		return false
	}
}

func githubResolveToken(inst InstanceConfig, host string) (token string, authSource string) {
	// 1. Explicit instance PAT
	if tok := strings.TrimSpace(inst.Token); tok != "" {
		return tok, "pat"
	}

	isDotCom := githubIsDotComHost(host)

	// 2. Environment variables (only for github.com or empty host)
	if isDotCom {
		if tok := strings.TrimSpace(os.Getenv("GH_TOKEN")); tok != "" {
			return tok, "env"
		}
		if tok := strings.TrimSpace(os.Getenv("GITHUB_TOKEN")); tok != "" {
			return tok, "env"
		}
	}

	// 3. Fallback `gh auth token` CLI (2s timeout, cached for 60s, only for github.com or matching --hostname <host>)
	if !githubIsLoopbackHost(host) {
		targetHost := "github.com"
		if !isDotCom && host != "" {
			targetHost = host
		}
		if tok := githubTokenFromGHCLI(targetHost); tok != "" {
			return tok, "gh-cli"
		}
	}

	// 4. Anonymous
	return "", "anonymous"
}

func githubTokenFromGHCLI(hostname string) string {
	cacheKey := strings.ToLower(strings.TrimSpace(hostname))
	now := time.Now()

	ghCLITokenCacheMu.Lock()
	if entry, ok := ghCLITokenCache[cacheKey]; ok && now.Before(entry.expiresAt) {
		tok := entry.token
		ghCLITokenCacheMu.Unlock()
		return tok
	}
	fetcher := ghCLITokenFetcher
	ghCLITokenCacheMu.Unlock()

	tok := fetcher(hostname)

	ghCLITokenCacheMu.Lock()
	ghCLITokenCache[cacheKey] = ghCLITokenCacheEntry{
		token:     tok,
		expiresAt: time.Now().Add(githubCLITokenCacheTTL),
	}
	ghCLITokenCacheMu.Unlock()
	return tok
}

func fetchGHCLITokenExec(hostname string) string {
	if _, err := exec.LookPath("gh"); err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), githubCLITimeout)
	defer cancel()

	args := []string{"auth", "token"}
	if hostname != "" {
		args = append(args, "--hostname", hostname)
	}
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Stdin = bytes.NewReader(nil)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// --- Path validation & utility helpers ---

// githubParseOwnerRepo validates a GitHub "owner/repo" full path, rejecting empty segments and path traversal.
func githubParseOwnerRepo(fullPath string) (owner, repo string, err error) {
	trimmed := strings.TrimSpace(fullPath)
	if trimmed == "" {
		return "", "", errors.New("repository fullPath is empty")
	}
	if strings.HasPrefix(trimmed, "/") || strings.HasSuffix(trimmed, "/") {
		return "", "", fmt.Errorf("invalid repository path %q", fullPath)
	}
	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid GitHub repository path %q: expected owner/repo", fullPath)
	}
	owner = parts[0]
	repo = parts[1]
	if err := githubValidatePathSegment("owner", owner); err != nil {
		return "", "", err
	}
	if err := githubValidatePathSegment("repo", repo); err != nil {
		return "", "", err
	}
	return owner, repo, nil
}

func githubValidatePathSegment(field, seg string) error {
	if seg == "" {
		return fmt.Errorf("invalid repository %s: empty segment", field)
	}
	if seg == "." || seg == ".." || strings.Contains(seg, "..") {
		return fmt.Errorf("invalid repository %s %q: path traversal not allowed", field, seg)
	}
	for _, r := range seg {
		if r < 0x20 || r == 0x7f || unicode.IsSpace(r) {
			return fmt.Errorf("invalid repository %s %q: contains whitespace or control characters", field, seg)
		}
		switch r {
		case '/', '\\', '?', '#', '%':
			return fmt.Errorf("invalid repository %s %q: contains illegal character %q", field, seg, r)
		}
	}
	return nil
}

func githubValidatePipelineID(pipelineID string) (string, error) {
	id := strings.TrimSpace(pipelineID)
	if id == "" {
		return "", errors.New("pipeline ID is empty")
	}
	for _, r := range id {
		if r < '0' || r > '9' {
			return "", fmt.Errorf("invalid GitHub workflow run ID %q", pipelineID)
		}
	}
	return id, nil
}

func githubClampLimit(limit int) int {
	if limit <= 0 {
		return githubDefaultLimit
	}
	if limit > githubMaxLimit {
		return githubMaxLimit
	}
	return limit
}

func githubNormalizeIssueState(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "", "open", "opened":
		return "open"
	case "closed":
		return "closed"
	case "all":
		return "all"
	default:
		return "open"
	}
}

func githubNormalizePRQueryState(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "", "open", "opened":
		return "open"
	case "closed", "merged":
		return "closed"
	case "all":
		return "all"
	default:
		return "open"
	}
}

func githubNormalizePipelineStatus(status, conclusion string) string {
	s := strings.ToLower(strings.TrimSpace(status))
	c := strings.ToLower(strings.TrimSpace(conclusion))

	switch s {
	case "in_progress", "running":
		return "running"
	case "queued", "waiting", "requested", "pending":
		return "pending"
	}

	if c != "" {
		switch c {
		case "success":
			return "success"
		case "failure", "failed", "timed_out", "startup_failure", "action_required":
			return "failed"
		case "cancelled", "canceled", "stale":
			return "canceled"
		case "skipped", "neutral":
			return "skipped"
		}
	}

	switch s {
	case "success":
		return "success"
	case "failed", "failure":
		return "failed"
	case "canceled", "cancelled":
		return "canceled"
	case "skipped":
		return "skipped"
	case "completed":
		return "success"
	default:
		return "pending"
	}
}

func githubHasPullRequest(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null"))
}

func githubHasNextPage(linkHeader string) bool {
	for _, part := range strings.Split(linkHeader, ",") {
		if strings.Contains(strings.ToLower(part), `rel="next"`) {
			return true
		}
	}
	return false
}

func normalizeReviewEvent(raw string) (string, error) {
	switch strings.ToUpper(strings.TrimSpace(raw)) {
	case "APPROVE", "APPROVED":
		return "APPROVE", nil
	case "REQUEST_CHANGES", "CHANGES_REQUESTED":
		return "REQUEST_CHANGES", nil
	case "", "COMMENT", "COMMENTED":
		return "COMMENT", nil
	default:
		return "", fmt.Errorf("unsupported review event %q (expected APPROVE, REQUEST_CHANGES, or COMMENT)", raw)
	}
}

func reviewEventToState(event string) string {
	switch strings.ToUpper(strings.TrimSpace(event)) {
	case "APPROVE":
		return "APPROVED"
	case "REQUEST_CHANGES":
		return "CHANGES_REQUESTED"
	default:
		return "COMMENTED"
	}
}

// computePerJobLogBudget divides totalBudget fairly across jobCount failed jobs,
// capped at maxPerJob bytes per job while reserving header headroom so no earlier job
// is dropped when combining logs.
func computePerJobLogBudget(jobCount, maxPerJob, totalBudget int) int {
	if jobCount <= 1 {
		return totalBudget
	}
	const headerOverhead = 80
	budget := maxPerJob
	if jobCount*(budget+headerOverhead) > totalBudget {
		budget = (totalBudget / jobCount) - headerOverhead
	}
	if budget < 512 {
		budget = 512
	}
	return budget
}

func githubReadTail(r io.Reader, maxBytes int) ([]byte, error) {
	data, _, err := githubReadTailWithTrunc(r, maxBytes)
	return data, err
}

func githubReadTailWithTrunc(r io.Reader, maxBytes int) ([]byte, bool, error) {
	if maxBytes <= 0 {
		return nil, false, nil
	}
	capSize := maxBytes + 4
	ring := make([]byte, capSize)
	buf := make([]byte, 8192)
	var pos int
	var wrapped bool
	var totalRead int64

	for {
		n, err := r.Read(buf)
		if n > 0 {
			totalRead += int64(n)
			chunk := buf[:n]
			if len(chunk) >= capSize {
				copy(ring, chunk[len(chunk)-capSize:])
				pos = 0
				wrapped = true
			} else {
				first := capSize - pos
				if len(chunk) <= first {
					copy(ring[pos:], chunk)
					pos += len(chunk)
					if pos == capSize {
						pos = 0
						wrapped = true
					}
				} else {
					copy(ring[pos:], chunk[:first])
					rem := len(chunk) - first
					copy(ring[0:], chunk[first:])
					pos = rem
					wrapped = true
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, false, err
		}
	}

	truncated := totalRead > int64(maxBytes)
	if !wrapped {
		return ring[:pos], truncated, nil
	}
	out := make([]byte, capSize)
	copy(out, ring[pos:])
	copy(out[capSize-pos:], ring[:pos])
	return out, truncated, nil
}

func githubTailUTF8(data []byte, maxBytes int) string {
	return gitops.TruncateUTF8Tail(string(data), maxBytes)
}
