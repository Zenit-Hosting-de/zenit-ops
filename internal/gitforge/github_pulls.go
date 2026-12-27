package gitforge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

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
