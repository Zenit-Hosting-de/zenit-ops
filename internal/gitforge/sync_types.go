package gitforge

import "github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"

// GitSyncStatus describes the local Git repository state together with its detected
// GitHub/GitLab instance and authentication readiness.
type GitSyncStatus struct {
	RepoPath      string       `json:"repoPath"`
	IsGitRepo     bool         `json:"isGitRepo"`
	Branch        string       `json:"branch"`
	Upstream      string       `json:"upstream,omitempty"`
	Ahead         int          `json:"ahead"`
	Behind        int          `json:"behind"`
	Clean         bool         `json:"clean"`
	DirtyCount    int          `json:"dirtyCount"`
	RemoteName    string       `json:"remoteName,omitempty"`
	RemoteURL     string       `json:"remoteUrl,omitempty"`
	Detected      bool         `json:"detected"`
	Provider      ProviderType `json:"provider,omitempty"`
	InstanceID    string       `json:"instanceId,omitempty"`
	InstanceName  string       `json:"instanceName,omitempty"`
	BaseURL       string       `json:"baseUrl,omitempty"`
	FullPath      string       `json:"fullPath,omitempty"`
	WebURL        string       `json:"webUrl,omitempty"`
	HasToken      bool         `json:"hasToken"`
	AuthMode      string       `json:"authMode,omitempty"` // "pat-https" | "pat-https-fallback" | "ssh" | "anonymous"
	LocalBranches []string     `json:"localBranches"`
	LocalTags     []string     `json:"localTags"`
	LatestTag     string       `json:"latestTag,omitempty"`
	Error         string       `json:"error,omitempty"`
}

// GitFetchRequest configures a token-authenticated git fetch operation.
type GitFetchRequest struct {
	InstanceID    string `json:"instanceId,omitempty"`
	Remote        string `json:"remote,omitempty"`
	Prune         bool   `json:"prune,omitempty"`
	Tags          bool   `json:"tags,omitempty"`
	UseTokenHTTPS bool   `json:"useTokenHttps,omitempty"`
}

// GitPullRequest configures a token-authenticated git pull operation.
type GitPullRequest struct {
	InstanceID    string `json:"instanceId,omitempty"`
	Remote        string `json:"remote,omitempty"`
	Branch        string `json:"branch,omitempty"`
	Rebase        bool   `json:"rebase,omitempty"`
	Autostash     bool   `json:"autostash,omitempty"`
	UseTokenHTTPS bool   `json:"useTokenHttps,omitempty"`
}

// GitPushRequest configures a token-authenticated git push operation.
type GitPushRequest struct {
	InstanceID     string `json:"instanceId,omitempty"`
	Remote         string `json:"remote,omitempty"`
	Branch         string `json:"branch,omitempty"`
	CommitMessage  string `json:"commitMessage,omitempty"` // optional: stage & commit dirty changes before pushing
	SetUpstream    bool   `json:"setUpstream,omitempty"`
	PushTags       bool   `json:"pushTags,omitempty"`
	ForceWithLease bool   `json:"forceWithLease,omitempty"`
	UseTokenHTTPS  bool   `json:"useTokenHttps,omitempty"`
}

// SwitchBranchRequest configures switching to or creating a local Git branch.
type SwitchBranchRequest struct {
	Branch     string `json:"branch"`
	Create     bool   `json:"create,omitempty"`
	StartPoint string `json:"startPoint,omitempty"`
}

// GitSyncResult reports the outcome of a fetch, pull, push, or branch switch command.
type GitSyncResult struct {
	OK         bool   `json:"ok"`
	Operation  string `json:"operation"` // "fetch" | "pull" | "push" | "switch_branch"
	Branch     string `json:"branch,omitempty"`
	Remote     string `json:"remote,omitempty"`
	CommitSHA  string `json:"commitSha,omitempty"`
	AuthUsed   string `json:"authUsed,omitempty"` // "pat-https" | "pat-https-override" | "ssh" | "anonymous"
	InstanceID string `json:"instanceId,omitempty"`
	Output     string `json:"output,omitempty"`
	Error      string `json:"error,omitempty"`
}

// CreateTagRequest configures creating and optionally pushing a Git tag.
type CreateTagRequest struct {
	InstanceID    string `json:"instanceId,omitempty"`
	TagName       string `json:"tagName"`
	TargetRef     string `json:"targetRef,omitempty"`
	Message       string `json:"message,omitempty"`
	Annotated     bool   `json:"annotated,omitempty"`
	Push          bool   `json:"push,omitempty"`
	UseTokenHTTPS bool   `json:"useTokenHttps,omitempty"`
}

// TagResult reports the outcome of creating and/or pushing a Git tag.
type TagResult struct {
	OK        bool   `json:"ok"`
	TagName   string `json:"tagName"`
	TargetRef string `json:"targetRef,omitempty"`
	CommitSHA string `json:"commitSha,omitempty"`
	Annotated bool   `json:"annotated"`
	Pushed    bool   `json:"pushed"`
	AuthUsed  string `json:"authUsed,omitempty"`
	Output    string `json:"output,omitempty"`
	Error     string `json:"error,omitempty"`
}

// VersionBumpOptions presents SemVer suggestions derived from commits since the last tag.
type VersionBumpOptions struct {
	LatestTag   string `json:"latestTag"`
	Recommended string `json:"recommended"`
	Patch       string `json:"patch"`
	Minor       string `json:"minor"`
	Major       string `json:"major"`
	Prerelease  string `json:"prerelease"`
	Reason      string `json:"reason"`
}

// ChangelogRequest configures changelog generation from Git history.
type ChangelogRequest struct {
	InstanceID    string `json:"instanceId,omitempty"`
	FromTag       string `json:"fromTag,omitempty"`
	NextTag       string `json:"nextTag,omitempty"`
	Bump          string `json:"bump,omitempty"` // "" | "patch" | "minor" | "major" | "prerelease"
	RepoName      string `json:"repoName,omitempty"`
	FetchTags     bool   `json:"fetchTags,omitempty"`
	UseTokenHTTPS bool   `json:"useTokenHttps,omitempty"`
	MaxCommits    int    `json:"maxCommits,omitempty"`
}

// ChangelogResult holds generated Conventional-Commits changelog data and bump suggestions.
type ChangelogResult struct {
	RepoPath          string              `json:"repoPath"`
	RepoName          string              `json:"repoName"`
	LatestTag         string              `json:"latestTag"`
	NextTag           string              `json:"nextTag"`
	Tags              []string            `json:"tags"`
	BumpOptions       VersionBumpOptions  `json:"bumpOptions"`
	Commits           []gitops.CommitInfo `json:"commits"`
	CompareURL        string              `json:"compareUrl,omitempty"`
	Markdown          string              `json:"markdown"`
	HasChangelogFile  bool                `json:"hasChangelogFile"`
	ChangelogFilePath string              `json:"changelogFilePath,omitempty"`
	ExistingChangelog string              `json:"existingChangelog,omitempty"`
	BreakingCount     int                 `json:"breakingCount"`
	FeatureCount      int                 `json:"featureCount"`
	FixCount          int                 `json:"fixCount"`
	Detected          DetectedForgeRepo   `json:"detected"`
}

// PublishReleaseRequest configures the full 1-click end-to-end release pipeline.
type PublishReleaseRequest struct {
	InstanceID          string `json:"instanceId,omitempty"`
	Repo                string `json:"repo,omitempty"`
	TagName             string `json:"tagName"`
	TargetRef           string `json:"targetRef,omitempty"`
	Name                string `json:"name,omitempty"`
	Body                string `json:"body,omitempty"`
	Draft               bool   `json:"draft,omitempty"`
	Prerelease          bool   `json:"prerelease,omitempty"`
	WriteChangelogFile  bool   `json:"writeChangelogFile,omitempty"`
	CommitChangelog     bool   `json:"commitChangelog,omitempty"`
	CommitMessage       string `json:"commitMessage,omitempty"`
	PushBranch          bool   `json:"pushBranch,omitempty"`
	CreateTag           bool   `json:"createTag,omitempty"`
	TagMessage          string `json:"tagMessage,omitempty"`
	PushTag             bool   `json:"pushTag,omitempty"`
	PublishForgeRelease bool   `json:"publishForgeRelease,omitempty"`
	UseTokenHTTPS       bool   `json:"useTokenHttps,omitempty"`
}

// ReleaseStepStatus captures the outcome of one discrete step in PublishRelease.
type ReleaseStepStatus struct {
	Step    string `json:"step"`   // "changelog" | "commit" | "push_branch" | "create_tag" | "push_tag" | "forge_release"
	Status  string `json:"status"` // "ok" | "skipped" | "failed"
	Message string `json:"message"`
}

// PublishReleaseResult reports the full outcome of an end-to-end release run.
type PublishReleaseResult struct {
	OK               bool                `json:"ok"`
	TagName          string              `json:"tagName"`
	ReleaseName      string              `json:"releaseName"`
	Branch           string              `json:"branch,omitempty"`
	CommitSHA        string              `json:"commitSha,omitempty"`
	ChangelogWritten bool                `json:"changelogWritten"`
	PushedBranch     bool                `json:"pushedBranch"`
	CreatedTag       bool                `json:"createdTag"`
	PushedTag        bool                `json:"pushedTag"`
	AuthUsed         string              `json:"authUsed,omitempty"`
	Release          *Release            `json:"release,omitempty"`
	WebURL           string              `json:"webUrl,omitempty"`
	Steps            []ReleaseStepStatus `json:"steps"`
	Error            string              `json:"error,omitempty"`
}
