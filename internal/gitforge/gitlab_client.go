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
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

const (
	gitlabDefaultLimit     = 30
	gitlabMaxPerPage       = 100
	gitlabMaxLogBytes      = 16 * 1024
	gitlabMaxPipelineJobs  = 3
	gitlabHTTPTimeout      = 30 * time.Second
	gitlabMaxJSONBodyBytes = 10 * 1024 * 1024
	gitlabMaxLogStreamBytes = 50 * 1024 * 1024
	gitlabMaxErrBodyBytes  = 4096
)

var _ Client = (*GitLabClient)(nil)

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
	rawURL := c.apiBaseURL + apiPath

	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		return "", fmt.Errorf("gitlab: create request: %w", err)
	}
	req.Header.Set("Accept", "text/plain, */*")
	req.Header.Set("User-Agent", "zenit-ops/gitforge")
	if tok, _ := c.resolveToken(); tok != "" {
		req.Header.Set("PRIVATE-TOKEN", tok)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("gitlab: %s %s: %w", method, apiPath, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", parseGitLabAPIError(method, apiPath, resp)
	}

	return glReadTailUTF8(io.LimitReader(resp.Body, gitlabMaxLogStreamBytes), maxBytes)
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
	return fmt.Errorf("gitlab api %s %s failed (%d): %s", method, apiPath, resp.StatusCode, msg)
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
func (c *GitLabClient) ListRepos(ctx context.Context, search string, limit int) ([]RemoteRepo, error) {
	limit = normalizeGitLabLimit(limit, gitlabDefaultLimit)
	q := url.Values{}
	q.Set("order_by", "updated_at")
	q.Set("per_page", strconv.Itoa(limit))
	if tok, _ := c.resolveToken(); tok != "" {
		q.Set("membership", "true")
	}
	if s := strings.TrimSpace(search); s != "" {
		q.Set("search", s)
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

type glMergeRequest struct {
	IID                 int       `json:"iid"`
	Title               string    `json:"title"`
	Description         string    `json:"description"`
	State               string    `json:"state"`
	Draft               bool      `json:"draft"`
	WorkInProgress      bool      `json:"work_in_progress"`
	Author              glUserRef `json:"author"`
	SourceBranch        string    `json:"source_branch"`
	TargetBranch        string    `json:"target_branch"`
	WebURL              string    `json:"web_url"`
	MergeStatus         string    `json:"merge_status"`
	DetailedMergeStatus string    `json:"detailed_merge_status"`
	Labels              []string  `json:"labels"`
	CreatedAt           string    `json:"created_at"`
	UpdatedAt           string    `json:"updated_at"`
}

func glToPullRequest(mr glMergeRequest) PullRequest {
	state := strings.ToLower(strings.TrimSpace(mr.State))
	if state == "opened" {
		state = "open"
	}
	labels := mr.Labels
	if labels == nil {
		labels = []string{}
	}
	return PullRequest{
		Number:       mr.IID,
		Title:        mr.Title,
		Body:         mr.Description,
		State:        state,
		Draft:        mr.Draft || mr.WorkInProgress,
		Author:       mr.Author.Username,
		SourceBranch: mr.SourceBranch,
		TargetBranch: mr.TargetBranch,
		URL:          mr.WebURL,
		Mergeable:    glFirstNonEmpty(mr.DetailedMergeStatus, mr.MergeStatus),
		Labels:       labels,
		Provider:     ProviderGitLab,
		CreatedAt:    mr.CreatedAt,
		UpdatedAt:    mr.UpdatedAt,
	}
}

func mapGitLabMRState(state string) string {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "", "open", "opened":
		return "opened"
	case "closed":
		return "closed"
	case "merged":
		return "merged"
	case "all":
		return "all"
	default:
		return strings.ToLower(strings.TrimSpace(state))
	}
}

func glHasDraftPrefix(title string) bool {
	lower := strings.ToLower(strings.TrimSpace(title))
	return strings.HasPrefix(lower, "draft:") || strings.HasPrefix(lower, "wip:")
}

// ListPullRequests lists merge requests for a GitLab project.
func (c *GitLabClient) ListPullRequests(ctx context.Context, fullPath, state string, limit int) ([]PullRequest, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return nil, err
	}
	limit = normalizeGitLabLimit(limit, gitlabDefaultLimit)
	q := url.Values{}
	q.Set("state", mapGitLabMRState(state))
	q.Set("per_page", strconv.Itoa(limit))

	var items []glMergeRequest
	if err := c.doJSON(ctx, http.MethodGet, "/projects/"+encoded+"/merge_requests", q, nil, &items); err != nil {
		return nil, err
	}

	out := make([]PullRequest, 0, len(items))
	for _, mr := range items {
		out = append(out, glToPullRequest(mr))
	}
	return out, nil
}

// CreatePullRequest creates a merge request in a GitLab project.
func (c *GitLabClient) CreatePullRequest(ctx context.Context, fullPath string, req CreatePRRequest) (PullRequest, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return PullRequest{}, err
	}
	if strings.TrimSpace(req.SourceBranch) == "" {
		return PullRequest{}, errors.New("gitlab: sourceBranch is required")
	}
	if strings.TrimSpace(req.Title) == "" {
		return PullRequest{}, errors.New("gitlab: merge request title is required")
	}

	targetBranch := strings.TrimSpace(req.TargetBranch)
	if targetBranch == "" {
		var proj glProject
		if err := c.doJSON(ctx, http.MethodGet, "/projects/"+encoded, nil, nil, &proj); err != nil {
			return PullRequest{}, fmt.Errorf("gitlab: resolve default branch: %w", err)
		}
		targetBranch = strings.TrimSpace(proj.DefaultBranch)
		if targetBranch == "" {
			targetBranch = "main"
		}
	}

	title := req.Title
	if req.Draft && !glHasDraftPrefix(title) {
		title = "Draft: " + title
	}

	payload := map[string]any{
		"source_branch": req.SourceBranch,
		"target_branch": targetBranch,
		"title":         title,
	}
	if req.Body != "" {
		payload["description"] = req.Body
	}

	var created glMergeRequest
	if err := c.doJSON(ctx, http.MethodPost, "/projects/"+encoded+"/merge_requests", nil, payload, &created); err != nil {
		return PullRequest{}, err
	}
	return glToPullRequest(created), nil
}

// MergePullRequest merges a GitLab merge request using merge, squash, or rebase strategy.
func (c *GitLabClient) MergePullRequest(ctx context.Context, fullPath string, number int, req MergePRRequest) error {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return err
	}
	if number <= 0 {
		return errors.New("gitlab: merge request number must be positive")
	}

	method := strings.ToLower(strings.TrimSpace(req.Method))
	if method == "" {
		method = "merge"
	}
	switch method {
	case "merge", "squash", "rebase":
	default:
		return fmt.Errorf("gitlab: unsupported merge method %q (expected merge, squash, or rebase)", req.Method)
	}

	if method == "rebase" {
		rebasePath := fmt.Sprintf("/projects/%s/merge_requests/%d/rebase", encoded, number)
		if err := c.doJSON(ctx, http.MethodPut, rebasePath, nil, nil, nil); err != nil {
			return fmt.Errorf("gitlab: rebase merge request before merge: %w", err)
		}

		// Wait briefly for asynchronous GitLab rebase completion before merging.
		statusPath := fmt.Sprintf("/projects/%s/merge_requests/%d", encoded, number)
		q := url.Values{}
		q.Set("include_rebase_in_progress", "true")
		for attempt := 0; attempt < 20; attempt++ {
			var mrStatus struct {
				RebaseInProgress bool   `json:"rebase_in_progress"`
				MergeError       string `json:"merge_error"`
			}
			if err := c.doJSON(ctx, http.MethodGet, statusPath, q, nil, &mrStatus); err != nil {
				return fmt.Errorf("gitlab: check rebase status: %w", err)
			}
			if strings.TrimSpace(mrStatus.MergeError) != "" {
				return fmt.Errorf("gitlab: rebase failed: %s", strings.TrimSpace(mrStatus.MergeError))
			}
			if !mrStatus.RebaseInProgress {
				break
			}
			if attempt == 19 {
				return errors.New("gitlab: rebase did not finish in time before merge")
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(200 * time.Millisecond):
			}
		}
	}

	isSquash := method == "squash"
	payload := map[string]any{
		"squash":                      isSquash,
		"should_remove_source_branch": req.DeleteBranch,
	}
	if msg := strings.TrimSpace(req.CommitMessage); msg != "" {
		payload["merge_commit_message"] = msg
		if isSquash {
			payload["squash_commit_message"] = msg
		}
	}

	return c.doJSON(ctx, http.MethodPut, fmt.Sprintf("/projects/%s/merge_requests/%d/merge", encoded, number), nil, payload, nil)
}

// CommentPullRequest adds a note/comment to a GitLab merge request.
func (c *GitLabClient) CommentPullRequest(ctx context.Context, fullPath string, number int, body string) error {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return err
	}
	if number <= 0 {
		return errors.New("gitlab: merge request number must be positive")
	}
	if strings.TrimSpace(body) == "" {
		return errors.New("gitlab: comment body is required")
	}

	payload := map[string]string{
		"body": body,
	}
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/projects/%s/merge_requests/%d/notes", encoded, number), nil, payload, nil)
}

type glPipeline struct {
	ID        int64  `json:"id"`
	IID       int64  `json:"iid"`
	Name      string `json:"name"`
	Ref       string `json:"ref"`
	SHA       string `json:"sha"`
	Status    string `json:"status"`
	Source    string `json:"source"`
	WebURL    string `json:"web_url"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type glJob struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Stage  string `json:"stage"`
	Status string `json:"status"`
	WebURL string `json:"web_url"`
}

func normalizeGitLabStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "running", "preparing":
		return "running"
	case "pending", "created", "waiting_for_resource", "scheduled", "manual":
		return "pending"
	case "success":
		return "success"
	case "failed":
		return "failed"
	case "canceled", "cancelled":
		return "canceled"
	case "skipped":
		return "skipped"
	default:
		return strings.ToLower(strings.TrimSpace(raw))
	}
}

func (c *GitLabClient) fetchPipelineJobs(ctx context.Context, encodedProject, pipelineID string) ([]glJob, error) {
	var jobs []glJob
	apiPath := fmt.Sprintf("/projects/%s/pipelines/%s/jobs", encodedProject, url.PathEscape(pipelineID))
	if err := c.doJSON(ctx, http.MethodGet, apiPath, nil, nil, &jobs); err != nil {
		return nil, err
	}
	return jobs, nil
}

// ListPipelines lists CI pipelines for a GitLab project and enriches the top 3 with jobs best-effort.
func (c *GitLabClient) ListPipelines(ctx context.Context, fullPath string, limit int) ([]CIPipeline, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return nil, err
	}
	limit = normalizeGitLabLimit(limit, 20)
	q := url.Values{}
	q.Set("per_page", strconv.Itoa(limit))

	var items []glPipeline
	if err := c.doJSON(ctx, http.MethodGet, "/projects/"+encoded+"/pipelines", q, nil, &items); err != nil {
		return nil, err
	}

	out := make([]CIPipeline, 0, len(items))
	for i, p := range items {
		idStr := strconv.FormatInt(p.ID, 10)
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = fmt.Sprintf("Pipeline #%d", p.ID)
		}

		pipeline := CIPipeline{
			ID:         idStr,
			Name:       name,
			Ref:        p.Ref,
			SHA:        p.SHA,
			Status:     normalizeGitLabStatus(p.Status),
			Conclusion: p.Status,
			URL:        p.WebURL,
			Provider:   ProviderGitLab,
			CreatedAt:  p.CreatedAt,
			UpdatedAt:  p.UpdatedAt,
		}

		if i < gitlabMaxPipelineJobs {
			if glJobs, jErr := c.fetchPipelineJobs(ctx, encoded, idStr); jErr == nil && len(glJobs) > 0 {
				jobs := make([]CIJob, 0, len(glJobs))
				for _, j := range glJobs {
					jobs = append(jobs, CIJob{
						ID:         strconv.FormatInt(j.ID, 10),
						Name:       j.Name,
						Stage:      j.Stage,
						Status:     normalizeGitLabStatus(j.Status),
						Conclusion: j.Status,
						URL:        j.WebURL,
					})
				}
				pipeline.Jobs = jobs
			}
		}

		out = append(out, pipeline)
	}
	return out, nil
}

// GetPipelineFailedLog fetches the trace log for failed job(s) (or the last job if none failed)
// in a GitLab pipeline, capped to a 16KB UTF-8 safe tail.
func (c *GitLabClient) GetPipelineFailedLog(ctx context.Context, fullPath, pipelineID string) (string, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return "", err
	}
	pid := strings.TrimSpace(pipelineID)
	if pid == "" {
		return "", errors.New("gitlab: pipelineID is required")
	}

	jobs, err := c.fetchPipelineJobs(ctx, encoded, pid)
	if err != nil {
		return "", err
	}
	if len(jobs) == 0 {
		return "", fmt.Errorf("gitlab: no jobs found for pipeline %s", pid)
	}

	var targetJobs []glJob
	for _, j := range jobs {
		if strings.EqualFold(j.Status, "failed") {
			targetJobs = append(targetJobs, j)
		}
	}
	if len(targetJobs) == 0 {
		targetJobs = []glJob{jobs[len(jobs)-1]}
	}

	if len(targetJobs) == 1 {
		jobID := strconv.FormatInt(targetJobs[0].ID, 10)
		tracePath := fmt.Sprintf("/projects/%s/jobs/%s/trace", encoded, jobID)
		return c.doTextTail(ctx, http.MethodGet, tracePath, gitlabMaxLogBytes)
	}

	var combined strings.Builder
	for idx, j := range targetJobs {
		jobID := strconv.FormatInt(j.ID, 10)
		tracePath := fmt.Sprintf("/projects/%s/jobs/%s/trace", encoded, jobID)
		trace, err := c.doTextTail(ctx, http.MethodGet, tracePath, gitlabMaxLogBytes)
		if err != nil {
			return "", err
		}
		if idx > 0 {
			combined.WriteString("\n")
		}
		fmt.Fprintf(&combined, "=== Job: %s (%s) ===\n", j.Name, j.Stage)
		combined.WriteString(trace)
	}
	return glUTF8Tail(combined.String(), gitlabMaxLogBytes), nil
}

// RetryPipeline retries a GitLab CI pipeline.
func (c *GitLabClient) RetryPipeline(ctx context.Context, fullPath, pipelineID string) error {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return err
	}
	pid := strings.TrimSpace(pipelineID)
	if pid == "" {
		return errors.New("gitlab: pipelineID is required")
	}

	apiPath := fmt.Sprintf("/projects/%s/pipelines/%s/retry", encoded, url.PathEscape(pid))
	return c.doJSON(ctx, http.MethodPost, apiPath, nil, nil, nil)
}

type glRelease struct {
	TagName         string `json:"tag_name"`
	Name            string `json:"name"`
	Description     string `json:"description"`
	CreatedAt       string `json:"created_at"`
	ReleasedAt      string `json:"released_at"`
	UpcomingRelease bool   `json:"upcoming_release"`
	Links           struct {
		Self string `json:"self"`
	} `json:"_links"`
}

func (c *GitLabClient) toRelease(fullPath string, r glRelease) Release {
	releaseURL := strings.TrimSpace(r.Links.Self)
	if releaseURL == "" && r.TagName != "" {
		cleaned := strings.Trim(strings.TrimSpace(fullPath), "/")
		cleaned = strings.TrimSuffix(cleaned, ".git")
		releaseURL = fmt.Sprintf("%s/%s/-/releases/%s", strings.TrimRight(c.inst.BaseURL, "/"), cleaned, url.PathEscape(r.TagName))
	}
	return Release{
		ID:          r.TagName,
		TagName:     r.TagName,
		Name:        glFirstNonEmpty(r.Name, r.TagName),
		Body:        r.Description,
		Draft:       r.UpcomingRelease,
		URL:         releaseURL,
		Provider:    ProviderGitLab,
		PublishedAt: glFirstNonEmpty(r.ReleasedAt, r.CreatedAt),
	}
}

// ListReleases lists releases for a GitLab project.
func (c *GitLabClient) ListReleases(ctx context.Context, fullPath string, limit int) ([]Release, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return nil, err
	}
	limit = normalizeGitLabLimit(limit, 20)
	q := url.Values{}
	q.Set("per_page", strconv.Itoa(limit))

	var items []glRelease
	if err := c.doJSON(ctx, http.MethodGet, "/projects/"+encoded+"/releases", q, nil, &items); err != nil {
		return nil, err
	}

	out := make([]Release, 0, len(items))
	for _, r := range items {
		out = append(out, c.toRelease(fullPath, r))
	}
	return out, nil
}

// CreateRelease creates a release in a GitLab project.
func (c *GitLabClient) CreateRelease(ctx context.Context, fullPath string, req CreateReleaseRequest) (Release, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return Release{}, err
	}
	if strings.TrimSpace(req.TagName) == "" {
		return Release{}, errors.New("gitlab: tagName is required")
	}

	payload := map[string]any{
		"tag_name": req.TagName,
	}
	if req.TargetRef != "" {
		payload["ref"] = req.TargetRef
	}
	if req.Name != "" {
		payload["name"] = req.Name
	}
	if req.Body != "" {
		payload["description"] = req.Body
	}

	var created glRelease
	if err := c.doJSON(ctx, http.MethodPost, "/projects/"+encoded+"/releases", nil, payload, &created); err != nil {
		return Release{}, err
	}
	return c.toRelease(fullPath, created), nil
}

func glReadTailUTF8(r io.Reader, maxBytes int) (string, error) {
	if maxBytes <= 0 {
		return "", nil
	}
	keep := maxBytes + utf8.UTFMax
	var buf []byte
	chunk := make([]byte, 32*1024)
	for {
		n, err := r.Read(chunk)
		if n > 0 {
			if n >= keep {
				buf = append(buf[:0], chunk[n-keep:n]...)
			} else {
				buf = append(buf, chunk[:n]...)
				if len(buf) > keep {
					copy(buf, buf[len(buf)-keep:])
					buf = buf[:keep]
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return glUTF8Tail(string(buf), maxBytes), nil
}

func glUTF8Tail(s string, maxBytes int) string {
	return gitops.TruncateUTF8Tail(s, maxBytes)
}

func glFirstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
