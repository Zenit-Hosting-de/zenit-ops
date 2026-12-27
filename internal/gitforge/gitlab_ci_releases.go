package gitforge

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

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
	q := url.Values{}
	q.Set("per_page", strconv.Itoa(gitlabMaxPerPage))
	apiPath := fmt.Sprintf("/projects/%s/pipelines/%s/jobs", encodedProject, url.PathEscape(pipelineID))
	if err := c.doJSON(ctx, http.MethodGet, apiPath, q, nil, &jobs); err != nil {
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
// in a GitLab pipeline. A single failed job gets up to 16KB; multiple failed jobs each receive
// a fair capped budget (up to 6KB per job, 24KB total) and an expired/unreadable job log does not
// abort fetching remaining failed jobs.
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

	perJobBudget := computePerJobLogBudget(len(targetJobs), gitlabMaxFailedLogPerJobBytes, gitlabMaxFailedLogTotalBytes)

	var combined strings.Builder
	var lastErr error
	fetched := 0
	for _, j := range targetJobs {
		jobID := strconv.FormatInt(j.ID, 10)
		tracePath := fmt.Sprintf("/projects/%s/jobs/%s/trace", encoded, jobID)
		trace, err := c.doTextTail(ctx, http.MethodGet, tracePath, perJobBudget)
		if err != nil {
			lastErr = err
			continue
		}
		fetched++
		if combined.Len() > 0 {
			combined.WriteString("\n")
		}
		fmt.Fprintf(&combined, "=== Job: %s (%s) ===\n", j.Name, j.Stage)
		combined.WriteString(trace)
	}
	if fetched == 0 && lastErr != nil {
		return "", lastErr
	}
	return combined.String(), nil
}

// GetPipelineJobLog fetches metadata (best-effort) and the trace log tail for an individual GitLab CI job.
func (c *GitLabClient) GetPipelineJobLog(ctx context.Context, fullPath, jobID string) (CIJobLog, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return CIJobLog{}, err
	}
	jid := strings.TrimSpace(jobID)
	if jid == "" {
		return CIJobLog{}, errors.New("gitlab: jobID is required")
	}

	res := CIJobLog{
		JobID:    jid,
		Provider: ProviderGitLab,
	}

	var meta glJob
	metaPath := fmt.Sprintf("/projects/%s/jobs/%s", encoded, url.PathEscape(jid))
	if err := c.doJSON(ctx, http.MethodGet, metaPath, nil, nil, &meta); err == nil {
		res.JobName = meta.Name
		res.Stage = meta.Stage
		res.Status = normalizeGitLabStatus(meta.Status)
	}

	tracePath := fmt.Sprintf("/projects/%s/jobs/%s/trace", encoded, url.PathEscape(jid))
	trace, truncated, err := c.doTextTailWithTrunc(ctx, http.MethodGet, tracePath, gitlabMaxSingleJobLogBytes)
	if err != nil {
		return CIJobLog{}, err
	}
	res.Log = trace
	res.Truncated = truncated
	return res, nil
}

// CancelPipeline cancels a running or pending GitLab CI pipeline.
func (c *GitLabClient) CancelPipeline(ctx context.Context, fullPath, pipelineID string) error {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return err
	}
	pid := strings.TrimSpace(pipelineID)
	if pid == "" {
		return errors.New("gitlab: pipelineID is required")
	}

	apiPath := fmt.Sprintf("/projects/%s/pipelines/%s/cancel", encoded, url.PathEscape(pid))
	return c.doJSON(ctx, http.MethodPost, apiPath, nil, nil, nil)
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
	out, _, err := glReadTailUTF8WithTrunc(r, maxBytes)
	return out, err
}

func glReadTailUTF8WithTrunc(r io.Reader, maxBytes int) (string, bool, error) {
	if maxBytes <= 0 {
		return "", false, nil
	}
	keep := maxBytes + utf8.UTFMax
	var buf []byte
	chunk := make([]byte, 32*1024)
	var totalRead int64
	for {
		n, err := r.Read(chunk)
		if n > 0 {
			totalRead += int64(n)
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
			return "", false, err
		}
	}
	trimmed := glUTF8Tail(string(buf), maxBytes)
	return trimmed, totalRead > int64(maxBytes) || len(trimmed) < len(buf), nil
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
