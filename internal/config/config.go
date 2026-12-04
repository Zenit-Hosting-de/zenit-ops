package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// LayerConfig defines an architectural layer (often its own Git repository with its own agent)
// within a multi-repo workspace/solution.
type LayerConfig struct {
	ID                          string   `json:"id"`
	Name                        string   `json:"name"`
	Role                        string   `json:"role,omitempty"` // backend, frontend, daemon, worker, ui-lib, infra, service
	RolePrompt                  string   `json:"rolePrompt,omitempty"`
	AgentProfile                string   `json:"agentProfile,omitempty"` // optional .agent/agents/<name>.md reference
	Access                      string   `json:"access,omitempty"`       // read-only, workspace-write, worktree-write
	Path                        string   `json:"path"`
	Provider                    string   `json:"provider,omitempty"`
	Model                       string   `json:"model,omitempty"`
	Effort                      string   `json:"effort,omitempty"` // low, medium, high, xhigh
	RetryModel                  string   `json:"retryModel,omitempty"`
	PostHook                    string   `json:"postHook,omitempty"`
	ContractFile                string   `json:"contractFile,omitempty"`
	WatchPatterns               []string `json:"watchPatterns,omitempty"`
	TriggerOnlyOnContractChange bool     `json:"triggerOnlyOnContractChange,omitempty"`
	UseWorktree                 bool     `json:"useWorktree,omitempty"`
	SSHGroups                   []string `json:"sshGroups,omitempty"`
	Triggers                    []string `json:"triggers"`
	DependsOn                   []string `json:"dependsOn,omitempty"` // explicit upstream dependencies (Fan-In barrier)
	CanRequest                  []string `json:"canRequest"`
	RequireApproval             bool     `json:"requireApproval"`
	AutoBranchPrefix            string   `json:"autoBranchPrefix,omitempty"`
	MaxHops                     int      `json:"maxHops"`
	TimeoutSec                  int      `json:"timeoutSec,omitempty"`
	MaxTokens                   int64    `json:"maxTokens,omitempty"`
}

// Workspace represents a managed local Git repository or multi-repo project.
type Workspace struct {
	ID              string        `json:"id"`
	Name            string        `json:"name"`
	Path            string        `json:"path"`
	Group           string        `json:"group"`
	Description     string        `json:"description,omitempty"`
	Tags            []string      `json:"tags,omitempty"`
	Pinned          bool          `json:"pinned,omitempty"`
	Archived        bool          `json:"archived,omitempty"`
	DefaultProvider string        `json:"defaultProvider"`
	CreatedAt       time.Time     `json:"createdAt"`
	UpdatedAt       time.Time     `json:"updatedAt,omitempty"`
	HasHarness          bool          `json:"hasHarness"`
	HasAgentDir         bool          `json:"hasAgentDir"`
	HasClaudeDir        bool          `json:"hasClaudeDir"`
	NeedsAgentMigration bool          `json:"needsAgentMigration"`
	SSHGroups           []string      `json:"sshGroups,omitempty"`
	Layers              []LayerConfig `json:"layers"`
	Policy              *PolicyConfig `json:"policy,omitempty"`
}

// CustomProviderConfig defines a user-configurable CLI agent provider.
type CustomProviderConfig struct {
	Label               string            `json:"label"`
	Command             string            `json:"command"`
	Args                []string          `json:"args"`
	NonInteractiveFlags []string          `json:"nonInteractiveFlags"`
	Env                 map[string]string `json:"env,omitempty"`
}

// BudgetLimit defines daily/weekly token & cost thresholds for a provider.
type BudgetLimit struct {
	DailyTokenLimit  int64   `json:"dailyTokenLimit"`
	WeeklyTokenLimit int64   `json:"weeklyTokenLimit"`
	DailyCostUSD     float64 `json:"dailyCostUsd"`
	WeeklyCostUSD    float64 `json:"weeklyCostUsd"`
	AutoPauseAt95    bool    `json:"autoPauseAt95"`
}

// Config is the central persisted configuration (~/.zenit-ops/config.json).
type Config struct {
	Workspaces             []Workspace            `json:"workspaces"`
	DefaultProvider        string                 `json:"defaultProvider"`
	CustomProvider         CustomProviderConfig   `json:"customProvider"`
	Budgets                map[string]BudgetLimit `json:"budgets"`
	K8sProtectedNamespaces []string               `json:"k8sProtectedNamespaces,omitempty"`
}

// Store provides thread-safe access and persistence for Config.
type Store struct {
	mu      sync.RWMutex
	dataDir string
	cfgPath string
	cfg     Config
}

// DefaultDataDir resolves ~/.zenit-ops (or ZENIT_OPS_HOME if set).
func DefaultDataDir() (string, error) {
	if custom := strings.TrimSpace(os.Getenv("ZENIT_OPS_HOME")); custom != "" {
		return custom, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".zenit-ops"), nil
}

// NewStore opens or initializes the configuration store inside dataDir.
func NewStore(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}
	s := &Store{
		dataDir: dataDir,
		cfgPath: filepath.Join(dataDir, "config.json"),
		cfg:     defaultConfig(),
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func defaultConfig() Config {
	return Config{
		Workspaces:      []Workspace{},
		DefaultProvider: "claude-code",
		CustomProvider: CustomProviderConfig{
			Label:               "Custom CLI",
			Command:             "",
			Args:                []string{},
			NonInteractiveFlags: []string{},
		},
		Budgets: map[string]BudgetLimit{
			"antigravity": {DailyTokenLimit: 2_000_000, WeeklyTokenLimit: 10_000_000, DailyCostUSD: 25, WeeklyCostUSD: 120, AutoPauseAt95: false},
			"claude-code": {DailyTokenLimit: 2_000_000, WeeklyTokenLimit: 10_000_000, DailyCostUSD: 30, WeeklyCostUSD: 150, AutoPauseAt95: true},
			"codex":       {DailyTokenLimit: 2_000_000, WeeklyTokenLimit: 10_000_000, DailyCostUSD: 25, WeeklyCostUSD: 120, AutoPauseAt95: true},
			"gemini-cli":  {DailyTokenLimit: 3_000_000, WeeklyTokenLimit: 15_000_000, DailyCostUSD: 20, WeeklyCostUSD: 100, AutoPauseAt95: false},
			"custom":      {DailyTokenLimit: 1_000_000, WeeklyTokenLimit: 5_000_000, DailyCostUSD: 20, WeeklyCostUSD: 100, AutoPauseAt95: false},
		},
	}
}

// DataDir returns the base directory (~/.zenit-ops).
func (s *Store) DataDir() string {
	return s.dataDir
}

func (s *Store) load() error {
	raw, err := os.ReadFile(s.cfgPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s.saveLocked()
		}
		return err
	}
	var loaded Config
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return fmt.Errorf("parse config.json: %w", err)
	}
	if loaded.Workspaces == nil {
		loaded.Workspaces = []Workspace{}
	}
	if loaded.DefaultProvider == "" {
		loaded.DefaultProvider = "claude-code"
	}
	if loaded.Budgets == nil {
		loaded.Budgets = defaultConfig().Budgets
	}
	s.cfg = loaded
	return nil
}

func (s *Store) saveLocked() error {
	raw, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.cfgPath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	tmpFile, err := os.CreateTemp(dir, "config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod temp config file: %w", err)
	}
	if _, err := tmpFile.Write(raw); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp config file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp config file: %w", err)
	}
	if err := os.Rename(tmpPath, s.cfgPath); err != nil {
		return fmt.Errorf("rename config file: %w", err)
	}
	cleanup = false
	return nil
}

// Snapshot returns a copy of the current configuration with live workspace metadata.
func (s *Store) Snapshot() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()

	cp := s.cfg
	cp.Workspaces = make([]Workspace, len(s.cfg.Workspaces))
	for i, ws := range s.cfg.Workspaces {
		cp.Workspaces[i] = enrichWorkspace(ws)
	}
	cp.Budgets = make(map[string]BudgetLimit, len(s.cfg.Budgets))
	for k, v := range s.cfg.Budgets {
		cp.Budgets[k] = v
	}
	if len(s.cfg.K8sProtectedNamespaces) > 0 {
		cp.K8sProtectedNamespaces = append([]string(nil), s.cfg.K8sProtectedNamespaces...)
	}
	return cp
}

// ListWorkspaces returns all configured workspaces with live harness/claude markers.
func (s *Store) ListWorkspaces() []Workspace {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Workspace, len(s.cfg.Workspaces))
	for i, ws := range s.cfg.Workspaces {
		out[i] = enrichWorkspace(ws)
	}
	return out
}

// GetWorkspace returns a single workspace by ID.
func (s *Store) GetWorkspace(id string) (Workspace, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ws := range s.cfg.Workspaces {
		if ws.ID == id {
			return enrichWorkspace(ws), true
		}
	}
	return Workspace{}, false
}

// AddWorkspace validates and adds a local directory as a workspace.
func (s *Store) AddWorkspace(name, rawPath, group, defaultProvider string) (Workspace, error) {
	rawPath = strings.TrimSpace(rawPath)
	if rawPath == "" {
		return Workspace{}, errors.New("workspace path is required")
	}
	absPath, err := filepath.Abs(expandHome(rawPath))
	if err != nil {
		return Workspace{}, fmt.Errorf("invalid path: %w", err)
	}
	if IsProtectedPath(absPath) {
		return Workspace{}, ErrProtectedPath
	}
	if resolved, evalErr := filepath.EvalSymlinks(absPath); evalErr == nil && IsProtectedPath(resolved) {
		return Workspace{}, ErrProtectedPath
	}
	info, err := os.Stat(absPath)
	if err != nil {
		return Workspace{}, fmt.Errorf("path not accessible: %w", err)
	}
	if !info.IsDir() {
		return Workspace{}, errors.New("workspace path must be a directory")
	}

	name = strings.TrimSpace(name)
	if name == "" {
		name = filepath.Base(absPath)
	}
	group = strings.TrimSpace(group)
	if group == "" {
		group = "Default"
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	for _, existing := range s.cfg.Workspaces {
		if filepath.Clean(existing.Path) == filepath.Clean(absPath) {
			return Workspace{}, fmt.Errorf("workspace already exists for path %s", absPath)
		}
	}

	if defaultProvider == "" {
		defaultProvider = s.cfg.DefaultProvider
	}

	ws := Workspace{
		ID:              newID("ws"),
		Name:            name,
		Path:            absPath,
		Group:           group,
		DefaultProvider: defaultProvider,
		CreatedAt:       time.Now().UTC(),
	}
	s.cfg.Workspaces = append(s.cfg.Workspaces, ws)
	if err := s.saveLocked(); err != nil {
		return Workspace{}, err
	}
	return enrichWorkspace(ws), nil
}

// UpdateWorkspace updates mutable workspace fields (name, group, defaultProvider).
func (s *Store) UpdateWorkspace(id, name, group, defaultProvider string) (Workspace, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.cfg.Workspaces {
		if s.cfg.Workspaces[i].ID == id {
			if strings.TrimSpace(name) != "" {
				s.cfg.Workspaces[i].Name = strings.TrimSpace(name)
			}
			if strings.TrimSpace(group) != "" {
				s.cfg.Workspaces[i].Group = strings.TrimSpace(group)
			}
			if strings.TrimSpace(defaultProvider) != "" {
				s.cfg.Workspaces[i].DefaultProvider = strings.TrimSpace(defaultProvider)
			}
			if err := s.saveLocked(); err != nil {
				return Workspace{}, err
			}
			return enrichWorkspace(s.cfg.Workspaces[i]), nil
		}
	}
	return Workspace{}, errors.New("workspace not found")
}

// DeleteWorkspace removes a workspace from config (does NOT delete files on disk).
func (s *Store) DeleteWorkspace(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, ws := range s.cfg.Workspaces {
		if ws.ID == id {
			idx = i
			break
		}
	}
	if idx == -1 {
		return errors.New("workspace not found")
	}
	s.cfg.Workspaces = append(s.cfg.Workspaces[:idx], s.cfg.Workspaces[idx+1:]...)
	return s.saveLocked()
}

// SetDefaultProvider updates the global default provider.
func (s *Store) SetDefaultProvider(provider string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.DefaultProvider = strings.TrimSpace(provider)
	return s.saveLocked()
}

// SetCustomProvider updates the custom CLI provider configuration.
func (s *Store) SetCustomProvider(cp CustomProviderConfig) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.CustomProvider = cp
	return s.saveLocked()
}

// SetBudget updates the daily/weekly budget settings for a provider.
func (s *Store) SetBudget(provider string, limit BudgetLimit) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cfg.Budgets == nil {
		s.cfg.Budgets = make(map[string]BudgetLimit)
	}
	s.cfg.Budgets[provider] = limit
	return s.saveLocked()
}

// GetBudget returns the configured budget limit for a provider.
func (s *Store) GetBudget(provider string) BudgetLimit {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if b, ok := s.cfg.Budgets[provider]; ok {
		return b
	}
	return BudgetLimit{
		DailyTokenLimit:  2_000_000,
		WeeklyTokenLimit: 10_000_000,
		DailyCostUSD:     25,
		WeeklyCostUSD:    120,
	}
}

// GetK8sProtectedNamespaces returns the user-configured additional protected Kubernetes namespaces.
func (s *Store) GetK8sProtectedNamespaces() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if len(s.cfg.K8sProtectedNamespaces) == 0 {
		return []string{}
	}
	out := make([]string, len(s.cfg.K8sProtectedNamespaces))
	copy(out, s.cfg.K8sProtectedNamespaces)
	return out
}

// SetK8sProtectedNamespaces updates the persisted list of additional protected Kubernetes namespaces.
func (s *Store) SetK8sProtectedNamespaces(namespaces []string) error {
	cleaned := make([]string, 0, len(namespaces))
	seen := make(map[string]bool, len(namespaces))
	for _, raw := range namespaces {
		ns := strings.ToLower(strings.TrimSpace(raw))
		if ns == "" || seen[ns] {
			continue
		}
		seen[ns] = true
		cleaned = append(cleaned, ns)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.K8sProtectedNamespaces = cleaned
	return s.saveLocked()
}

// GetLayers returns the configured pipeline layers for a workspace.
func (s *Store) GetLayers(workspaceID string) ([]LayerConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ws := range s.cfg.Workspaces {
		if ws.ID == workspaceID {
			out := make([]LayerConfig, len(ws.Layers))
			copy(out, ws.Layers)
			return out, nil
		}
	}
	return nil, errors.New("workspace not found")
}

// SetLayers validates and persists the pipeline layer graph for a workspace.
func (s *Store) SetLayers(workspaceID string, layers []LayerConfig) ([]LayerConfig, error) {
	seen := make(map[string]bool)
	normalized := make([]LayerConfig, 0, len(layers))
	for _, l := range layers {
		l.ID = strings.TrimSpace(l.ID)
		if l.ID == "" {
			return nil, errors.New("layer id is required")
		}
		if seen[l.ID] {
			return nil, fmt.Errorf("duplicate layer id: %s", l.ID)
		}
		seen[l.ID] = true

		l.Name = strings.TrimSpace(l.Name)
		if l.Name == "" {
			l.Name = l.ID
		}
		l.Role = strings.TrimSpace(l.Role)
		l.RolePrompt = strings.TrimSpace(l.RolePrompt)
		l.Path = strings.TrimSpace(l.Path)
		if l.Path != "" {
			l.Path = expandHome(l.Path)
		}
		l.Provider = strings.TrimSpace(l.Provider)
		l.Model = strings.TrimSpace(l.Model)
		l.Effort = strings.TrimSpace(l.Effort)
		l.RetryModel = strings.TrimSpace(l.RetryModel)
		l.PostHook = strings.TrimSpace(l.PostHook)
		l.ContractFile = strings.TrimSpace(l.ContractFile)
		l.AutoBranchPrefix = strings.TrimSpace(l.AutoBranchPrefix)
		l.AgentProfile = strings.TrimSpace(l.AgentProfile)
		l.Access = strings.TrimSpace(l.Access)
		if IsProtectedPath(l.ContractFile) || IsProtectedPath(l.Path) {
			return nil, ErrProtectedPath
		}
		if l.MaxHops <= 0 {
			l.MaxHops = 2
		}
		if l.Triggers == nil {
			l.Triggers = []string{}
		}
		if l.CanRequest == nil {
			l.CanRequest = []string{}
		}
		l.DependsOn = cleanStringList(l.DependsOn)
		l.WatchPatterns = cleanStringList(l.WatchPatterns)
		l.SSHGroups = cleanStringList(l.SSHGroups)
		normalized = append(normalized, l)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.cfg.Workspaces {
		if s.cfg.Workspaces[i].ID == workspaceID {
			wsPath := s.cfg.Workspaces[i].Path
			for j := range normalized {
				raw := strings.TrimSpace(normalized[j].Path)
				if raw == "" || raw == "." {
					continue
				}
				exact := raw
				if !filepath.IsAbs(exact) && wsPath != "" {
					exact = filepath.Join(wsPath, exact)
				}
				exact = filepath.Clean(exact)
				if !isExistingDir(exact) {
					healed := ResolveLayerPath(wsPath, raw, normalized[j].Role)
					if healed != exact && isExistingDir(healed) {
						normalized[j].Path = healed
					}
				}
			}
			s.cfg.Workspaces[i].Layers = normalized
			if err := s.saveLocked(); err != nil {
				return nil, err
			}
			out := make([]LayerConfig, len(normalized))
			copy(out, normalized)
			return out, nil
		}
	}
	return nil, errors.New("workspace not found")
}

// SetWorkspaceSSHGroups updates the SSH group IDs granted to a workspace's direct agent sessions.
func (s *Store) SetWorkspaceSSHGroups(workspaceID string, groups []string) ([]string, error) {
	cleaned := cleanStringList(groups)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.cfg.Workspaces {
		if s.cfg.Workspaces[i].ID == workspaceID {
			s.cfg.Workspaces[i].SSHGroups = cleaned
			if err := s.saveLocked(); err != nil {
				return nil, err
			}
			out := make([]string, len(cleaned))
			copy(out, cleaned)
			return out, nil
		}
	}
	return nil, errors.New("workspace not found")
}

// AddSolutionWorkspace creates a multi-repo workspace (one logical project spanning multiple
// local Git repositories such as Backend, Frontend, and UI Library) in a single atomic call.
func (s *Store) AddSolutionWorkspace(name, group, defaultProvider string, layers []LayerConfig) (Workspace, error) {
	if len(layers) == 0 {
		return Workspace{}, errors.New("at least one repository layer is required")
	}
	isHubRole := func(role string) bool {
		switch strings.ToLower(strings.TrimSpace(role)) {
		case "orchestrator", "master", "controller", "hub":
			return true
		default:
			return false
		}
	}
	// Prefer a concrete non-orchestrator repository (preferring backend) as the primary workspace path,
	// so read-only Hub/Steuerer layers pointing to a shared parent directory never break repo-scoped tools.
	rootIdx := 0
	foundConcrete := false
	for i, l := range layers {
		if strings.TrimSpace(l.Path) == "" || isHubRole(l.Role) {
			continue
		}
		if !foundConcrete {
			rootIdx = i
			foundConcrete = true
		}
		if strings.EqualFold(strings.TrimSpace(l.Role), "backend") {
			rootIdx = i
			break
		}
	}
	rootPath := strings.TrimSpace(layers[rootIdx].Path)
	if rootPath == "" {
		return Workspace{}, errors.New("first repository layer must specify a valid local path")
	}
	absRoot, err := filepath.Abs(expandHome(rootPath))
	if err != nil {
		return Workspace{}, fmt.Errorf("invalid root path: %w", err)
	}
	if IsProtectedPath(absRoot) {
		return Workspace{}, ErrProtectedPath
	}
	if resolved, evalErr := filepath.EvalSymlinks(absRoot); evalErr == nil && IsProtectedPath(resolved) {
		return Workspace{}, ErrProtectedPath
	}
	info, err := os.Stat(absRoot)
	if err != nil || !info.IsDir() {
		return Workspace{}, fmt.Errorf("repository path not accessible: %s", absRoot)
	}

	name = strings.TrimSpace(name)
	if name == "" {
		name = filepath.Base(absRoot)
	}
	group = strings.TrimSpace(group)
	if group == "" {
		group = "Solutions"
	}

	// Validate each layer path exists
	for i := range layers {
		p := strings.TrimSpace(layers[i].Path)
		if p == "" {
			layers[i].Path = absRoot
			continue
		}
		absP, err := filepath.Abs(expandHome(p))
		if err != nil {
			return Workspace{}, fmt.Errorf("invalid path for layer %s: %w", layers[i].ID, err)
		}
		if IsProtectedPath(absP) {
			return Workspace{}, ErrProtectedPath
		}
		if resolved, evalErr := filepath.EvalSymlinks(absP); evalErr == nil && IsProtectedPath(resolved) {
			return Workspace{}, ErrProtectedPath
		}
		st, err := os.Stat(absP)
		if err != nil || !st.IsDir() {
			return Workspace{}, fmt.Errorf("layer %s path not accessible: %s", layers[i].ID, absP)
		}
		layers[i].Path = absP
	}

	s.mu.Lock()
	if defaultProvider == "" {
		defaultProvider = s.cfg.DefaultProvider
	}
	defPol := DefaultPolicy()
	ws := Workspace{
		ID:              newID("ws"),
		Name:            name,
		Path:            absRoot,
		Group:           group,
		DefaultProvider: defaultProvider,
		CreatedAt:       time.Now().UTC(),
		Policy:          &defPol,
	}
	s.cfg.Workspaces = append(s.cfg.Workspaces, ws)
	if err := s.saveLocked(); err != nil {
		s.mu.Unlock()
		return Workspace{}, err
	}
	s.mu.Unlock()

	savedLayers, err := s.SetLayers(ws.ID, layers)
	if err != nil {
		_ = s.DeleteWorkspace(ws.ID)
		return Workspace{}, err
	}
	ws.Layers = savedLayers
	return enrichWorkspace(ws), nil
}

// GetPolicy returns the normalized workspace PolicyConfig (falling back to DefaultPolicy).
func (s *Store) GetPolicy(workspaceID string) (PolicyConfig, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, ws := range s.cfg.Workspaces {
		if ws.ID == workspaceID {
			if ws.Policy == nil {
				return DefaultPolicy(), nil
			}
			return NormalizePolicy(*ws.Policy), nil
		}
	}
	return PolicyConfig{}, errors.New("workspace not found")
}

// SetPolicy validates, normalizes, persists, and syncs a workspace's PolicyConfig.
func (s *Store) SetPolicy(workspaceID string, policy PolicyConfig) (PolicyConfig, error) {
	norm := NormalizePolicy(policy)
	s.mu.Lock()
	var wsPath string
	found := false
	for i := range s.cfg.Workspaces {
		if s.cfg.Workspaces[i].ID == workspaceID {
			cp := norm
			s.cfg.Workspaces[i].Policy = &cp
			wsPath = s.cfg.Workspaces[i].Path
			found = true
			if err := s.saveLocked(); err != nil {
				s.mu.Unlock()
				return PolicyConfig{}, err
			}
			break
		}
	}
	s.mu.Unlock()
	if !found {
		return PolicyConfig{}, errors.New("workspace not found")
	}
	_ = SyncPolicyRuleFile(wsPath, norm)
	return norm, nil
}

func enrichWorkspace(ws Workspace) Workspace {
	ws.HasHarness = pathExists(filepath.Join(ws.Path, "AGENTS.md")) ||
		pathExists(filepath.Join(ws.Path, AgentDirName, "AGENT.md")) ||
		pathExists(filepath.Join(ws.Path, AgentDirName, "AGENTS.md"))

	if info, err := os.Stat(filepath.Join(ws.Path, AgentDirName)); err == nil && info.IsDir() {
		ws.HasAgentDir = true
	} else {
		ws.HasAgentDir = false
	}

	ws.HasClaudeDir = pathExists(filepath.Join(ws.Path, ".claude")) ||
		pathExists(filepath.Join(ws.Path, "CLAUDE.md"))

	hasLegacyAgents := pathExists(filepath.Join(ws.Path, LegacyAgentsDirName)) ||
		pathExists(filepath.Join(ws.Path, LegacyAgentsIgnoreFileName))
	ws.NeedsAgentMigration = hasLegacyAgents || (ws.HasClaudeDir && !ws.HasAgentDir)

	if ws.Layers == nil {
		ws.Layers = []LayerConfig{}
	}
	if ws.Policy == nil {
		def := DefaultPolicy()
		ws.Policy = &def
	} else {
		norm := NormalizePolicy(*ws.Policy)
		ws.Policy = &norm
	}
	return ws
}

func expandHome(p string) string {
	if strings.HasPrefix(p, "~/") || p == "~" {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

func newID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}
