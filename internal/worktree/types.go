package worktree

import "time"

// WorktreeInfo represents a single Git worktree linked to a repository.
type WorktreeInfo struct {
	ID            string    `json:"id"`
	Path          string    `json:"path"`
	Branch        string    `json:"branch"`
	HeadSHA       string    `json:"headSha"`
	IsMain        bool      `json:"isMain"`
	IsManaged     bool      `json:"isManaged"`
	IsDetached    bool      `json:"isDetached"`
	Locked        bool      `json:"locked"`
	Prunable      bool      `json:"prunable"`
	DirtyCount    int       `json:"dirtyCount"`
	Untracked     int       `json:"untracked"`
	Ahead         int       `json:"ahead"`
	Behind        int       `json:"behind"`
	LastCommitMsg string    `json:"lastCommitMsg,omitempty"`
	UpdatedAt     time.Time `json:"updatedAt,omitempty"`
}

// CreateRequest configures creation of a new isolated Git worktree sandbox.
type CreateRequest struct {
	Name       string `json:"name"`                 // human slug, e.g. "feature-auth" or "agent-qa"
	Branch     string `json:"branch,omitempty"`     // branch name (defaults to "agent/<name>")
	BaseRef    string `json:"baseRef,omitempty"`    // starting commit/branch (defaults to HEAD)
	Existing   bool   `json:"existing,omitempty"`   // checkout existing branch instead of creating a new one
	LayerID    string `json:"layerId,omitempty"`    // optional multi-repo layer target
}

// DiffSummary captures changed files and a bounded unified diff for a worktree.
type DiffSummary struct {
	Path         string   `json:"path"`
	Branch       string   `json:"branch"`
	ChangedFiles []string `json:"changedFiles"`
	Stat         string   `json:"stat"`
	Diff         string   `json:"diff"`
	Truncated    bool     `json:"truncated"`
}

// MergeResult reports the outcome of merging a worktree branch back into the main worktree.
type MergeResult struct {
	Merged       bool   `json:"merged"`
	SourceBranch string `json:"sourceBranch"`
	TargetBranch string `json:"targetBranch"`
	CommitSHA    string `json:"commitSha,omitempty"`
	Output       string `json:"output"`
	Message      string `json:"message"`
}

// ListResponse bundles all worktrees for a workspace repository.
type ListResponse struct {
	RepoPath  string         `json:"repoPath"`
	Worktrees []WorktreeInfo `json:"worktrees"`
	Managed   int            `json:"managedCount"`
	Dirty     int            `json:"dirtyCount"`
}
