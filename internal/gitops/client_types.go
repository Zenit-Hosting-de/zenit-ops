package gitops

// WorkingTreeStatus gives a full Git-client view of staged, unstaged, untracked, and conflicted files.
type WorkingTreeStatus struct {
	RepoPath       string       `json:"repoPath"`
	IsGitRepo      bool         `json:"isGitRepo"`
	Branch         string       `json:"branch"`
	HeadSHA        string       `json:"headSha,omitempty"`
	Upstream       string       `json:"upstream,omitempty"`
	Ahead          int          `json:"ahead"`
	Behind         int          `json:"behind"`
	Clean          bool         `json:"clean"`
	InProgressOp   string       `json:"inProgressOp,omitempty"` // "" | "merge" | "rebase" | "cherry-pick" | "revert"
	Staged         []FileChange `json:"staged"`
	Unstaged       []FileChange `json:"unstaged"`
	Untracked      []FileChange `json:"untracked"`
	Conflicted     []FileChange `json:"conflicted"`
	Files          []FileChange `json:"files"`
	LastCommitSubj string       `json:"lastCommitSubject,omitempty"`
}

// CommitRequest configures creating or amending a Git commit.
type CommitRequest struct {
	Message  string `json:"message"`
	Body     string `json:"body,omitempty"`
	Amend    bool   `json:"amend,omitempty"`
	StageAll bool   `json:"stageAll,omitempty"`
}

// CommitResult reports the outcome of a Git commit.
type CommitResult struct {
	OK      bool   `json:"ok"`
	SHA     string `json:"sha,omitempty"`
	Short   string `json:"short,omitempty"`
	Subject string `json:"subject,omitempty"`
	Output  string `json:"output,omitempty"`
	Error   string `json:"error,omitempty"`
}

// CommitLogEntry represents one commit in the Git commit history graph.
type CommitLogEntry struct {
	Hash         string   `json:"hash"`
	Short        string   `json:"short"`
	Parents      []string `json:"parents"`
	Author       string   `json:"author"`
	Email        string   `json:"email,omitempty"`
	Date         string   `json:"date"`
	RelativeDate string   `json:"relativeDate"`
	Subject      string   `json:"subject"`
	Body         string   `json:"body,omitempty"`
	Refs         []string `json:"refs"`
}

// CommitFileStat summarizes one file touched by a commit.
type CommitFileStat struct {
	Path      string `json:"path"`
	OldPath   string `json:"oldPath,omitempty"`
	Status    string `json:"status"` // "A" | "M" | "D" | "R" | "C"
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Binary    bool   `json:"binary,omitempty"`
}

// CommitDetail combines commit metadata, changed files, and unified diff.
type CommitDetail struct {
	Commit CommitLogEntry   `json:"commit"`
	Files  []CommitFileStat `json:"files"`
	Diff   string           `json:"diff"`
}

// ConflictDetail provides 3-way merge inputs (base/ours/theirs) and working-tree content
// for resolving a conflicted file.
type ConflictDetail struct {
	Path              string `json:"path"`
	Base              string `json:"base"`
	Ours              string `json:"ours"`
	Theirs            string `json:"theirs"`
	Working           string `json:"working"`
	HasBase           bool   `json:"hasBase"`
	HasOurs           bool   `json:"hasOurs"`
	HasTheirs         bool   `json:"hasTheirs"`
	InProgressOp      string `json:"inProgressOp,omitempty"`
	OursTheirsSwapped bool   `json:"oursTheirsSwapped,omitempty"` // true during rebase where stage :2: is upstream and :3: is the rebased commit
	OursLabel         string `json:"oursLabel,omitempty"`
	TheirsLabel       string `json:"theirsLabel,omitempty"`
	ConflictType      string `json:"conflictType,omitempty"` // "modify/modify" | "delete/modify" | "modify/delete" | "add/add" | "delete/delete"
}

// BlameLine represents a single annotated line from `git blame --line-porcelain`.
type BlameLine struct {
	LineNumber int    `json:"lineNumber"`
	OrigLine   int    `json:"origLine,omitempty"`
	Hash       string `json:"hash"`
	Short      string `json:"short"`
	Author     string `json:"author"`
	Email      string `json:"email,omitempty"`
	Date       string `json:"date,omitempty"`
	Summary    string `json:"summary,omitempty"`
	Content    string `json:"content"`
}

// LocalBranchInfo describes a local or remote-tracking branch for the Git Client UI.
type LocalBranchInfo struct {
	Name        string `json:"name"`
	FullRef     string `json:"fullRef"`
	Remote      bool   `json:"remote"`
	Current     bool   `json:"current"`
	Upstream    string `json:"upstream,omitempty"`
	TrackStatus string `json:"trackStatus,omitempty"` // e.g. "ahead 2", "behind 1", "gone"
	CommitSHA   string `json:"commitSha,omitempty"`
	CommitSubj  string `json:"commitSubject,omitempty"`
	CommitDate  string `json:"commitDate,omitempty"`
}

// StashEntry represents one entry from git stash list.
type StashEntry struct {
	Ref     string `json:"ref"`   // "stash@{0}"
	Index   int    `json:"index"` // 0
	Branch  string `json:"branch,omitempty"`
	Message string `json:"message"`
	Date    string `json:"date,omitempty"`
}

// RemoteEntry represents a configured Git remote (e.g. origin, upstream).
type RemoteEntry struct {
	Name     string `json:"name"`
	FetchURL string `json:"fetchUrl"`
	PushURL  string `json:"pushUrl"`
}

// SubmoduleEntry describes a Git submodule status entry.
type SubmoduleEntry struct {
	Path   string `json:"path"`
	SHA    string `json:"sha"`
	Status string `json:"status"` // "clean" | "uninitialized" | "modified" | "conflict"
	Desc   string `json:"desc,omitempty"`
}

// InitRepoRequest configures creating a new local Git repository.
type InitRepoRequest struct {
	ParentDir      string `json:"parentDir"`
	FolderName     string `json:"folderName"`
	DefaultBranch  string `json:"defaultBranch,omitempty"` // default "main"
	CreateReadme   bool   `json:"createReadme,omitempty"`
	GitignoreKind  string `json:"gitignoreKind,omitempty"` // "" | "node" | "go" | "python" | "generic"
	InitialCommit  bool   `json:"initialCommit,omitempty"`
	RemoteURL      string `json:"remoteUrl,omitempty"`
	AddAsWorkspace bool   `json:"addAsWorkspace,omitempty"`
}

// InitRepoResult reports the created local Git repository.
type InitRepoResult struct {
	OK          bool   `json:"ok"`
	RepoPath    string `json:"repoPath"`
	Branch      string `json:"branch"`
	WorkspaceID string `json:"workspaceId,omitempty"`
	Message     string `json:"message"`
	Error       string `json:"error,omitempty"`
}

// AdvancedCloneRequest configures full-featured Git cloning with auth & options.
type AdvancedCloneRequest struct {
	InstanceID     string `json:"instanceId,omitempty"`
	CloneURL       string `json:"cloneUrl"`
	TargetDir      string `json:"targetDir"`
	FolderName     string `json:"folderName,omitempty"`
	Branch         string `json:"branch,omitempty"`
	Depth          int    `json:"depth,omitempty"`
	Recursive      bool   `json:"recursive,omitempty"`
	UseTokenHTTPS  bool   `json:"useTokenHttps,omitempty"`
	AddAsWorkspace bool   `json:"addAsWorkspace,omitempty"`
	WorkspaceName  string `json:"workspaceName,omitempty"`
}
