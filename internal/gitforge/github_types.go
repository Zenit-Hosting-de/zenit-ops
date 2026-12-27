package gitforge

import (
	"encoding/json"
	"strconv"
	"strings"
)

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
