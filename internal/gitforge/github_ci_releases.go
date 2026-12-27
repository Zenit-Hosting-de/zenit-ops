package gitforge

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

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
