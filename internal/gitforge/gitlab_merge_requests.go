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

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

type glDiffRefs struct {
	BaseSHA  string `json:"base_sha"`
	HeadSHA  string `json:"head_sha"`
	StartSHA string `json:"start_sha"`
}

type glMergeRequest struct {
	IID                 int         `json:"iid"`
	Title               string      `json:"title"`
	Description         string      `json:"description"`
	State               string      `json:"state"`
	Draft               bool        `json:"draft"`
	WorkInProgress      bool        `json:"work_in_progress"`
	Author              glUserRef   `json:"author"`
	SourceBranch        string      `json:"source_branch"`
	TargetBranch        string      `json:"target_branch"`
	WebURL              string      `json:"web_url"`
	MergeStatus         string      `json:"merge_status"`
	DetailedMergeStatus string      `json:"detailed_merge_status"`
	Labels              []string    `json:"labels"`
	ChangesCount        string      `json:"changes_count"`
	SHA                 string      `json:"sha"`
	DiffRefs            *glDiffRefs `json:"diff_refs"`
	CreatedAt           string      `json:"created_at"`
	UpdatedAt           string      `json:"updated_at"`
}

func glParseChangesCount(raw string) int {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "+")
	if trimmed == "" {
		return 0
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n < 0 {
		return 0
	}
	return n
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
	headSHA := strings.TrimSpace(mr.SHA)
	baseSHA := ""
	if mr.DiffRefs != nil {
		if s := strings.TrimSpace(mr.DiffRefs.HeadSHA); s != "" {
			headSHA = s
		}
		baseSHA = glFirstNonEmpty(strings.TrimSpace(mr.DiffRefs.BaseSHA), strings.TrimSpace(mr.DiffRefs.StartSHA))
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
		ChangedFiles: glParseChangesCount(mr.ChangesCount),
		HeadSHA:      headSHA,
		BaseSHA:      baseSHA,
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

// GetPullRequest fetches detailed merge request metadata including mergeability and diff refs.
func (c *GitLabClient) GetPullRequest(ctx context.Context, fullPath string, number int) (PullRequest, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return PullRequest{}, err
	}
	if number <= 0 {
		return PullRequest{}, errors.New("gitlab: merge request number must be positive")
	}

	var mr glMergeRequest
	if err := c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/projects/%s/merge_requests/%d", encoded, number), nil, nil, &mr); err != nil {
		return PullRequest{}, err
	}
	return glToPullRequest(mr), nil
}

type glMRDiff struct {
	OldPath     string `json:"old_path"`
	NewPath     string `json:"new_path"`
	NewFile     bool   `json:"new_file"`
	RenamedFile bool   `json:"renamed_file"`
	DeletedFile bool   `json:"deleted_file"`
	Diff        string `json:"diff"`
}

func glCountDiffStats(diff string) (additions, deletions int) {
	for _, line := range strings.Split(strings.ReplaceAll(diff, "\r\n", "\n"), "\n") {
		switch {
		case strings.HasPrefix(line, "+++") || strings.HasPrefix(line, "---"):
			continue
		case strings.HasPrefix(line, "+"):
			additions++
		case strings.HasPrefix(line, "-"):
			deletions++
		}
	}
	return additions, deletions
}

// ListPullRequestFiles lists changed files and bounded diffs for a GitLab merge request,
// preferring /diffs and falling back to /changes on older GitLab instances.
func (c *GitLabClient) ListPullRequestFiles(ctx context.Context, fullPath string, number int) ([]PRFileDiff, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return nil, err
	}
	if number <= 0 {
		return nil, errors.New("gitlab: merge request number must be positive")
	}

	q := url.Values{}
	q.Set("per_page", strconv.Itoa(gitlabMaxPerPage))

	var diffs []glMRDiff
	diffsPath := fmt.Sprintf("/projects/%s/merge_requests/%d/diffs", encoded, number)
	if err := c.doJSON(ctx, http.MethodGet, diffsPath, q, nil, &diffs); err != nil {
		var apiErr *gitlabAPIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound {
			return nil, err
		}
		var changesResp struct {
			Changes []glMRDiff `json:"changes"`
		}
		changesPath := fmt.Sprintf("/projects/%s/merge_requests/%d/changes", encoded, number)
		if cErr := c.doJSON(ctx, http.MethodGet, changesPath, nil, nil, &changesResp); cErr != nil {
			return nil, cErr
		}
		diffs = changesResp.Changes
	}

	out := make([]PRFileDiff, 0, len(diffs))
	for _, d := range diffs {
		status := "modified"
		switch {
		case d.NewFile:
			status = "added"
		case d.DeletedFile:
			status = "removed"
		case d.RenamedFile:
			status = "renamed"
		}
		path := glFirstNonEmpty(d.NewPath, d.OldPath)
		oldPath := ""
		if d.OldPath != "" && d.OldPath != path {
			oldPath = d.OldPath
		}
		additions, deletions := glCountDiffStats(d.Diff)
		binary := strings.Contains(d.Diff, "Binary files ") ||
			strings.Contains(d.Diff, "GIT binary patch") ||
			(d.Diff == "" && !d.RenamedFile && !d.NewFile && !d.DeletedFile)
		patch := d.Diff
		truncated := false
		if len(patch) > gitlabMaxPatchBytes {
			patch = gitops.TruncateUTF8(patch, gitlabMaxPatchBytes)
			truncated = true
		}
		out = append(out, PRFileDiff{
			Path:      path,
			OldPath:   oldPath,
			Status:    status,
			Additions: additions,
			Deletions: deletions,
			Changes:   additions + deletions,
			Patch:     patch,
			Binary:    binary,
			Truncated: truncated,
		})
	}
	return out, nil
}

type glNotePosition struct {
	OldPath string `json:"old_path"`
	NewPath string `json:"new_path"`
	OldLine int    `json:"old_line"`
	NewLine int    `json:"new_line"`
}

type glNote struct {
	ID        int64           `json:"id"`
	Body      string          `json:"body"`
	Author    glUserRef       `json:"author"`
	System    bool            `json:"system"`
	Position  *glNotePosition `json:"position"`
	CreatedAt string          `json:"created_at"`
	UpdatedAt string          `json:"updated_at"`
}

// ListPullRequestComments lists user notes and inline diff comments on a GitLab merge request.
func (c *GitLabClient) ListPullRequestComments(ctx context.Context, fullPath string, number int) ([]PRComment, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return nil, err
	}
	if number <= 0 {
		return nil, errors.New("gitlab: merge request number must be positive")
	}

	q := url.Values{}
	q.Set("per_page", strconv.Itoa(gitlabMaxPerPage))
	q.Set("sort", "asc")
	q.Set("order_by", "created_at")

	var notes []glNote
	apiPath := fmt.Sprintf("/projects/%s/merge_requests/%d/notes", encoded, number)
	if err := c.doJSON(ctx, http.MethodGet, apiPath, q, nil, &notes); err != nil {
		return nil, err
	}

	cleaned := strings.TrimSuffix(strings.Trim(strings.TrimSpace(fullPath), "/"), ".git")
	baseURL := strings.TrimRight(c.inst.BaseURL, "/")

	out := make([]PRComment, 0, len(notes))
	for _, n := range notes {
		if n.System {
			continue
		}
		comment := PRComment{
			ID:        strconv.FormatInt(n.ID, 10),
			Author:    n.Author.Username,
			Body:      n.Body,
			CreatedAt: n.CreatedAt,
			UpdatedAt: n.UpdatedAt,
		}
		if baseURL != "" && cleaned != "" {
			comment.URL = fmt.Sprintf("%s/%s/-/merge_requests/%d#note_%d", baseURL, cleaned, number, n.ID)
		}
		if n.Position != nil {
			if n.Position.NewLine > 0 {
				comment.Path = glFirstNonEmpty(n.Position.NewPath, n.Position.OldPath)
				comment.Line = n.Position.NewLine
				comment.Side = "RIGHT"
			} else if n.Position.OldLine > 0 {
				comment.Path = glFirstNonEmpty(n.Position.OldPath, n.Position.NewPath)
				comment.Line = n.Position.OldLine
				comment.Side = "LEFT"
			} else if p := glFirstNonEmpty(n.Position.NewPath, n.Position.OldPath); p != "" {
				comment.Path = p
			}
		}
		out = append(out, comment)
	}
	return out, nil
}

// SubmitPullRequestReview submits an approval, change request, or review comment (plus optional inline comments)
// against a GitLab merge request.
func (c *GitLabClient) SubmitPullRequestReview(ctx context.Context, fullPath string, number int, req SubmitReviewRequest) (PRReviewResult, error) {
	encoded, err := encodeGitLabProjectPath(fullPath)
	if err != nil {
		return PRReviewResult{}, err
	}
	if number <= 0 {
		return PRReviewResult{}, errors.New("gitlab: merge request number must be positive")
	}

	event, err := normalizeReviewEvent(req.Event)
	if err != nil {
		return PRReviewResult{}, err
	}
	body := strings.TrimSpace(req.Body)
	if event != "APPROVE" && body == "" && len(req.Comments) == 0 {
		return PRReviewResult{}, fmt.Errorf("gitlab: review body or inline comments are required for %s", event)
	}
	for _, ic := range req.Comments {
		if strings.TrimSpace(ic.Path) == "" || ic.Line <= 0 || strings.TrimSpace(ic.Body) == "" {
			return PRReviewResult{}, errors.New("gitlab: inline review comment requires path, positive line, and body")
		}
	}

	res := PRReviewResult{
		State:    reviewEventToState(event),
		Body:     req.Body,
		Provider: ProviderGitLab,
	}

	cleaned := strings.TrimSuffix(strings.Trim(strings.TrimSpace(fullPath), "/"), ".git")
	baseURL := strings.TrimRight(c.inst.BaseURL, "/")
	if baseURL != "" && cleaned != "" {
		res.URL = fmt.Sprintf("%s/%s/-/merge_requests/%d", baseURL, cleaned, number)
	}

	if event == "APPROVE" {
		var approveResp struct {
			ID int64 `json:"id"`
		}
		approvePath := fmt.Sprintf("/projects/%s/merge_requests/%d/approve", encoded, number)
		if err := c.doJSON(ctx, http.MethodPost, approvePath, nil, nil, &approveResp); err != nil {
			return PRReviewResult{}, err
		}
		if approveResp.ID > 0 {
			res.ID = strconv.FormatInt(approveResp.ID, 10)
		}
	}

	if body != "" {
		noteBody := req.Body
		var note glNote
		notePath := fmt.Sprintf("/projects/%s/merge_requests/%d/notes", encoded, number)
		if err := c.doJSON(ctx, http.MethodPost, notePath, nil, map[string]string{"body": noteBody}, &note); err != nil {
			return PRReviewResult{}, err
		}
		if note.ID > 0 {
			if res.ID == "" {
				res.ID = strconv.FormatInt(note.ID, 10)
			}
			if baseURL != "" && cleaned != "" {
				res.URL = fmt.Sprintf("%s/%s/-/merge_requests/%d#note_%d", baseURL, cleaned, number, note.ID)
			}
		}
		if note.Author.Username != "" {
			res.Author = note.Author.Username
		}
		if note.CreatedAt != "" {
			res.SubmittedAt = note.CreatedAt
		}
	}

	if len(req.Comments) > 0 {
		var mrMeta glMergeRequest
		_ = c.doJSON(ctx, http.MethodGet, fmt.Sprintf("/projects/%s/merge_requests/%d", encoded, number), nil, nil, &mrMeta)

		discPath := fmt.Sprintf("/projects/%s/merge_requests/%d/discussions", encoded, number)
		notePath := fmt.Sprintf("/projects/%s/merge_requests/%d/notes", encoded, number)

		for _, ic := range req.Comments {
			side := strings.ToUpper(strings.TrimSpace(ic.Side))
			if side == "" {
				side = "RIGHT"
			}
			postedInline := false
			if mrMeta.DiffRefs != nil && mrMeta.DiffRefs.BaseSHA != "" && mrMeta.DiffRefs.HeadSHA != "" {
				startSHA := glFirstNonEmpty(mrMeta.DiffRefs.StartSHA, mrMeta.DiffRefs.BaseSHA)
				pos := map[string]any{
					"position_type": "text",
					"base_sha":      mrMeta.DiffRefs.BaseSHA,
					"start_sha":     startSHA,
					"head_sha":      mrMeta.DiffRefs.HeadSHA,
					"old_path":      ic.Path,
					"new_path":      ic.Path,
				}
				if side == "LEFT" {
					pos["old_line"] = ic.Line
				} else {
					pos["new_line"] = ic.Line
				}
				discPayload := map[string]any{
					"body":     ic.Body,
					"position": pos,
				}
				if err := c.doJSON(ctx, http.MethodPost, discPath, nil, discPayload, nil); err == nil {
					postedInline = true
				}
			}
			if !postedInline {
				fallbackBody := fmt.Sprintf("`%s:%d`\n\n%s", ic.Path, ic.Line, ic.Body)
				if err := c.doJSON(ctx, http.MethodPost, notePath, nil, map[string]string{"body": fallbackBody}, nil); err != nil {
					return PRReviewResult{}, err
				}
			}
		}
	}

	return res, nil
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
	if req.MergeWhenPipelineSucceeds {
		payload["merge_when_pipeline_succeeds"] = true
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
