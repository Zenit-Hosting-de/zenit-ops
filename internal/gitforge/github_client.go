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
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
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

// ListPullRequests lists pull requests for a repository, mapping merged_at != "" to state="merged".
// When state="merged", it fetches up to 3 pages of closed PRs until limit merged PRs are collected.
func (c *GitHubClient) ListPullRequests(ctx context.Context, fullPath, state string, limit int) ([]PullRequest, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return nil, err
	}
	want := githubClampLimit(limit)
	reqState := strings.ToLower(strings.TrimSpace(state))
	ghState := githubNormalizePRQueryState(reqState)

	maxPages := 1
	perPage := want
	if reqState == "merged" {
		maxPages = githubMaxFilterPages
		perPage = githubClampLimit(max(want*2, 50))
	}

	out := make([]PullRequest, 0, want)
	seen := make(map[int]struct{}, want)

	for page := 1; page <= maxPages && len(out) < want; page++ {
		params := url.Values{}
		params.Set("state", ghState)
		params.Set("per_page", strconv.Itoa(perPage))
		if page > 1 {
			params.Set("page", strconv.Itoa(page))
		}

		var rawPRs []ghPullRequest
		endpoint := fmt.Sprintf("/repos/%s/%s/pulls?%s", url.PathEscape(owner), url.PathEscape(repo), params.Encode())
		headers, err := c.doJSONWithHeaders(ctx, http.MethodGet, endpoint, nil, &rawPRs)
		if err != nil {
			if page == 1 {
				return nil, err
			}
			break
		}
		if len(rawPRs) == 0 {
			break
		}

		for _, pr := range rawPRs {
			mapped := githubMapPullRequest(pr)
			if reqState == "merged" && mapped.State != "merged" {
				continue
			}
			if _, dup := seen[mapped.Number]; dup {
				continue
			}
			seen[mapped.Number] = struct{}{}
			out = append(out, mapped)
			if len(out) >= want {
				break
			}
		}

		if maxPages == 1 {
			break
		}
		linkHeader := headers.Get("Link")
		if linkHeader != "" {
			if !githubHasNextPage(linkHeader) {
				break
			}
		} else if len(rawPRs) < perPage {
			break
		}
	}
	return out, nil
}

// GetPullRequest fetches detailed pull request metadata including mergeability and diff stats.
func (c *GitHubClient) GetPullRequest(ctx context.Context, fullPath string, number int) (PullRequest, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return PullRequest{}, err
	}
	if number <= 0 {
		return PullRequest{}, errors.New("pull request number must be positive")
	}

	var pr ghPullRequest
	endpoint := fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(owner), url.PathEscape(repo), number)
	if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &pr); err != nil {
		return PullRequest{}, err
	}
	return githubMapPullRequest(pr), nil
}

// ListPullRequestFiles lists changed files and bounded unified patches for a pull request.
func (c *GitHubClient) ListPullRequestFiles(ctx context.Context, fullPath string, number int) ([]PRFileDiff, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return nil, err
	}
	if number <= 0 {
		return nil, errors.New("pull request number must be positive")
	}

	out := make([]PRFileDiff, 0)
	for page := 1; page <= githubMaxFilterPages; page++ {
		params := url.Values{}
		params.Set("per_page", strconv.Itoa(githubMaxLimit))
		if page > 1 {
			params.Set("page", strconv.Itoa(page))
		}
		var rawFiles []ghPRFile
		endpoint := fmt.Sprintf("/repos/%s/%s/pulls/%d/files?%s", url.PathEscape(owner), url.PathEscape(repo), number, params.Encode())
		headers, err := c.doJSONWithHeaders(ctx, http.MethodGet, endpoint, nil, &rawFiles)
		if err != nil {
			if page == 1 {
				return nil, err
			}
			break
		}
		if len(rawFiles) == 0 {
			break
		}
		for _, f := range rawFiles {
			patch := f.Patch
			truncated := false
			if len(patch) > githubMaxPatchBytes {
				patch = gitops.TruncateUTF8(patch, githubMaxPatchBytes)
				truncated = true
			}
			binary := f.Patch == "" && f.Additions == 0 && f.Deletions == 0 && !strings.EqualFold(f.Status, "renamed")
			out = append(out, PRFileDiff{
				Path:      f.Filename,
				OldPath:   f.PreviousFilename,
				Status:    strings.ToLower(strings.TrimSpace(f.Status)),
				Additions: f.Additions,
				Deletions: f.Deletions,
				Changes:   f.Changes,
				Patch:     patch,
				Binary:    binary,
				Truncated: truncated,
			})
		}

		linkHeader := headers.Get("Link")
		if linkHeader != "" {
			if !githubHasNextPage(linkHeader) {
				break
			}
		} else if len(rawFiles) < githubMaxLimit {
			break
		}
	}
	return out, nil
}

// ListPullRequestComments fetches both general PR comments and inline review comments, sorted chronologically.
func (c *GitHubClient) ListPullRequestComments(ctx context.Context, fullPath string, number int) ([]PRComment, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return nil, err
	}
	if number <= 0 {
		return nil, errors.New("pull request number must be positive")
	}

	var issueComments []ghIssueComment
	issueEndpoint := fmt.Sprintf("/repos/%s/%s/issues/%d/comments?per_page=%d", url.PathEscape(owner), url.PathEscape(repo), number, githubMaxLimit)
	if err := c.doJSON(ctx, http.MethodGet, issueEndpoint, nil, &issueComments); err != nil {
		return nil, err
	}

	var reviewComments []ghReviewComment
	reviewEndpoint := fmt.Sprintf("/repos/%s/%s/pulls/%d/comments?per_page=%d", url.PathEscape(owner), url.PathEscape(repo), number, githubMaxLimit)
	if err := c.doJSON(ctx, http.MethodGet, reviewEndpoint, nil, &reviewComments); err != nil {
		return nil, err
	}

	out := make([]PRComment, 0, len(issueComments)+len(reviewComments))
	for _, ic := range issueComments {
		author := ""
		if ic.User != nil {
			author = ic.User.Login
		}
		out = append(out, PRComment{
			ID:        strconv.FormatInt(ic.ID, 10),
			Author:    author,
			Body:      ic.Body,
			URL:       ic.HTMLURL,
			CreatedAt: ic.CreatedAt,
			UpdatedAt: ic.UpdatedAt,
		})
	}
	for _, rc := range reviewComments {
		author := ""
		if rc.User != nil {
			author = rc.User.Login
		}
		line := rc.Line
		if line == 0 {
			line = rc.OriginalLine
		}
		out = append(out, PRComment{
			ID:        strconv.FormatInt(rc.ID, 10),
			Author:    author,
			Body:      rc.Body,
			Path:      rc.Path,
			Line:      line,
			Side:      rc.Side,
			URL:       rc.HTMLURL,
			CreatedAt: rc.CreatedAt,
			UpdatedAt: rc.UpdatedAt,
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

// SubmitPullRequestReview submits a GitHub PR review (APPROVE, REQUEST_CHANGES, or COMMENT)
// with optional inline review comments.
func (c *GitHubClient) SubmitPullRequestReview(ctx context.Context, fullPath string, number int, req SubmitReviewRequest) (PRReviewResult, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return PRReviewResult{}, err
	}
	if number <= 0 {
		return PRReviewResult{}, errors.New("pull request number must be positive")
	}

	event, err := normalizeReviewEvent(req.Event)
	if err != nil {
		return PRReviewResult{}, err
	}
	if event != "APPROVE" && strings.TrimSpace(req.Body) == "" && len(req.Comments) == 0 {
		return PRReviewResult{}, fmt.Errorf("review body or inline comments are required for %s", event)
	}

	type ghInlineReviewComment struct {
		Path string `json:"path"`
		Line int    `json:"line"`
		Side string `json:"side,omitempty"`
		Body string `json:"body"`
	}
	var comments []ghInlineReviewComment
	for _, ic := range req.Comments {
		path := strings.TrimSpace(ic.Path)
		body := strings.TrimSpace(ic.Body)
		if path == "" || ic.Line <= 0 || body == "" {
			return PRReviewResult{}, errors.New("inline review comment requires path, positive line, and body")
		}
		side := strings.ToUpper(strings.TrimSpace(ic.Side))
		if side == "" {
			side = "RIGHT"
		}
		comments = append(comments, ghInlineReviewComment{
			Path: path,
			Line: ic.Line,
			Side: side,
			Body: ic.Body,
		})
	}

	payload := struct {
		Body     string                  `json:"body,omitempty"`
		Event    string                  `json:"event"`
		Comments []ghInlineReviewComment `json:"comments,omitempty"`
	}{
		Body:     req.Body,
		Event:    event,
		Comments: comments,
	}

	var created ghReviewResponse
	endpoint := fmt.Sprintf("/repos/%s/%s/pulls/%d/reviews", url.PathEscape(owner), url.PathEscape(repo), number)
	if err := c.doJSON(ctx, http.MethodPost, endpoint, payload, &created); err != nil {
		return PRReviewResult{}, err
	}

	author := ""
	if created.User != nil {
		author = created.User.Login
	}
	state := strings.ToUpper(strings.TrimSpace(created.State))
	if state == "" {
		state = reviewEventToState(event)
	}
	return PRReviewResult{
		ID:          strconv.FormatInt(created.ID, 10),
		State:       state,
		Author:      author,
		Body:        created.Body,
		URL:         created.HTMLURL,
		Provider:    ProviderGitHub,
		SubmittedAt: created.SubmittedAt,
	}, nil
}

// CreatePullRequest opens a pull request; if TargetBranch is empty, it fetches the repository's default_branch first.
func (c *GitHubClient) CreatePullRequest(ctx context.Context, fullPath string, req CreatePRRequest) (PullRequest, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return PullRequest{}, err
	}
	if strings.TrimSpace(req.Title) == "" {
		return PullRequest{}, errors.New("pull request title is required")
	}
	if strings.TrimSpace(req.SourceBranch) == "" {
		return PullRequest{}, errors.New("source branch is required")
	}

	targetBranch := strings.TrimSpace(req.TargetBranch)
	if targetBranch == "" {
		var repoMeta struct {
			DefaultBranch string `json:"default_branch"`
		}
		repoEndpoint := fmt.Sprintf("/repos/%s/%s", url.PathEscape(owner), url.PathEscape(repo))
		if err := c.doJSON(ctx, http.MethodGet, repoEndpoint, nil, &repoMeta); err != nil {
			return PullRequest{}, fmt.Errorf("fetch default branch: %w", err)
		}
		targetBranch = strings.TrimSpace(repoMeta.DefaultBranch)
		if targetBranch == "" {
			targetBranch = "main"
		}
	}

	payload := struct {
		Title string `json:"title"`
		Body  string `json:"body,omitempty"`
		Head  string `json:"head"`
		Base  string `json:"base"`
		Draft bool   `json:"draft,omitempty"`
	}{
		Title: req.Title,
		Body:  req.Body,
		Head:  req.SourceBranch,
		Base:  targetBranch,
		Draft: req.Draft,
	}

	var created ghPullRequest
	endpoint := fmt.Sprintf("/repos/%s/%s/pulls", url.PathEscape(owner), url.PathEscape(repo))
	if err := c.doJSON(ctx, http.MethodPost, endpoint, payload, &created); err != nil {
		return PullRequest{}, err
	}
	return githubMapPullRequest(created), nil
}

// MergePullRequest merges a pull request using merge, squash, or rebase (defaulting to merge),
// and optionally deletes the source head branch on the same repository when DeleteBranch is true.
func (c *GitHubClient) MergePullRequest(ctx context.Context, fullPath string, number int, req MergePRRequest) error {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return err
	}
	if number <= 0 {
		return errors.New("pull request number must be positive")
	}

	method := strings.ToLower(strings.TrimSpace(req.Method))
	if method == "" {
		method = "merge"
	}
	switch method {
	case "merge", "squash", "rebase":
	default:
		return fmt.Errorf("unsupported merge method %q (expected merge, squash, or rebase)", req.Method)
	}

	payload := struct {
		MergeMethod   string `json:"merge_method"`
		CommitMessage string `json:"commit_message,omitempty"`
	}{
		MergeMethod:   method,
		CommitMessage: req.CommitMessage,
	}

	endpoint := fmt.Sprintf("/repos/%s/%s/pulls/%d/merge", url.PathEscape(owner), url.PathEscape(repo), number)
	if err := c.doJSON(ctx, http.MethodPut, endpoint, payload, nil); err != nil {
		return err
	}

	if req.DeleteBranch {
		var prMeta struct {
			Head struct {
				Ref  string `json:"ref"`
				Repo *struct {
					FullName string `json:"full_name"`
				} `json:"repo"`
			} `json:"head"`
		}
		prEndpoint := fmt.Sprintf("/repos/%s/%s/pulls/%d", url.PathEscape(owner), url.PathEscape(repo), number)
		if err := c.doJSON(ctx, http.MethodGet, prEndpoint, nil, &prMeta); err != nil {
			return fmt.Errorf("pull request merged, but failed to resolve head branch for deletion: %w", err)
		}
		headRef := strings.TrimSpace(prMeta.Head.Ref)
		if headRef == "" {
			return nil
		}
		// Only delete branches belonging to the target repository (never attempt to delete a fork branch on base repo).
		if prMeta.Head.Repo != nil && strings.TrimSpace(prMeta.Head.Repo.FullName) != "" &&
			!strings.EqualFold(strings.TrimSpace(prMeta.Head.Repo.FullName), owner+"/"+repo) {
			return nil
		}

		refSegments := strings.Split(headRef, "/")
		for i, seg := range refSegments {
			refSegments[i] = url.PathEscape(seg)
		}
		delEndpoint := fmt.Sprintf("/repos/%s/%s/git/refs/heads/%s", url.PathEscape(owner), url.PathEscape(repo), strings.Join(refSegments, "/"))
		if err := c.doJSON(ctx, http.MethodDelete, delEndpoint, nil, nil); err != nil {
			// If GitHub already auto-deleted the branch (422 / 404), treat as success.
			var apiErr *githubAPIError
			if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusUnprocessableEntity || apiErr.StatusCode == http.StatusNotFound) {
				return nil
			}
			return fmt.Errorf("pull request merged, but failed to delete branch %q: %w", headRef, err)
		}
	}

	return nil
}

// CommentPullRequest adds a comment to a pull request via the GitHub issues comments endpoint.
func (c *GitHubClient) CommentPullRequest(ctx context.Context, fullPath string, number int, body string) error {
	return c.CommentIssue(ctx, fullPath, number, body)
}

// ListPipelines lists GitHub Actions workflow runs for the repository.
func (c *GitHubClient) ListPipelines(ctx context.Context, fullPath string, limit int) ([]CIPipeline, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return nil, err
	}
	perPage := githubClampLimit(limit)

	var resp struct {
		WorkflowRuns []ghWorkflowRun `json:"workflow_runs"`
	}
	endpoint := fmt.Sprintf("/repos/%s/%s/actions/runs?per_page=%d", url.PathEscape(owner), url.PathEscape(repo), perPage)
	if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &resp); err != nil {
		return nil, err
	}

	out := make([]CIPipeline, 0, len(resp.WorkflowRuns))
	for _, r := range resp.WorkflowRuns {
		name := r.Name
		if name == "" {
			name = r.DisplayTitle
		}
		out = append(out, CIPipeline{
			ID:         strconv.FormatInt(r.ID, 10),
			Name:       name,
			Ref:        r.HeadBranch,
			SHA:        r.HeadSHA,
			Status:     githubNormalizePipelineStatus(r.Status, r.Conclusion),
			Conclusion: r.Conclusion,
			URL:        r.HTMLURL,
			Provider:   ProviderGitHub,
			CreatedAt:  r.CreatedAt,
			UpdatedAt:  r.UpdatedAt,
		})
	}
	return out, nil
}

// GetPipelineFailedLog fetches failed job logs for a workflow run.
// A single failed job gets up to 16KB; multiple failed jobs each get a fair capped budget
// (up to 6KB per job, 24KB total) so later jobs never truncate earlier failed jobs away.
func (c *GitHubClient) GetPipelineFailedLog(ctx context.Context, fullPath, pipelineID string) (string, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return "", err
	}
	runID, err := githubValidatePipelineID(pipelineID)
	if err != nil {
		return "", err
	}

	var jobsResp struct {
		Jobs []ghJob `json:"jobs"`
	}
	jobsEndpoint := fmt.Sprintf("/repos/%s/%s/actions/runs/%s/jobs?per_page=100", url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(runID))
	if err := c.doJSON(ctx, http.MethodGet, jobsEndpoint, nil, &jobsResp); err != nil {
		return "", err
	}

	failedJobs := make([]ghJob, 0)
	for _, j := range jobsResp.Jobs {
		if githubNormalizePipelineStatus(j.Status, j.Conclusion) == "failed" {
			failedJobs = append(failedJobs, j)
		}
	}
	if len(failedJobs) == 0 {
		return "", fmt.Errorf("no failed jobs found for pipeline %s", runID)
	}

	if len(failedJobs) == 1 {
		logEndpoint := fmt.Sprintf("/repos/%s/%s/actions/jobs/%d/logs", url.PathEscape(owner), url.PathEscape(repo), failedJobs[0].ID)
		jobLog, _, err := c.fetchJobLogTailWithTrunc(ctx, logEndpoint, githubMaxFailedLogBytes)
		if err != nil {
			return "", err
		}
		return jobLog, nil
	}

	perJobBudget := computePerJobLogBudget(len(failedJobs), githubMaxFailedLogPerJobBytes, githubMaxFailedLogTotalBytes)

	var combined strings.Builder
	var lastErr error
	fetched := 0
	for _, j := range failedJobs {
		logEndpoint := fmt.Sprintf("/repos/%s/%s/actions/jobs/%d/logs", url.PathEscape(owner), url.PathEscape(repo), j.ID)
		jobLog, _, err := c.fetchJobLogTailWithTrunc(ctx, logEndpoint, perJobBudget)
		if err != nil {
			lastErr = err
			continue
		}
		fetched++
		if combined.Len() > 0 {
			combined.WriteString("\n")
		}
		fmt.Fprintf(&combined, "=== Job: %s ===\n", j.Name)
		combined.WriteString(jobLog)
	}

	if fetched == 0 && lastErr != nil {
		return "", lastErr
	}
	return combined.String(), nil
}

// GetPipelineJobLog fetches metadata (best-effort) and the log tail for a single GitHub Actions job.
func (c *GitHubClient) GetPipelineJobLog(ctx context.Context, fullPath, jobID string) (CIJobLog, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return CIJobLog{}, err
	}
	validJobID, err := githubValidatePipelineID(jobID)
	if err != nil {
		return CIJobLog{}, err
	}

	res := CIJobLog{
		JobID:    validJobID,
		Provider: ProviderGitHub,
	}

	var meta ghJob
	metaEndpoint := fmt.Sprintf("/repos/%s/%s/actions/jobs/%s", url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(validJobID))
	if err := c.doJSON(ctx, http.MethodGet, metaEndpoint, nil, &meta); err == nil {
		res.JobName = meta.Name
		res.Status = githubNormalizePipelineStatus(meta.Status, meta.Conclusion)
	}

	logEndpoint := fmt.Sprintf("/repos/%s/%s/actions/jobs/%s/logs", url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(validJobID))
	jobLog, truncated, err := c.fetchJobLogTailWithTrunc(ctx, logEndpoint, githubMaxSingleJobLogBytes)
	if err != nil {
		return CIJobLog{}, err
	}
	res.Log = jobLog
	res.Truncated = truncated
	return res, nil
}

// CancelPipeline cancels an in-progress or queued GitHub Actions workflow run.
func (c *GitHubClient) CancelPipeline(ctx context.Context, fullPath, pipelineID string) error {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return err
	}
	runID, err := githubValidatePipelineID(pipelineID)
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("/repos/%s/%s/actions/runs/%s/cancel", url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(runID))
	return c.doJSON(ctx, http.MethodPost, endpoint, nil, nil)
}

// RetryPipeline reruns failed jobs of a workflow run, falling back to full rerun on 404 or 422.
func (c *GitHubClient) RetryPipeline(ctx context.Context, fullPath, pipelineID string) error {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return err
	}
	runID, err := githubValidatePipelineID(pipelineID)
	if err != nil {
		return err
	}

	failedJobsEndpoint := fmt.Sprintf("/repos/%s/%s/actions/runs/%s/rerun-failed-jobs", url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(runID))
	err = c.doJSON(ctx, http.MethodPost, failedJobsEndpoint, nil, nil)
	if err == nil {
		return nil
	}

	var apiErr *githubAPIError
	if errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusNotFound || apiErr.StatusCode == http.StatusUnprocessableEntity) {
		rerunEndpoint := fmt.Sprintf("/repos/%s/%s/actions/runs/%s/rerun", url.PathEscape(owner), url.PathEscape(repo), url.PathEscape(runID))
		return c.doJSON(ctx, http.MethodPost, rerunEndpoint, nil, nil)
	}
	return err
}

// ListReleases lists releases for a GitHub repository.
func (c *GitHubClient) ListReleases(ctx context.Context, fullPath string, limit int) ([]Release, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return nil, err
	}
	perPage := githubClampLimit(limit)

	var rawReleases []ghRelease
	endpoint := fmt.Sprintf("/repos/%s/%s/releases?per_page=%d", url.PathEscape(owner), url.PathEscape(repo), perPage)
	if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &rawReleases); err != nil {
		return nil, err
	}

	out := make([]Release, 0, len(rawReleases))
	for _, r := range rawReleases {
		out = append(out, githubMapRelease(r))
	}
	return out, nil
}

// CreateRelease creates a new GitHub release.
func (c *GitHubClient) CreateRelease(ctx context.Context, fullPath string, req CreateReleaseRequest) (Release, error) {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return Release{}, err
	}
	if strings.TrimSpace(req.TagName) == "" {
		return Release{}, errors.New("release tagName is required")
	}

	payload := struct {
		TagName         string `json:"tag_name"`
		TargetCommitish string `json:"target_commitish,omitempty"`
		Name            string `json:"name,omitempty"`
		Body            string `json:"body,omitempty"`
		Draft           bool   `json:"draft,omitempty"`
		Prerelease      bool   `json:"prerelease,omitempty"`
	}{
		TagName:         req.TagName,
		TargetCommitish: req.TargetRef,
		Name:            req.Name,
		Body:            req.Body,
		Draft:           req.Draft,
		Prerelease:      req.Prerelease,
	}

	var created ghRelease
	endpoint := fmt.Sprintf("/repos/%s/%s/releases", url.PathEscape(owner), url.PathEscape(repo))
	if err := c.doJSON(ctx, http.MethodPost, endpoint, payload, &created); err != nil {
		return Release{}, err
	}
	return githubMapRelease(created), nil
}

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

// --- GitHub API response DTOs & mappers ---

type ghUserRef struct {
	Login string `json:"login"`
}

type ghLabel struct {
	Name string `json:"name"`
}

type ghRepo struct {
	ID              int64  `json:"id"`
	Name            string `json:"name"`
	FullName        string `json:"full_name"`
	Description     string `json:"description"`
	Private         bool   `json:"private"`
	DefaultBranch   string `json:"default_branch"`
	HTMLURL         string `json:"html_url"`
	CloneURL        string `json:"clone_url"`
	SSHURL          string `json:"ssh_url"`
	StargazersCount int    `json:"stargazers_count"`
	OpenIssuesCount int    `json:"open_issues_count"`
	UpdatedAt       string `json:"updated_at"`
}

type ghBranch struct {
	Name      string `json:"name"`
	Protected bool   `json:"protected"`
	Commit    struct {
		SHA string `json:"sha"`
	} `json:"commit"`
}

type ghIssue struct {
	Number      int             `json:"number"`
	Title       string          `json:"title"`
	Body        string          `json:"body"`
	State       string          `json:"state"`
	HTMLURL     string          `json:"html_url"`
	CreatedAt   string          `json:"created_at"`
	UpdatedAt   string          `json:"updated_at"`
	User        *ghUserRef      `json:"user"`
	Labels      []ghLabel       `json:"labels"`
	Assignees   []ghUserRef     `json:"assignees"`
	PullRequest json.RawMessage `json:"pull_request,omitempty"`
}

type ghPullRequest struct {
	Number         int        `json:"number"`
	Title          string     `json:"title"`
	Body           string     `json:"body"`
	State          string     `json:"state"`
	Draft          bool       `json:"draft"`
	HTMLURL        string     `json:"html_url"`
	MergedAt       string     `json:"merged_at"`
	Mergeable      *bool      `json:"mergeable"`
	MergeableState string     `json:"mergeable_state"`
	Additions      int        `json:"additions"`
	Deletions      int        `json:"deletions"`
	ChangedFiles   int        `json:"changed_files"`
	CreatedAt      string     `json:"created_at"`
	UpdatedAt      string     `json:"updated_at"`
	User           *ghUserRef `json:"user"`
	Head           struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"head"`
	Base struct {
		Ref string `json:"ref"`
		SHA string `json:"sha"`
	} `json:"base"`
	Labels []ghLabel `json:"labels"`
}

type ghPRFile struct {
	Filename         string `json:"filename"`
	PreviousFilename string `json:"previous_filename"`
	Status           string `json:"status"`
	Additions        int    `json:"additions"`
	Deletions        int    `json:"deletions"`
	Changes          int    `json:"changes"`
	Patch            string `json:"patch"`
}

type ghIssueComment struct {
	ID        int64      `json:"id"`
	Body      string     `json:"body"`
	HTMLURL   string     `json:"html_url"`
	CreatedAt string     `json:"created_at"`
	UpdatedAt string     `json:"updated_at"`
	User      *ghUserRef `json:"user"`
}

type ghReviewComment struct {
	ID           int64      `json:"id"`
	Body         string     `json:"body"`
	Path         string     `json:"path"`
	Line         int        `json:"line"`
	OriginalLine int        `json:"original_line"`
	Side         string     `json:"side"`
	HTMLURL      string     `json:"html_url"`
	CreatedAt    string     `json:"created_at"`
	UpdatedAt    string     `json:"updated_at"`
	User         *ghUserRef `json:"user"`
}

type ghReviewResponse struct {
	ID          int64      `json:"id"`
	State       string     `json:"state"`
	Body        string     `json:"body"`
	HTMLURL     string     `json:"html_url"`
	SubmittedAt string     `json:"submitted_at"`
	User        *ghUserRef `json:"user"`
}

type ghWorkflowRun struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	DisplayTitle string `json:"display_title"`
	HeadBranch   string `json:"head_branch"`
	HeadSHA      string `json:"head_sha"`
	Status       string `json:"status"`
	Conclusion   string `json:"conclusion"`
	HTMLURL      string `json:"html_url"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

type ghJob struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion"`
	HTMLURL    string `json:"html_url"`
}

type ghRelease struct {
	ID          int64  `json:"id"`
	TagName     string `json:"tag_name"`
	Name        string `json:"name"`
	Body        string `json:"body"`
	Draft       bool   `json:"draft"`
	Prerelease  bool   `json:"prerelease"`
	HTMLURL     string `json:"html_url"`
	PublishedAt string `json:"published_at"`
	CreatedAt   string `json:"created_at"`
}

func githubMapIssue(it ghIssue) Issue {
	labels := make([]string, 0, len(it.Labels))
	for _, l := range it.Labels {
		if l.Name != "" {
			labels = append(labels, l.Name)
		}
	}
	var assignees []string
	if len(it.Assignees) > 0 {
		assignees = make([]string, 0, len(it.Assignees))
		for _, a := range it.Assignees {
			if a.Login != "" {
				assignees = append(assignees, a.Login)
			}
		}
	}
	author := ""
	if it.User != nil {
		author = it.User.Login
	}
	return Issue{
		Number:    it.Number,
		Title:     it.Title,
		Body:      it.Body,
		State:     it.State,
		Author:    author,
		Labels:    labels,
		Assignees: assignees,
		URL:       it.HTMLURL,
		Provider:  ProviderGitHub,
		CreatedAt: it.CreatedAt,
		UpdatedAt: it.UpdatedAt,
	}
}

func githubMapPullRequest(pr ghPullRequest) PullRequest {
	state := pr.State
	if strings.TrimSpace(pr.MergedAt) != "" {
		state = "merged"
	}
	labels := make([]string, 0, len(pr.Labels))
	for _, l := range pr.Labels {
		if l.Name != "" {
			labels = append(labels, l.Name)
		}
	}
	author := ""
	if pr.User != nil {
		author = pr.User.Login
	}
	mergeable := pr.MergeableState
	if (mergeable == "" || strings.EqualFold(mergeable, "unknown")) && pr.Mergeable != nil {
		mergeable = strconv.FormatBool(*pr.Mergeable)
	}
	return PullRequest{
		Number:       pr.Number,
		Title:        pr.Title,
		Body:         pr.Body,
		State:        state,
		Draft:        pr.Draft,
		Author:       author,
		SourceBranch: pr.Head.Ref,
		TargetBranch: pr.Base.Ref,
		URL:          pr.HTMLURL,
		Mergeable:    mergeable,
		Labels:       labels,
		Provider:     ProviderGitHub,
		Additions:    pr.Additions,
		Deletions:    pr.Deletions,
		ChangedFiles: pr.ChangedFiles,
		HeadSHA:      pr.Head.SHA,
		BaseSHA:      pr.Base.SHA,
		CreatedAt:    pr.CreatedAt,
		UpdatedAt:    pr.UpdatedAt,
	}
}

func githubMapRelease(r ghRelease) Release {
	publishedAt := r.PublishedAt
	if publishedAt == "" {
		publishedAt = r.CreatedAt
	}
	return Release{
		ID:          strconv.FormatInt(r.ID, 10),
		TagName:     r.TagName,
		Name:        r.Name,
		Body:        r.Body,
		Draft:       r.Draft,
		Prerelease:  r.Prerelease,
		URL:         r.HTMLURL,
		Provider:    ProviderGitHub,
		PublishedAt: publishedAt,
	}
}
