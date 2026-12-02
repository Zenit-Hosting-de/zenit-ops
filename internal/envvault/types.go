package envvault

// EnvVarEntry describes a single environment variable across .env.example, .env, process env, and MCP requirements.
// Raw secret values are NEVER exposed in MaskedValue or FileValues.
type EnvVarEntry struct {
	Key         string            `json:"key"`
	Status      string            `json:"status"` // "present", "missing", "empty", "process_only", "extra"
	MaskedValue string            `json:"maskedValue,omitempty"`
	FileValues  map[string]string `json:"fileValues,omitempty"` // per-file strictly masked values
	IsSecret    bool              `json:"isSecret"`
	Sources     []string          `json:"sources"`   // e.g. [".env.example", "mcp:github", "docker-compose.yml"]
	DefinedIn   []string          `json:"definedIn"` // e.g. [".env", "process"]
	DefaultHint string            `json:"defaultHint,omitempty"`
	RepoPath    string            `json:"repoPath"`
	LayerName   string            `json:"layerName,omitempty"`
}

// EnvFileSummary describes a discovered .env* file in a repository.
type EnvFileSummary struct {
	RelPath      string `json:"relPath"`
	RepoPath     string `json:"repoPath"`
	Exists       bool   `json:"exists"`
	IsExample    bool   `json:"isExample"`
	IsGitIgnored bool   `json:"isGitIgnored"`
	IsTracked    bool   `json:"isTracked"`
	KeyCount     int    `json:"keyCount"`
}

// SecretFinding flags a potential hardcoded secret in a Git-tracked file.
type SecretFinding struct {
	File     string `json:"file"`
	Line     int    `json:"line"`
	Rule     string `json:"rule"`
	Severity string `json:"severity"` // "high", "medium"
	Snippet  string `json:"snippet"`  // strictly redacted snippet
}

// VaultReport aggregates .env drift, MCP required env status, .gitignore hygiene, and secret leak scan results.
type VaultReport struct {
	WorkspaceID     string           `json:"workspaceId"`
	RepoPath        string           `json:"repoPath"`
	Files           []EnvFileSummary `json:"files"`
	Variables       []EnvVarEntry    `json:"variables"`
	SecretFindings  []SecretFinding  `json:"secretFindings"`
	ScanTruncated   bool             `json:"scanTruncated,omitempty"`
	GitIgnoreSafe   bool             `json:"gitIgnoreSafe"`
	MissingCount    int              `json:"missingCount"`
	EmptyCount      int              `json:"emptyCount"`
	PresentCount    int              `json:"presentCount"`
	HealthScore     int              `json:"healthScore"` // 0-100
	Recommendations []string         `json:"recommendations"`
	ClaudeProtected bool             `json:"claudeProtected"`
}

// SyncRequest asks EnvVault to non-destructively append missing keys into local .env.
type SyncRequest struct {
	TargetFile     string   `json:"targetFile,omitempty"`     // defaults to ".env"
	Keys           []string `json:"keys,omitempty"`           // empty => sync all missing keys
	EnsureGitIgnore bool    `json:"ensureGitIgnore,omitempty"`
}

// SyncResult reports what SyncMissing wrote safely.
type SyncResult struct {
	TargetFile       string   `json:"targetFile"`
	AddedKeys        []string `json:"addedKeys"`
	SkippedKeys      []string `json:"skippedKeys"`
	GitIgnoreUpdated bool     `json:"gitIgnoreUpdated"`
	Message          string   `json:"message"`
}

// SetVarRequest safely sets or updates a single variable in local .env (0600 permissions, never tracked).
type SetVarRequest struct {
	TargetFile string `json:"targetFile,omitempty"` // defaults to ".env"
	Key        string `json:"key"`
	Value      string `json:"value"`
}
