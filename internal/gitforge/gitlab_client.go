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
	"strconv"
	"strings"
	"time"
)

const (
	gitlabDefaultLimit            = 30
	gitlabMaxPerPage              = 100
	gitlabMaxLogBytes             = 16 * 1024
	gitlabMaxFailedLogPerJobBytes = 6 * 1024
	gitlabMaxFailedLogTotalBytes  = 24 * 1024
	gitlabMaxSingleJobLogBytes    = 64 * 1024
	gitlabMaxPatchBytes           = 64 * 1024
	gitlabMaxPipelineJobs         = 3
	gitlabHTTPTimeout             = 30 * time.Second
	gitlabMaxJSONBodyBytes        = 10 * 1024 * 1024
	gitlabMaxLogStreamBytes       = 50 * 1024 * 1024
	gitlabMaxErrBodyBytes         = 4096
)

var _ Client = (*GitLabClient)(nil)
var _ ReviewClient = (*GitLabClient)(nil)

// GitLabClient implements Client against gitlab.com and any self-hosted GitLab instance via REST API v4.
type GitLabClient struct {
	inst       InstanceConfig
	apiBaseURL string
	httpClient *http.Client
}

// NewGitLabClient constructs a GitLabClient for gitlab.com or a custom self-hosted GitLab instance.
func NewGitLabClient(inst InstanceConfig) *GitLabClient {
	cfg := inst
	if cfg.Provider == "" {
		cfg.Provider = ProviderGitLab
	}
	cfg.BaseURL = NormalizeBaseURL(ProviderGitLab, cfg.BaseURL)
	apiBase := strings.TrimRight(strings.TrimSpace(ResolveAPIBaseURL(cfg)), "/")

	return &GitLabClient{
		inst:       cfg,
		apiBaseURL: apiBase,
		httpClient: newHardenedHTTPClient(gitlabHTTPTimeout, cfg.InsecureSkipVerify, false),
	}
}

// Provider returns ProviderGitLab.
func (c *GitLabClient) Provider() ProviderType {
	return ProviderGitLab
}

// Instance returns a sanitized copy of the InstanceConfig without exposing the raw token.
func (c *GitLabClient) Instance() InstanceConfig {
	masked := c.inst
	if masked.Provider == "" {
		masked.Provider = ProviderGitLab
	}
	if masked.APIBaseURL == "" {
		masked.APIBaseURL = c.apiBaseURL
	}
	if strings.TrimSpace(masked.Token) != "" {
		masked.HasToken = true
		if masked.TokenHint == "" {
			masked.TokenHint = MaskToken(masked.Token)
		}
	}
	masked.Token = ""
	return masked
}

// resolveToken resolves the auth token and source according to priority:
// 1. inst.Token -> "pat"
// 2. GITLAB_TOKEN / GL_TOKEN (only when host is gitlab.com or empty) -> "env"
// 3. anonymous -> "anonymous"
func (c *GitLabClient) resolveToken() (token string, authSource string) {
	if tok := strings.TrimSpace(c.inst.Token); tok != "" {
		return tok, "pat"
	}
	if isGitLabComOrEmpty(c.inst.BaseURL) {
		if tok := strings.TrimSpace(os.Getenv("GITLAB_TOKEN")); tok != "" {
			return tok, "env"
		}
		if tok := strings.TrimSpace(os.Getenv("GL_TOKEN")); tok != "" {
			return tok, "env"
		}
	}
	return "", "anonymous"
}

func isGitLabComOrEmpty(baseURL string) bool {
	trimmed := strings.TrimSpace(baseURL)
	if trimmed == "" {
		return true
	}
	if !strings.Contains(trimmed, "://") {
		trimmed = "https://" + trimmed
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "" || host == "gitlab.com"
}

func encodeGitLabProjectPath(fullPath string) (string, error) {
	cleaned := strings.Trim(strings.TrimSpace(fullPath), "/")
	cleaned = strings.TrimSuffix(cleaned, ".git")
	if cleaned == "" {
		return "", errors.New("gitlab: repository fullPath is required")
	}
	return url.PathEscape(cleaned), nil
}

func normalizeGitLabLimit(limit, fallback int) int {
	if limit <= 0 {
		limit = fallback
	}
	if limit > gitlabMaxPerPage {
		limit = gitlabMaxPerPage
	}
	return limit
}

// doJSON sends a JSON HTTP request to the GitLab API v4.
// apiPath must start with "/" and already have any project paths escaped with url.PathEscape
// so that %2F is preserved in the request URL RawPath.
func (c *GitLabClient) doJSON(ctx context.Context, method, apiPath string, query url.Values, reqBody any, out any) error {
	rawURL := c.apiBaseURL + apiPath
	if len(query) > 0 {
		rawURL += "?" + query.Encode()
	}

	var bodyReader io.Reader
	if reqBody != nil {
		data, err := json.Marshal(reqBody)
		if err != nil {
			return fmt.Errorf("gitlab: marshal request body: %w", err)
		}
		bodyReader = bytes.NewReader(data)
	}

	req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
	if err != nil {
		return fmt.Errorf("gitlab: create request: %w", err)
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "zenit-ops/gitforge")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if tok, _ := c.resolveToken(); tok != "" {
		req.Header.Set("PRIVATE-TOKEN", tok)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("gitlab: %s %s: %w", method, apiPath, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return parseGitLabAPIError(method, apiPath, resp)
	}

	if out == nil || resp.StatusCode == http.StatusNoContent {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil
	}

	limited := io.LimitReader(resp.Body, gitlabMaxJSONBodyBytes)
	if err := json.NewDecoder(limited).Decode(out); err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return fmt.Errorf("gitlab: decode response for %s %s: %w", method, apiPath, err)
	}
	return nil
}

func (c *GitLabClient) doTextTail(ctx context.Context, method, apiPath string, maxBytes int) (string, error) {
	out, _, err := c.doTextTailWithTrunc(ctx, method, apiPath, maxBytes)
	return out, err
}

func (c *GitLabClient) doTextTailWithTrunc(ctx context.Context, method, apiPath string, maxBytes int) (string, bool, error) {
	rawURL := c.apiBaseURL + apiPath

	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return "", false, fmt.Errorf("gitlab: create request: %w", err)
	}
	req.Header.Set("Accept", "text/plain, */*")
	req.Header.Set("User-Agent", "zenit-ops/gitforge")
	if tok, _ := c.resolveToken(); tok != "" {
		req.Header.Set("PRIVATE-TOKEN", tok)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("gitlab: %s %s: %w", method, apiPath, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", false, parseGitLabAPIError(method, apiPath, resp)
	}

	return glReadTailUTF8WithTrunc(io.LimitReader(resp.Body, gitlabMaxLogStreamBytes), maxBytes)
}

type gitlabAPIError struct {
	Method     string
	APIPath    string
	StatusCode int
	Message    string
}

func (e *gitlabAPIError) Error() string {
	return fmt.Sprintf("gitlab api %s %s failed (%d): %s", e.Method, e.APIPath, e.StatusCode, e.Message)
}

func parseGitLabAPIError(method, apiPath string, resp *http.Response) error {
	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, gitlabMaxErrBodyBytes))
	bodyText := strings.TrimSpace(string(bodyBytes))

	var msg string
	if len(bodyBytes) > 0 {
		var parsed struct {
			Message          any    `json:"message"`
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
		}
		if err := json.Unmarshal(bodyBytes, &parsed); err == nil {
			switch v := parsed.Message.(type) {
			case string:
				msg = strings.TrimSpace(v)
			case nil:
			default:
				if encoded, mErr := json.Marshal(v); mErr == nil {
					msg = string(encoded)
				}
			}
			if msg == "" {
				msg = glFirstNonEmpty(strings.TrimSpace(parsed.ErrorDescription), strings.TrimSpace(parsed.Error))
			}
		}
	}
	if msg == "" {
		msg = glFirstNonEmpty(bodyText, resp.Status)
	}
	return &gitlabAPIError{
		Method:     method,
		APIPath:    apiPath,
		StatusCode: resp.StatusCode,
		Message:    msg,
	}
}

// TestConnection tests connectivity and authentication against the GitLab instance.
func (c *GitLabClient) TestConnection(ctx context.Context) ConnectionTestResult {
	start := time.Now()
	_, authSource := c.resolveToken()
	res := ConnectionTestResult{
		InstanceID: c.inst.ID,
		Provider:   ProviderGitLab,
		BaseURL:    c.inst.BaseURL,
		AuthSource: authSource,
	}

	var user struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
		Name     string `json:"name"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/user", nil, nil, &user); err != nil {
		res.Error = err.Error()
		res.LatencyMs = time.Since(start).Milliseconds()
		return res
	}

	res.OK = true
	res.Username = user.Username
	res.DisplayName = user.Name

	// Best-effort version probe.
	var ver struct {
		Version string `json:"version"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/version", nil, nil, &ver); err == nil && strings.TrimSpace(ver.Version) != "" {
		res.Version = strings.TrimSpace(ver.Version)
	}

	res.LatencyMs = time.Since(start).Milliseconds()
	return res
}

type glProject struct {
	ID                int64  `json:"id"`
	Name              string `json:"name"`
	PathWithNamespace string `json:"path_with_namespace"`
	Description       string `json:"description"`
	Visibility        string `json:"visibility"`
	DefaultBranch     string `json:"default_branch"`
	WebURL            string `json:"web_url"`
	HTTPURLToRepo     string `json:"http_url_to_repo"`
	SSHURLToRepo      string `json:"ssh_url_to_repo"`
	StarCount         int    `json:"star_count"`
	OpenIssuesCount   int    `json:"open_issues_count"`
	UpdatedAt         string `json:"updated_at"`
	LastActivityAt    string `json:"last_activity_at"`
}

// ListRepos lists accessible GitLab projects.
// When search is empty and authenticated, membership=true scopes results to the user's projects;
// when search is provided, membership is omitted so all accessible projects matching the query are searchable.
func (c *GitLabClient) ListRepos(ctx context.Context, search string, limit int) ([]RemoteRepo, error) {
	limit = normalizeGitLabLimit(limit, gitlabDefaultLimit)
	q := url.Values{}
	q.Set("order_by", "updated_at")
	q.Set("per_page", strconv.Itoa(limit))
	if s := strings.TrimSpace(search); s != "" {
		q.Set("search", s)
	} else if tok, _ := c.resolveToken(); tok != "" {
		q.Set("membership", "true")
	}

	var projects []glProject
	if err := c.doJSON(ctx, http.MethodGet, "/projects", q, nil, &projects); err != nil {
		return nil, err
	}

	repos := make([]RemoteRepo, 0, len(projects))
	for _, p := range projects {
		repos = append(repos, RemoteRepo{
			ID:            strconv.FormatInt(p.ID, 10),
			Provider:      ProviderGitLab,
			InstanceID:    c.inst.ID,
			Name:          p.Name,
			FullPath:      p.PathWithNamespace,
			Description:   p.Description,
			Private:       p.Visibility != "" && p.Visibility != "public",
			DefaultBranch: p.DefaultBranch,
			WebURL:        p.WebURL,
			CloneURL:      p.HTTPURLToRepo,
			SSHURL:        p.SSHURLToRepo,
			Stars:         p.StarCount,
			OpenIssues:    p.OpenIssuesCount,
			UpdatedAt:     glFirstNonEmpty(p.UpdatedAt, p.LastActivityAt),
		})
	}
	return repos, nil
}

// ListBranches lists repository branches for a GitLab project.
func (c *GitLabClient) ListBranches(ctx context.Context, fullPath string, limit int) ([]BranchInfo, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return nil, err
	}
	limit = normalizeGitLabLimit(limit, 50)
	q := url.Values{}
	q.Set("per_page", strconv.Itoa(limit))

	var glBranches []struct {
		Name      string `json:"name"`
		Protected bool   `json:"protected"`
		Default   bool   `json:"default"`
		Commit    struct {
			ID string `json:"id"`
		} `json:"commit"`
	}
	if err := c.doJSON(ctx, http.MethodGet, "/projects/"+encoded+"/repository/branches", q, nil, &glBranches); err != nil {
		return nil, err
	}

	branches := make([]BranchInfo, 0, len(glBranches))
	for _, b := range glBranches {
		branches = append(branches, BranchInfo{
			Name:      b.Name,
			Protected: b.Protected,
			Default:   b.Default,
			CommitSHA: b.Commit.ID,
		})
	}
	return branches, nil
}

type glUserRef struct {
	Username string `json:"username"`
}

type glIssue struct {
	IID         int         `json:"iid"`
	Title       string      `json:"title"`
	Description string      `json:"description"`
	State       string      `json:"state"`
	Author      glUserRef   `json:"author"`
	Labels      []string    `json:"labels"`
	Assignees   []glUserRef `json:"assignees"`
	WebURL      string      `json:"web_url"`
	CreatedAt   string      `json:"created_at"`
	UpdatedAt   string      `json:"updated_at"`
}

func glToIssue(it glIssue) Issue {
	state := strings.ToLower(strings.TrimSpace(it.State))
	if state == "opened" {
		state = "open"
	}
	labels := it.Labels
	if labels == nil {
		labels = []string{}
	}
	var assignees []string
	for _, a := range it.Assignees {
		if a.Username != "" {
			assignees = append(assignees, a.Username)
		}
	}
	return Issue{
		Number:    it.IID,
		Title:     it.Title,
		Body:      it.Description,
		State:     state,
		Author:    it.Author.Username,
		Labels:    labels,
		Assignees: assignees,
		URL:       it.WebURL,
		Provider:  ProviderGitLab,
		CreatedAt: it.CreatedAt,
		UpdatedAt: it.UpdatedAt,
	}
}

func mapGitLabIssueState(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "", "open", "opened":
		return "opened"
	case "closed":
		return "closed"
	case "all":
		return "all"
	default:
		return strings.ToLower(strings.TrimSpace(state))
	}
}

// ListIssues lists issues for a GitLab project.
func (c *GitLabClient) ListIssues(ctx context.Context, fullPath, state string, limit int) ([]Issue, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return nil, err
	}
	limit = normalizeGitLabLimit(limit, gitlabDefaultLimit)
	q := url.Values{}
	q.Set("state", mapGitLabIssueState(state))
	q.Set("per_page", strconv.Itoa(limit))

	var items []glIssue
	if err := c.doJSON(ctx, http.MethodGet, "/projects/"+encoded+"/issues", q, nil, &items); err != nil {
		return nil, err
	}

	out := make([]Issue, 0, len(items))
	for _, it := range items {
		out = append(out, glToIssue(it))
	}
	return out, nil
}

// CreateIssue creates a new issue in a GitLab project.
func (c *GitLabClient) CreateIssue(ctx context.Context, fullPath string, req CreateIssueRequest) (Issue, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return Issue{}, err
	}
	if strings.TrimSpace(req.Title) == "" {
		return Issue{}, errors.New("gitlab: issue title is required")
	}

	payload := map[string]any{
		"title": req.Title,
	}
	if req.Body != "" {
		payload["description"] = req.Body
	}
	if len(req.Labels) > 0 {
		payload["labels"] = strings.Join(req.Labels, ",")
	}

	var created glIssue
	if err := c.doJSON(ctx, http.MethodPost, "/projects/"+encoded+"/issues", nil, payload, &created); err != nil {
		return Issue{}, err
	}
	return glToIssue(created), nil
}

// UpdateIssueState updates a GitLab issue state ("open"/"reopen" or "closed"/"close").
func (c *GitLabClient) UpdateIssueState(ctx context.Context, fullPath string, number int, state string) (Issue, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return Issue{}, err
	}
	if number <= 0 {
		return Issue{}, errors.New("gitlab: issue number must be positive")
	}
	var stateEvent string
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "open", "opened", "reopen":
		stateEvent = "reopen"
	case "closed", "close":
		stateEvent = "close"
	default:
		return Issue{}, fmt.Errorf("gitlab: unsupported issue state %q (expected open or closed)", state)
	}

	payload := map[string]string{
		"state_event": stateEvent,
	}
	var updated glIssue
	if err := c.doJSON(ctx, http.MethodPut, fmt.Sprintf("/projects/%s/issues/%d", encoded, number), nil, payload, &updated); err != nil {
		return Issue{}, err
	}
	return glToIssue(updated), nil
}

// CommentIssue adds a note/comment to an issue in a GitLab project.
func (c *GitLabClient) CommentIssue(ctx context.Context, fullPath string, number int, body string) error {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return err
	}
	if number <= 0 {
		return errors.New("gitlab: issue number must be positive")
	}
	if strings.TrimSpace(body) == "" {
		return errors.New("gitlab: comment body is required")
	}

	payload := map[string]string{
		"body": body,
	}
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/projects/%s/issues/%d/notes", encoded, number), nil, payload, nil)
}
