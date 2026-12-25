package gitforge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// ErrAutoMergeCIPending is returned when a PR cannot be merged yet because its CI is not green.
var ErrAutoMergeCIPending = errors.New("CI ist noch nicht grün")

const githubEnableAutoMergeMutation = `mutation($id: ID!, $method: PullRequestMergeMethod!) {
  enablePullRequestAutoMerge(input: {pullRequestId: $id, mergeMethod: $method}) { clientMutationId }
}`

// EnableAutoMerge activates GitHub's native auto-merge. GitHub refuses it for repositories without the
// feature and for PRs that have no outstanding requirement. In those cases the PR is merged directly,
// but only if every workflow run for its head commit succeeded; otherwise ErrAutoMergeCIPending is
// returned and the caller may retry later.
func (c *GitHubClient) EnableAutoMerge(ctx context.Context, fullPath string, number int, req MergePRRequest) error {
	owner, repo, err := githubParseOwnerRepo(fullPath)
	if err != nil {
		return err
	}
	if number <= 0 {
		return errors.New("pull request number must be positive")
	}

	var pr struct {
		NodeID string `json:"node_id"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
	}
	base := fmt.Sprintf("/repos/%s/%s", url.PathEscape(owner), url.PathEscape(repo))
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("%s/pulls/%d", base, number), nil, &pr); err != nil {
		return err
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = "MERGE"
	}
	nativeErr := c.enableNativeAutoMerge(ctx, pr.NodeID, method)
	if nativeErr == nil {
		return nil
	}

	green, err := c.isCommitCIGreen(ctx, base, pr.Head.SHA)
	if err != nil {
		return fmt.Errorf("CI-Status konnte nicht geprüft werden: %w", err)
	}
	if !green {
		return fmt.Errorf("%w (GitHub Auto-Merge nicht verfügbar: %v)", ErrAutoMergeCIPending, nativeErr)
	}
	return c.MergePullRequest(ctx, fullPath, number, req)
}

func (c *GitHubClient) enableNativeAutoMerge(ctx context.Context, nodeID, method string) error {
	if nodeID == "" {
		return errors.New("pull request has no node id")
	}
	var resp struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	payload := map[string]any{
		"query":     githubEnableAutoMergeMutation,
		"variables": map[string]any{"id": nodeID, "method": method},
	}
	gql := *c
	// github.com serves GraphQL at api.github.com/graphql, GitHub Enterprise at <host>/api/graphql.
	gql.apiBaseURL = strings.TrimSuffix(c.apiBaseURL, "/v3")
	if err := gql.doJSON(ctx, http.MethodPost, "/graphql", payload, &resp); err != nil {
		return err
	}
	if len(resp.Errors) > 0 {
		return errors.New(resp.Errors[0].Message)
	}
	return nil
}

// isCommitCIGreen reports whether all workflow runs for sha succeeded. Without any run for sha it is
// only green if the repository has no workflow at all, since runs start with a delay after a push.
func (c *GitHubClient) isCommitCIGreen(ctx context.Context, repoEndpoint, sha string) (bool, error) {
	var runs struct {
		TotalCount   int             `json:"total_count"`
		WorkflowRuns []ghWorkflowRun `json:"workflow_runs"`
	}
	endpoint := fmt.Sprintf("%s/actions/runs?head_sha=%s&per_page=100", repoEndpoint, url.QueryEscape(sha))
	if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, &runs); err != nil {
		return false, err
	}
	if len(runs.WorkflowRuns) == 0 {
		var workflows struct {
			TotalCount int `json:"total_count"`
		}
		if err := c.doJSON(ctx, http.MethodGet, repoEndpoint+"/actions/workflows?per_page=1", nil, &workflows); err != nil {
			return false, err
		}
		return workflows.TotalCount == 0, nil
	}
	if runs.TotalCount > len(runs.WorkflowRuns) {
		return false, nil
	}
	for _, r := range runs.WorkflowRuns {
		switch githubNormalizePipelineStatus(r.Status, r.Conclusion) {
		case "success", "skipped":
		default:
			return false, nil
		}
	}
	return true, nil
}
