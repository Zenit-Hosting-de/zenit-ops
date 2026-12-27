package gitforge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	githubAPIVersion              = "2022-11-28"
	githubUserAgent               = "zenit-ops"
	githubAcceptHeader            = "application/vnd.github+json"
	githubDefaultLimit            = 30
	githubMaxLimit                = 100
	githubMaxFilterPages          = 3
	githubHTTPTimeout             = 15 * time.Second
	githubCLITimeout              = 2 * time.Second
	githubCLITokenCacheTTL        = 60 * time.Second
	githubMaxFailedLogBytes       = 16 * 1024
	githubMaxFailedLogPerJobBytes = 6 * 1024
	githubMaxFailedLogTotalBytes  = 24 * 1024
	githubMaxSingleJobLogBytes    = 64 * 1024
	githubMaxPatchBytes           = 64 * 1024
	githubMaxJSONBodyBytes        = 10 * 1024 * 1024
	githubMaxErrorBodyBytes       = 64 * 1024
)

var _ Client = (*GitHubClient)(nil)
var _ ReviewClient = (*GitHubClient)(nil)

// GitHubClient implements Client for GitHub.com and GitHub Enterprise Server instances.
type GitHubClient struct {
	inst       InstanceConfig
	apiBaseURL string
	host       string
	token      string
	authSource string
	httpClient *http.Client
}

// NewGitHubClient constructs a GitHubClient for the given instance configuration.
func NewGitHubClient(inst InstanceConfig) *GitHubClient {
	inst.Provider = ProviderGitHub
	host := githubExtractHost(inst)

	if strings.TrimSpace(inst.BaseURL) != "" {
		inst.BaseURL = NormalizeBaseURL(ProviderGitHub, inst.BaseURL)
	} else if strings.TrimSpace(inst.APIBaseURL) == "" {
		inst.BaseURL = "https://github.com"
	}

	apiBase := strings.TrimRight(ResolveAPIBaseURL(inst), "/")
	if apiBase == "" {
		apiBase = "https://api.github.com"
	}
	inst.APIBaseURL = apiBase

	token, authSource := githubResolveToken(inst, host)
	httpClient := newHardenedHTTPClient(githubHTTPTimeout, inst.InsecureSkipVerify, false)

	return &GitHubClient{
		inst:       inst,
		apiBaseURL: apiBase,
		host:       host,
		token:      token,
		authSource: authSource,
		httpClient: httpClient,
	}
}

// Provider returns ProviderGitHub.
func (c *GitHubClient) Provider() ProviderType {
	return ProviderGitHub
}

// Instance returns a masked copy of the InstanceConfig without exposing the raw token.
func (c *GitHubClient) Instance() InstanceConfig {
	masked := c.inst
	rawToken := strings.TrimSpace(masked.Token)
	masked.Token = ""
	masked.HasToken = masked.HasToken || rawToken != ""
	if masked.TokenHint == "" && rawToken != "" {
		masked.TokenHint = MaskToken(rawToken)
	}
	masked.Provider = ProviderGitHub
	masked.APIBaseURL = c.apiBaseURL
	return masked
}

// TestConnection tests connectivity and authentication against GET /user.
func (c *GitHubClient) TestConnection(ctx context.Context) ConnectionTestResult {
	baseURL := c.inst.BaseURL
	if baseURL == "" {
		baseURL = c.apiBaseURL
	}
	res := ConnectionTestResult{
		InstanceID: c.inst.ID,
		Provider:   ProviderGitHub,
		BaseURL:    baseURL,
		AuthSource: c.authSource,
	}

	start := time.Now()
	var user struct {
		Login string `json:"login"`
		Name  string `json:"name"`
	}
	headers, err := c.doJSONWithHeaders(ctx, http.MethodGet, "/user", nil, &user)
	res.LatencyMs = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = err.Error()
		return res
	}

	res.OK = true
	res.Username = user.Login
	res.DisplayName = user.Name
	if ver := strings.TrimSpace(headers.Get("X-GitHub-Enterprise-Version")); ver != "" {
		res.Version = ver
	}
	return res
}

// ListRepos lists repositories for the authenticated user or searches repositories when search is non-empty.
func (c *GitHubClient) ListRepos(ctx context.Context, search string, limit int) ([]RemoteRepo, error) {
	perPage := githubClampLimit(limit)
	q := strings.TrimSpace(search)

	var rawRepos []ghRepo
	if q != "" {
		params := url.Values{}
		params.Set("q", q)
		params.Set("per_page", strconv.Itoa(perPage))
		var resp struct {
			Items []ghRepo `json:"items"`
		}
		if err := c.doJSON(ctx, http.MethodGet, "/search/repositories?"+params.Encode(), nil, &resp); err != nil {
			return nil, err
		}
		rawRepos = resp.Items
	} else {
		params := url.Values{}
		params.Set("sort", "updated")
		params.Set("per_page", strconv.Itoa(perPage))
		if err := c.doJSON(ctx, http.MethodGet, "/user/repos?"+params.Encode(), nil, &rawRepos); err != nil {
			return nil, err
		}
	}

	out := make([]RemoteRepo, 0, len(rawRepos))
	for _, r := range rawRepos {
		out = append(out, RemoteRepo{
			ID:            strconv.FormatInt(r.ID, 10),
			Provider:      ProviderGitHub,
			InstanceID:    c.inst.ID,
			Name:          r.Name,
			FullPath:      r.FullName,
			Description:   r.Description,
			Private:       r.Private,
			DefaultBranch: r.DefaultBranch,
			WebURL:        r.HTMLURL,
			CloneURL:      r.CloneURL,
			SSHURL:        r.SSHURL,
			Stars:         r.StargazersCount,
			OpenIssues:    r.OpenIssuesCount,
			UpdatedAt:     r.UpdatedAt,
		})
	}
	return out, nil
}

// ListBranches lists branches of a GitHub repository.
func (c *GitHubClient) ListBranches(ctx context.Context, fullPath string, limit int) ([]BranchInfo, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return nil, err
	}
	perPage := githubClampLimit(limit)

	var rawBranches []ghBranch
	endpoint := fmt.Sprintf("/repos/%s/%s/branches?per_page=%d", url.PathEscape(owner), url.PathEscape(repo), perPage)
	if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &rawBranches); err != nil {
		return nil, err
	}

	out := make([]BranchInfo, 0, len(rawBranches))
	for _, b := range rawBranches {
		out = append(out, BranchInfo{
			Name:      b.Name,
			Protected: b.Protected,
			CommitSHA: b.Commit.SHA,
		})
	}
	return out, nil
}

// ListIssues lists repository issues, filtering out pull requests returned by GitHub's issues endpoint.
// It fetches up to 3 pages so PR-heavy repositories still return up to limit real issues.
func (c *GitHubClient) ListIssues(ctx context.Context, fullPath, state string, limit int) ([]Issue, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return nil, err
	}
	want := githubClampLimit(limit)
	perPage := githubClampLimit(max(want*2, 50))
	ghState := githubNormalizeIssueState(state)

	out := make([]Issue, 0, want)
	seen := make(map[int]struct{}, want)

	for page := 1; page <= githubMaxFilterPages && len(out) < want; page++ {
		params := url.Values{}
		params.Set("state", ghState)
		params.Set("per_page", strconv.Itoa(perPage))
		if page > 1 {
			params.Set("page", strconv.Itoa(page))
		}

		var rawIssues []ghIssue
		endpoint := fmt.Sprintf("/repos/%s/%s/issues?%s", url.PathEscape(owner), url.PathEscape(repo), params.Encode())
		headers, err := c.doJSONWithHeaders(ctx, http.MethodGet, endpoint, nil, &rawIssues)
		if err != nil {
			if page == 1 {
				return nil, err
			}
			break
		}
		if len(rawIssues) == 0 {
			break
		}

		for _, it := range rawIssues {
			if githubHasPullRequest(it.PullRequest) {
				continue
			}
			if _, dup := seen[it.Number]; dup {
				continue
			}
			seen[it.Number] = struct{}{}
			out = append(out, githubMapIssue(it))
			if len(out) >= want {
				break
			}
		}

		linkHeader := headers.Get("Link")
		if linkHeader != "" {
			if !githubHasNextPage(linkHeader) {
				break
			}
		} else if len(rawIssues) < perPage {
			break
		}
	}
	return out, nil
}

// CreateIssue creates a new issue in the specified repository.
func (c *GitHubClient) CreateIssue(ctx context.Context, fullPath string, req CreateIssueRequest) (Issue, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return Issue{}, err
	}
	if strings.TrimSpace(req.Title) == "" {
		return Issue{}, errors.New("issue title is required")
	}

	payload := struct {
		Title     string   `json:"title"`
		Body      string   `json:"body,omitempty"`
		Labels    []string `json:"labels,omitempty"`
		Assignees []string `json:"assignees,omitempty"`
	}{
		Title:     req.Title,
		Body:      req.Body,
		Labels:    req.Labels,
		Assignees: req.Assignees,
	}

	var created ghIssue
	endpoint := fmt.Sprintf("/repos/%s/%s/issues", url.PathEscape(owner), url.PathEscape(repo))
	if err := c.doJSON(ctx, http.MethodPost, endpoint, payload, &created); err != nil {
		return Issue{}, err
	}
	return githubMapIssue(created), nil
}

// UpdateIssueState updates an issue's state ("open" or "closed") on GitHub.
func (c *GitHubClient) UpdateIssueState(ctx context.Context, fullPath string, number int, state string) (Issue, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return Issue{}, err
	}
	if number <= 0 {
		return Issue{}, errors.New("issue number must be positive")
	}
	var targetState string
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "open", "opened", "reopen":
		targetState = "open"
	case "closed", "close":
		targetState = "closed"
	default:
		return Issue{}, fmt.Errorf("unsupported issue state %q (expected open or closed)", state)
	}

	payload := struct {
		State string `json:"state"`
	}{
		State: targetState,
	}

	var updated ghIssue
	endpoint := fmt.Sprintf("/repos/%s/%s/issues/%d", url.PathEscape(owner), url.PathEscape(repo), number)
	if err := c.doJSON(ctx, http.MethodPatch, endpoint, payload, &updated); err != nil {
		return Issue{}, err
	}
	return githubMapIssue(updated), nil
}

// CommentIssue adds a comment to an issue (or pull request) by number.
func (c *GitHubClient) CommentIssue(ctx context.Context, fullPath string, number int, body string) error {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return err
	}
	if number <= 0 {
		return errors.New("issue number must be positive")
	}
	if strings.TrimSpace(body) == "" {
		return errors.New("comment body is required")
	}

	payload := struct {
		Body string `json:"body"`
	}{
		Body: body,
	}
	endpoint := fmt.Sprintf("/repos/%s/%s/issues/%d/comments", url.PathEscape(owner), url.PathEscape(repo), number)
	return c.doJSON(ctx, http.MethodPost, endpoint, payload, nil)
}
