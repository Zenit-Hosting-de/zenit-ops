package gitforge

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// ProviderType identifies the Git forge platform.
type ProviderType string

const (
	ProviderGitHub ProviderType = "github"
	ProviderGitLab ProviderType = "gitlab"
)

// InstanceConfig represents a configured GitHub, GitHub Enterprise, GitLab, or custom self-hosted GitLab instance.
type InstanceConfig struct {
	ID                 string       `json:"id"`
	Name               string       `json:"name"`
	Provider           ProviderType `json:"provider"`                     // "github" | "gitlab"
	BaseURL            string       `json:"baseUrl"`                      // e.g. "https://github.com", "https://gitlab.com", "https://git.company.de"
	APIBaseURL         string       `json:"apiBaseUrl,omitempty"`         // auto-derived if empty (e.g. https://api.github.com or <baseUrl>/api/v4)
	Token              string       `json:"token,omitempty"`              // stored in forges.json (0600); stripped in public views
	TokenHint          string       `json:"tokenHint,omitempty"`          // masked preview e.g. "glpat-...9a2f"
	HasToken           bool         `json:"hasToken"`                     // true if a PAT is configured
	Username           string       `json:"username,omitempty"`           // optional cached username from TestConnection
	DefaultNamespace   string       `json:"defaultNamespace,omitempty"`   // optional default org/group
	InsecureSkipVerify bool         `json:"insecureSkipVerify,omitempty"` // allow self-signed TLS certs on private instances
	IsDefault          bool         `json:"isDefault,omitempty"`          // default instance for this provider
	CreatedAt          time.Time    `json:"createdAt"`
	UpdatedAt          time.Time    `json:"updatedAt"`

	// Unexported presence trackers populated by UnmarshalJSON so partial JSON updates
	// distinguish omitted fields from explicit zero-value updates ("" / false).
	defaultNamespaceSet   bool
	insecureSkipVerifySet bool
	isDefaultSet          bool
}

// UnmarshalJSON decodes InstanceConfig while recording whether optional zero-capable fields
// (defaultNamespace, insecureSkipVerify, isDefault) were explicitly present in the JSON payload.
func (c *InstanceConfig) UnmarshalJSON(data []byte) error {
	type instanceConfigAlias InstanceConfig
	var aux instanceConfigAlias
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	*c = InstanceConfig(aux)

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err == nil {
		for k := range raw {
			switch strings.ToLower(k) {
			case "defaultnamespace":
				c.defaultNamespaceSet = true
			case "insecureskipverify":
				c.insecureSkipVerifySet = true
			case "isdefault":
				c.isDefaultSet = true
			}
		}
	}
	return nil
}

// InstancePatch defines explicit pointer-based partial updates for Store.UpdatePatch.
type InstancePatch struct {
	Name               *string       `json:"name,omitempty"`
	Provider           *ProviderType `json:"provider,omitempty"`
	BaseURL            *string       `json:"baseUrl,omitempty"`
	APIBaseURL         *string       `json:"apiBaseUrl,omitempty"`
	Token              *string       `json:"token,omitempty"`
	Username           *string       `json:"username,omitempty"`
	DefaultNamespace   *string       `json:"defaultNamespace,omitempty"`
	InsecureSkipVerify *bool         `json:"insecureSkipVerify,omitempty"`
	IsDefault          *bool         `json:"isDefault,omitempty"`
}

// ConnectionTestResult reports the result of testing connectivity & authentication against a forge instance.
type ConnectionTestResult struct {
	OK          bool         `json:"ok"`
	InstanceID  string       `json:"instanceId"`
	Provider    ProviderType `json:"provider"`
	BaseURL     string       `json:"baseUrl"`
	Username    string       `json:"username,omitempty"`
	DisplayName string       `json:"displayName,omitempty"`
	Version     string       `json:"version,omitempty"`
	LatencyMs   int64        `json:"latencyMs"`
	AuthSource  string       `json:"authSource,omitempty"` // "pat", "gh-cli", "env", "anonymous"
	Error       string       `json:"error,omitempty"`
}

// ParsedRemote describes a parsed Git remote URL (SSH or HTTPS) for GitHub or GitLab (including nested subgroups).
type ParsedRemote struct {
	RawURL        string       `json:"rawUrl"`
	Host          string       `json:"host"`
	Scheme        string       `json:"scheme"`
	BaseURL       string       `json:"baseUrl"`
	ProviderGuess ProviderType `json:"providerGuess"` // "github" | "gitlab" | ""
	Owner         string       `json:"owner"`         // GitHub owner/org or GitLab full namespace path (e.g. "group/subgroup")
	Repo          string       `json:"repo"`          // repository name without .git
	FullPath      string       `json:"fullPath"`      // "owner/repo" or "group/subgroup/repo"
}

// DetectedForgeRepo binds a local workspace or layer directory to its detected Forge instance and remote repository.
type DetectedForgeRepo struct {
	LayerID      string       `json:"layerId,omitempty"`
	LayerName    string       `json:"layerName,omitempty"`
	RepoPath     string       `json:"repoPath"`
	Detected     bool         `json:"detected"`
	Provider     ProviderType `json:"provider,omitempty"`
	InstanceID   string       `json:"instanceId,omitempty"`
	InstanceName string       `json:"instanceName,omitempty"`
	BaseURL      string       `json:"baseUrl,omitempty"`
	Owner        string       `json:"owner,omitempty"`
	Repo         string       `json:"repo,omitempty"`
	FullPath     string       `json:"fullPath,omitempty"`
	RemoteURL    string       `json:"remoteUrl,omitempty"`
	WebURL       string       `json:"webUrl,omitempty"`
	HasAuth      bool         `json:"hasAuth"`
	Error        string       `json:"error,omitempty"`
}

// RemoteRepo represents a repository/project hosted on GitHub or GitLab.
type RemoteRepo struct {
	ID            string       `json:"id"`
	Provider      ProviderType `json:"provider"`
	InstanceID    string       `json:"instanceId"`
	Name          string       `json:"name"`
	FullPath      string       `json:"fullPath"`
	Description   string       `json:"description,omitempty"`
	Private       bool         `json:"private"`
	DefaultBranch string       `json:"defaultBranch,omitempty"`
	WebURL        string       `json:"webUrl"`
	CloneURL      string       `json:"cloneUrl"`
	SSHURL        string       `json:"sshUrl,omitempty"`
	Stars         int          `json:"stars"`
	OpenIssues    int          `json:"openIssues"`
	UpdatedAt     string       `json:"updatedAt,omitempty"`
}

// BranchInfo represents a remote branch on GitHub or GitLab.
type BranchInfo struct {
	Name      string `json:"name"`
	Protected bool   `json:"protected"`
	Default   bool   `json:"default,omitempty"`
	CommitSHA string `json:"commitSha,omitempty"`
}

// Issue represents a unified GitHub Issue or GitLab Issue.
type Issue struct {
	Number    int          `json:"number"`
	Title     string       `json:"title"`
	Body      string       `json:"body,omitempty"`
	State     string       `json:"state"` // "open" | "closed"
	Author    string       `json:"author,omitempty"`
	Labels    []string     `json:"labels"`
	Assignees []string     `json:"assignees,omitempty"`
	URL       string       `json:"url"`
	Provider  ProviderType `json:"provider"`
	CreatedAt string       `json:"createdAt,omitempty"`
	UpdatedAt string       `json:"updatedAt,omitempty"`
}

// CreateIssueRequest defines fields to create a new issue on GitHub or GitLab.
type CreateIssueRequest struct {
	Title     string   `json:"title"`
	Body      string   `json:"body,omitempty"`
	Labels    []string `json:"labels,omitempty"`
	Assignees []string `json:"assignees,omitempty"`
}

// PullRequest represents a unified GitHub Pull Request or GitLab Merge Request.
type PullRequest struct {
	Number       int          `json:"number"`
	Title        string       `json:"title"`
	Body         string       `json:"body,omitempty"`
	State        string       `json:"state"` // "open" | "closed" | "merged"
	Draft        bool         `json:"draft"`
	Author       string       `json:"author,omitempty"`
	SourceBranch string       `json:"sourceBranch"`
	TargetBranch string       `json:"targetBranch"`
	URL          string       `json:"url"`
	Mergeable    string       `json:"mergeable,omitempty"`
	Labels       []string     `json:"labels"`
	Provider     ProviderType `json:"provider"`
	Additions    int          `json:"additions,omitempty"`
	Deletions    int          `json:"deletions,omitempty"`
	ChangedFiles int          `json:"changedFiles,omitempty"`
	HeadSHA      string       `json:"headSha,omitempty"`
	BaseSHA      string       `json:"baseSha,omitempty"`
	CreatedAt    string       `json:"createdAt,omitempty"`
	UpdatedAt    string       `json:"updatedAt,omitempty"`
}

// CreatePRRequest defines fields to create a GitHub PR or GitLab MR.
type CreatePRRequest struct {
	Title        string `json:"title"`
	Body         string `json:"body,omitempty"`
	SourceBranch string `json:"sourceBranch"`
	TargetBranch string `json:"targetBranch,omitempty"`
	Draft        bool   `json:"draft,omitempty"`
}

// MergePRRequest defines merge options for a PR/MR.
type MergePRRequest struct {
	Method                    string `json:"method,omitempty"` // "merge" | "squash" | "rebase"
	CommitMessage             string `json:"commitMessage,omitempty"`
	DeleteBranch              bool   `json:"deleteBranch,omitempty"`
	MergeWhenPipelineSucceeds bool   `json:"mergeWhenPipelineSucceeds,omitempty"`
}

// PRFileDiff describes one changed file within a Pull Request or Merge Request.
type PRFileDiff struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath,omitempty"`
	Status    string `json:"status"` // "added" | "modified" | "removed" | "renamed"
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Changes   int    `json:"changes,omitempty"`
	Patch     string `json:"patch,omitempty"`
	Binary    bool   `json:"binary,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

// PRComment represents a general or inline review comment on a PR/MR.
type PRComment struct {
	ID        string `json:"id"`
	Author    string `json:"author,omitempty"`
	Body      string `json:"body"`
	Path      string `json:"path,omitempty"`
	Line      int    `json:"line,omitempty"`
	Side      string `json:"side,omitempty"` // "LEFT" | "RIGHT"
	URL       string `json:"url,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	UpdatedAt string `json:"updatedAt,omitempty"`
}

// ReviewInlineComment defines a single inline file/line comment attached to a PR/MR review.
type ReviewInlineComment struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Side string `json:"side,omitempty"` // "RIGHT" (default) | "LEFT"
	Body string `json:"body"`
}

// SubmitReviewRequest configures submitting a formal PR/MR review.
type SubmitReviewRequest struct {
	Event    string                `json:"event"` // "APPROVE" | "REQUEST_CHANGES" | "COMMENT"
	Body     string                `json:"body,omitempty"`
	Comments []ReviewInlineComment `json:"comments,omitempty"`
}

// PRReviewResult reports the outcome of submitting a PR/MR review.
type PRReviewResult struct {
	ID          string       `json:"id,omitempty"`
	State       string       `json:"state"` // "APPROVED" | "CHANGES_REQUESTED" | "COMMENTED"
	Author      string       `json:"author,omitempty"`
	Body        string       `json:"body,omitempty"`
	URL         string       `json:"url,omitempty"`
	Provider    ProviderType `json:"provider"`
	SubmittedAt string       `json:"submittedAt,omitempty"`
}

// CIPipeline represents a unified GitHub Actions Workflow Run or GitLab CI Pipeline.
type CIPipeline struct {
	ID         string       `json:"id"`
	Name       string       `json:"name"`
	Ref        string       `json:"ref"`
	SHA        string       `json:"sha,omitempty"`
	Status     string       `json:"status"`     // "running" | "pending" | "success" | "failed" | "canceled" | "skipped"
	Conclusion string       `json:"conclusion"` // raw provider conclusion
	URL        string       `json:"url"`
	Provider   ProviderType `json:"provider"`
	CreatedAt  string       `json:"createdAt,omitempty"`
	UpdatedAt  string       `json:"updatedAt,omitempty"`
	Jobs       []CIJob      `json:"jobs,omitempty"`
}

// CIJob represents an individual job within a GitHub Actions run or GitLab CI pipeline.
type CIJob struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Stage      string `json:"stage,omitempty"`
	Status     string `json:"status"`
	Conclusion string `json:"conclusion,omitempty"`
	URL        string `json:"url,omitempty"`
}

// CIJobLog holds the retrieved log tail for an individual CI job.
type CIJobLog struct {
	JobID     string       `json:"jobId"`
	JobName   string       `json:"jobName,omitempty"`
	Stage     string       `json:"stage,omitempty"`
	Status    string       `json:"status,omitempty"`
	Log       string       `json:"log"`
	Truncated bool         `json:"truncated,omitempty"`
	Provider  ProviderType `json:"provider"`
}

// Release represents a unified GitHub Release or GitLab Release.
type Release struct {
	ID          string       `json:"id,omitempty"`
	TagName     string       `json:"tagName"`
	Name        string       `json:"name"`
	Body        string       `json:"body,omitempty"`
	Draft       bool         `json:"draft,omitempty"`
	Prerelease  bool         `json:"prerelease,omitempty"`
	URL         string       `json:"url"`
	Provider    ProviderType `json:"provider"`
	PublishedAt string       `json:"publishedAt,omitempty"`
}

// CreateReleaseRequest defines fields to create a release on GitHub or GitLab.
type CreateReleaseRequest struct {
	TagName    string `json:"tagName"`
	TargetRef  string `json:"targetRef,omitempty"`
	Name       string `json:"name"`
	Body       string `json:"body,omitempty"`
	Draft      bool   `json:"draft,omitempty"`
	Prerelease bool   `json:"prerelease,omitempty"`
}

// CloneResult reports the outcome of cloning a remote forge repository.
type CloneResult struct {
	RepoPath string `json:"repoPath"`
	FullPath string `json:"fullPath"`
	CloneURL string `json:"cloneUrl"`
	Branch   string `json:"branch,omitempty"`
	Message  string `json:"message"`
}

// ReviewClient defines PR/MR review, diff, comment, issue-state, and CI job control operations
// implemented by both GitHubClient and GitLabClient.
type ReviewClient interface {
	GetPullRequest(ctx context.Context, fullPath string, number int) (PullRequest, error)
	ListPullRequestFiles(ctx context.Context, fullPath string, number int) ([]PRFileDiff, error)
	ListPullRequestComments(ctx context.Context, fullPath string, number int) ([]PRComment, error)
	SubmitPullRequestReview(ctx context.Context, fullPath string, number int, req SubmitReviewRequest) (PRReviewResult, error)
	UpdateIssueState(ctx context.Context, fullPath string, number int, state string) (Issue, error)
	GetPipelineJobLog(ctx context.Context, fullPath, jobID string) (CIJobLog, error)
	CancelPipeline(ctx context.Context, fullPath, pipelineID string) error
}

// Client defines the unified operations implemented by both GitHubClient and GitLabClient.
type Client interface {
	Provider() ProviderType
	Instance() InstanceConfig
	TestConnection(ctx context.Context) ConnectionTestResult
	ListRepos(ctx context.Context, search string, limit int) ([]RemoteRepo, error)
	ListBranches(ctx context.Context, fullPath string, limit int) ([]BranchInfo, error)
	ListIssues(ctx context.Context, fullPath, state string, limit int) ([]Issue, error)
	CreateIssue(ctx context.Context, fullPath string, req CreateIssueRequest) (Issue, error)
	CommentIssue(ctx context.Context, fullPath string, number int, body string) error
	ListPullRequests(ctx context.Context, fullPath, state string, limit int) ([]PullRequest, error)
	CreatePullRequest(ctx context.Context, fullPath string, req CreatePRRequest) (PullRequest, error)
	MergePullRequest(ctx context.Context, fullPath string, number int, req MergePRRequest) error
	CommentPullRequest(ctx context.Context, fullPath string, number int, body string) error
	ListPipelines(ctx context.Context, fullPath string, limit int) ([]CIPipeline, error)
	GetPipelineFailedLog(ctx context.Context, fullPath, pipelineID string) (string, error)
	RetryPipeline(ctx context.Context, fullPath, pipelineID string) error
	ListReleases(ctx context.Context, fullPath string, limit int) ([]Release, error)
	CreateRelease(ctx context.Context, fullPath string, req CreateReleaseRequest) (Release, error)
	ReviewClient
}
