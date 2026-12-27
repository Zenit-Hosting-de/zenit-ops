package environments

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/secretvault"
)

var (
	// ErrNotFound is returned when an environment or knowledge entry does not exist.
	ErrNotFound = errors.New("environment not found")
	slugUnsafe  = regexp.MustCompile(`[^a-z0-9-]+`)
)

// Store persists per-workspace environments atomically under <dataDir>/environments/<wsID>.json
// with 0600 file permissions and encrypts credentials and DB passwords at rest via secretvault.
type Store struct {
	mu      sync.RWMutex
	baseDir string
	vault   *secretvault.Vault
	cache   map[string][]Environment
}

// NewStore opens or creates the environments store inside dataDir.
func NewStore(dataDir string) (*Store, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, errors.New("dataDir is required")
	}
	baseDir := filepath.Join(dataDir, "environments")
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return nil, fmt.Errorf("create environments dir: %w", err)
	}
	return &Store{
		baseDir: baseDir,
		vault:   secretvault.New(dataDir),
		cache:   make(map[string][]Environment),
	}, nil
}

func sanitizeWorkspaceID(wsID string) (string, error) {
	id := strings.TrimSpace(wsID)
	if id == "" {
		return "", errors.New("workspaceId is required")
	}
	if strings.Contains(id, "/") || strings.Contains(id, "\\") || strings.Contains(id, "..") {
		return "", fmt.Errorf("invalid workspaceId %q", wsID)
	}
	return id, nil
}

func (s *Store) filePath(wsID string) string {
	return filepath.Join(s.baseDir, fsutil.SanitizeFileID(wsID)+".json")
}

func (s *Store) loadLocked(wsID string) ([]Environment, error) {
	if cached, ok := s.cache[wsID]; ok {
		return cached, nil
	}
	path := s.filePath(wsID)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.cache[wsID] = []Environment{}
			return s.cache[wsID], nil
		}
		return nil, fmt.Errorf("read environments file: %w", err)
	}
	var loaded []Environment
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &loaded); err != nil {
			return nil, fmt.Errorf("decode environments file: %w", err)
		}
	}
	if loaded == nil {
		loaded = []Environment{}
	}
	for i := range loaded {
		if s.vault != nil {
			if loaded[i].Database.Password != "" {
				plain, decErr := s.vault.Decrypt(loaded[i].Database.Password)
				if decErr != nil {
					return nil, fmt.Errorf("decrypt database password for environment %q: %w", loaded[i].ID, decErr)
				}
				loaded[i].Database.Password = plain
			}
			for j := range loaded[i].Credentials {
				if loaded[i].Credentials[j].Password != "" {
					plain, decErr := s.vault.Decrypt(loaded[i].Credentials[j].Password)
					if decErr != nil {
						return nil, fmt.Errorf("decrypt credential password for environment %q: %w", loaded[i].ID, decErr)
					}
					loaded[i].Credentials[j].Password = plain
				}
			}
		}
		loaded[i] = normalizeStoredEnv(wsID, loaded[i])
	}
	s.cache[wsID] = loaded
	return loaded, nil
}

func (s *Store) saveLocked(wsID string, envs []Environment) error {
	toPersist := make([]Environment, len(envs))
	for i, e := range envs {
		cloned := e.Clone()
		if s.vault != nil {
			if cloned.Database.Password != "" {
				enc, err := s.vault.Encrypt(cloned.Database.Password)
				if err != nil {
					return fmt.Errorf("encrypt database password for environment %q: %w", cloned.ID, err)
				}
				cloned.Database.Password = enc
			}
			for j := range cloned.Credentials {
				if cloned.Credentials[j].Password != "" {
					enc, err := s.vault.Encrypt(cloned.Credentials[j].Password)
					if err != nil {
						return fmt.Errorf("encrypt credential password for environment %q: %w", cloned.ID, err)
					}
					cloned.Credentials[j].Password = enc
				}
			}
		}
		toPersist[i] = cloned
	}
	raw, err := json.MarshalIndent(toPersist, "", "  ")
	if err != nil {
		return err
	}
	if err := fsutil.WriteFileAtomicWithDir(s.filePath(wsID), raw, 0o700, 0o600); err != nil {
		return err
	}
	s.cache[wsID] = envs
	return nil
}

// List returns all environments for wsID (with raw passwords for internal callers; call Redacted() for API/MCP output).
func (s *Store) List(wsID string) []Environment {
	cleanWS, err := sanitizeWorkspaceID(wsID)
	if err != nil {
		return []Environment{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked(cleanWS)
	if err != nil || len(list) == 0 {
		return []Environment{}
	}
	out := make([]Environment, len(list))
	for i, e := range list {
		out[i] = e.Clone()
	}
	return out
}

// Get retrieves a single environment by ID (or exact slug fallback when ID does not match).
func (s *Store) Get(wsID, envID string) (Environment, bool) {
	cleanWS, err := sanitizeWorkspaceID(wsID)
	if err != nil {
		return Environment{}, false
	}
	needle := strings.TrimSpace(envID)
	if needle == "" {
		return Environment{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked(cleanWS)
	if err != nil {
		return Environment{}, false
	}
	for _, e := range list {
		if e.ID == needle {
			return e.Clone(), true
		}
	}
	for _, e := range list {
		if strings.EqualFold(e.Slug, needle) {
			return e.Clone(), true
		}
	}
	return Environment{}, false
}

// Create validates, normalizes, and persists a new environment for wsID.
func (s *Store) Create(wsID string, env Environment) (Environment, error) {
	cleanWS, err := sanitizeWorkspaceID(wsID)
	if err != nil {
		return Environment{}, err
	}
	env.Name = strings.TrimSpace(env.Name)
	if env.Name == "" {
		return Environment{}, errors.New("environment name is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked(cleanWS)
	if err != nil {
		return Environment{}, err
	}

	now := time.Now().UTC()
	if strings.TrimSpace(env.ID) == "" {
		env.ID = newID("env")
	}
	env.WorkspaceID = cleanWS
	env.Slug = ensureUniqueSlug(slugify(env.Slug, env.Name), "", list)
	env.Kind = normalizeKind(env.Kind)
	env.CreatedAt = now
	env.UpdatedAt = now
	env = normalizeIncomingEnv(env, nil, now)

	updated := append(append([]Environment(nil), list...), env)
	if err := s.saveLocked(cleanWS, updated); err != nil {
		return Environment{}, err
	}
	return env.Clone(), nil
}

// Update modifies an existing environment while preserving stored passwords when incoming
// password fields are empty or masked ("••••••••") unless ClearPassword is true.
func (s *Store) Update(wsID, envID string, env Environment) (Environment, error) {
	cleanWS, err := sanitizeWorkspaceID(wsID)
	if err != nil {
		return Environment{}, err
	}
	envID = strings.TrimSpace(envID)
	if envID == "" {
		return Environment{}, errors.New("environment id is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked(cleanWS)
	if err != nil {
		return Environment{}, err
	}

	idx := -1
	for i := range list {
		if list[i].ID == envID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Environment{}, ErrNotFound
	}

	existing := list[idx]
	now := time.Now().UTC()

	env.Name = strings.TrimSpace(env.Name)
	if env.Name == "" {
		env.Name = existing.Name
	}
	env.ID = existing.ID
	env.WorkspaceID = cleanWS
	env.CreatedAt = existing.CreatedAt
	env.UpdatedAt = now
	if strings.TrimSpace(string(env.Kind)) == "" {
		env.Kind = existing.Kind
	} else {
		env.Kind = normalizeKind(env.Kind)
	}
	if strings.TrimSpace(env.Slug) == "" {
		env.Slug = existing.Slug
	} else {
		env.Slug = ensureUniqueSlug(slugify(env.Slug, env.Name), existing.ID, list)
	}

	// Preserve knowledge entries if omitted (nil) on a general settings update.
	if env.Knowledge == nil {
		env.Knowledge = existing.Clone().Knowledge
	}
	env = normalizeIncomingEnv(env, &existing, now)

	next := append([]Environment(nil), list...)
	next[idx] = env
	if err := s.saveLocked(cleanWS, next); err != nil {
		return Environment{}, err
	}
	return env.Clone(), nil
}

// Delete removes an environment by ID.
func (s *Store) Delete(wsID, envID string) error {
	cleanWS, err := sanitizeWorkspaceID(wsID)
	if err != nil {
		return err
	}
	envID = strings.TrimSpace(envID)
	if envID == "" {
		return errors.New("environment id is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked(cleanWS)
	if err != nil {
		return err
	}
	for i := range list {
		if list[i].ID == envID {
			next := make([]Environment, 0, len(list)-1)
			next = append(next, list[:i]...)
			next = append(next, list[i+1:]...)
			return s.saveLocked(cleanWS, next)
		}
	}
	return ErrNotFound
}

// AddKnowledge appends a persistent knowledge entry to an environment.
func (s *Store) AddKnowledge(wsID, envID string, entry KnowledgeEntry) (KnowledgeEntry, error) {
	cleanWS, err := sanitizeWorkspaceID(wsID)
	if err != nil {
		return KnowledgeEntry{}, err
	}
	entry.Title = strings.TrimSpace(entry.Title)
	entry.Content = strings.TrimSpace(entry.Content)
	if entry.Title == "" || entry.Content == "" {
		return KnowledgeEntry{}, errors.New("knowledge title and content are required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked(cleanWS)
	if err != nil {
		return KnowledgeEntry{}, err
	}
	idx := findEnvIndex(list, envID)
	if idx < 0 {
		return KnowledgeEntry{}, ErrNotFound
	}

	now := time.Now().UTC()
	if strings.TrimSpace(entry.ID) == "" {
		entry.ID = newID("know")
	}
	entry.Category = normalizeKnowledgeCategory(entry.Category)
	entry.Source = normalizeKnowledgeSource(entry.Source)
	entry.Tags = cleanStringSlice(entry.Tags)
	entry.CreatedAt = now
	entry.UpdatedAt = now

	next := append([]Environment(nil), list...)
	envCopy := next[idx].Clone()
	envCopy.Knowledge = append(envCopy.Knowledge, entry)
	envCopy.UpdatedAt = now
	next[idx] = envCopy
	if err := s.saveLocked(cleanWS, next); err != nil {
		return KnowledgeEntry{}, err
	}
	return entry, nil
}

// DeleteKnowledge removes a knowledge entry by ID from an environment.
func (s *Store) DeleteKnowledge(wsID, envID, entryID string) error {
	cleanWS, err := sanitizeWorkspaceID(wsID)
	if err != nil {
		return err
	}
	entryID = strings.TrimSpace(entryID)
	if entryID == "" {
		return errors.New("knowledge entry id is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.loadLocked(cleanWS)
	if err != nil {
		return err
	}
	idx := findEnvIndex(list, envID)
	if idx < 0 {
		return ErrNotFound
	}

	envCopy := list[idx].Clone()
	found := false
	filtered := make([]KnowledgeEntry, 0, len(envCopy.Knowledge))
	for _, k := range envCopy.Knowledge {
		if k.ID == entryID {
			found = true
			continue
		}
		filtered = append(filtered, k)
	}
	if !found {
		return errors.New("knowledge entry not found")
	}
	envCopy.Knowledge = filtered
	envCopy.UpdatedAt = time.Now().UTC()

	next := append([]Environment(nil), list...)
	next[idx] = envCopy
	return s.saveLocked(cleanWS, next)
}

// BuildAgentContextBlock renders a structured Markdown context block for AI agents and browser tests.
// Database passwords are NEVER included. Credential passwords are only included when includePasswords is true.
func BuildAgentContextBlock(env Environment, includePasswords bool) string {
	var sb strings.Builder
	protectedTag := ""
	if env.Protected {
		protectedTag = " [PROTECTED]"
	}
	fmt.Fprintf(&sb, "# Environment: %s (`%s` | %s)%s\n", env.Name, env.Slug, env.Kind, protectedTag)
	if strings.TrimSpace(env.Description) != "" {
		fmt.Fprintf(&sb, "%s\n", strings.TrimSpace(env.Description))
	}

	// URLs & Browser-Test Context
	if env.BaseURL != "" || env.HealthURL != "" || env.LoginURL != "" || len(env.TestRoutes) > 0 {
		sb.WriteString("\n## URLs & Browser-Test Context\n")
		if env.BaseURL != "" {
			fmt.Fprintf(&sb, "- **Base URL:** %s\n", env.BaseURL)
		}
		if env.HealthURL != "" {
			fmt.Fprintf(&sb, "- **Health URL:** %s\n", env.HealthURL)
		}
		if env.LoginURL != "" {
			fmt.Fprintf(&sb, "- **Login URL:** %s\n", env.LoginURL)
		}
		if len(env.TestRoutes) > 0 {
			fmt.Fprintf(&sb, "- **Test Routes:** %s\n", strings.Join(env.TestRoutes, ", "))
		}
	}

	// Kubernetes
	if env.KubeContext != "" || env.KubeNamespace != "" {
		sb.WriteString("\n## Kubernetes\n")
		if env.KubeContext != "" {
			fmt.Fprintf(&sb, "- **Context:** `%s`\n", env.KubeContext)
		}
		if env.KubeNamespace != "" {
			fmt.Fprintf(&sb, "- **Namespace:** `%s`\n", env.KubeNamespace)
		}
	}

	// Database (never include raw DB password)
	if env.Database.Enabled {
		sb.WriteString("\n## Database\n")
		engine := env.Database.Engine
		if engine == "" {
			engine = "postgres"
		}
		mode := env.Database.AccessMode
		if mode == "" {
			mode = DBAccessDirect
		}
		readOnlyLabel := "read-write"
		if env.Database.ReadOnly || env.Kind == KindProd || env.Protected {
			readOnlyLabel = "read-only"
		}
		fmt.Fprintf(&sb, "- **Engine:** `%s` | **Access Mode:** `%s` | **Safety:** `%s`\n", engine, mode, readOnlyLabel)
		if env.Database.Host != "" || env.Database.Database != "" {
			port := env.Database.Port
			if port <= 0 {
				port = 5432
			}
			fmt.Fprintf(&sb, "- **Target:** `%s:%d/%s` (User: `%s`)\n", env.Database.Host, port, env.Database.Database, env.Database.Username)
		}
		if env.Database.SSHHostID != "" {
			fmt.Fprintf(&sb, "- **SSH Jump Host:** `%s`\n", env.Database.SSHHostID)
		}
		if env.Database.K8sService != "" || env.Database.K8sPodSelector != "" {
			fmt.Fprintf(&sb, "- **K8s Target:** service=`%s` selector=`%s`\n", env.Database.K8sService, env.Database.K8sPodSelector)
		}
		if strings.TrimSpace(env.Database.Notes) != "" {
			fmt.Fprintf(&sb, "- **Notes:** %s\n", strings.TrimSpace(env.Database.Notes))
		}
	}

	// Credentials & Login Context
	if len(env.Credentials) > 0 {
		sb.WriteString("\n## Test Accounts & Login Context\n")
		for _, c := range env.Credentials {
			rolePart := ""
			if c.Role != "" {
				rolePart = fmt.Sprintf(" [%s]", c.Role)
			}
			fmt.Fprintf(&sb, "- **%s**%s", c.Label, rolePart)
			if c.Username != "" {
				fmt.Fprintf(&sb, " — User: `%s`", c.Username)
			}
			if includePasswords && c.Password != "" && c.Password != PasswordMask {
				fmt.Fprintf(&sb, " | Password: `%s`", c.Password)
			} else if c.HasPassword || c.Password != "" {
				sb.WriteString(" | Password: `[stored locally]`")
			}
			sb.WriteByte('\n')
			if c.LoginURL != "" {
				fmt.Fprintf(&sb, "  - Login URL: %s\n", c.LoginURL)
			}
			if strings.TrimSpace(c.Context) != "" {
				fmt.Fprintf(&sb, "  - Context: %s\n", strings.TrimSpace(c.Context))
			}
		}
	}

	// Links
	if len(env.Links) > 0 {
		sb.WriteString("\n## Linked Resources\n")
		for _, l := range env.Links {
			desc := ""
			if strings.TrimSpace(l.Description) != "" {
				desc = " — " + strings.TrimSpace(l.Description)
			}
			fmt.Fprintf(&sb, "- [%s] **%s**: `%s`%s\n", l.Kind, l.Label, l.Target, desc)
		}
	}

	// Knowledge Base
	if len(env.Knowledge) > 0 {
		sb.WriteString("\n## Environment Knowledge Base\n")
		for _, k := range env.Knowledge {
			tagStr := ""
			if len(k.Tags) > 0 {
				tagStr = " (" + strings.Join(k.Tags, ", ") + ")"
			}
			fmt.Fprintf(&sb, "### [%s] %s%s\n%s\n\n", strings.ToUpper(k.Category), k.Title, tagStr, strings.TrimSpace(k.Content))
		}
	}

	return strings.TrimSpace(sb.String())
}

// --- internal helpers ---

func findEnvIndex(list []Environment, idOrSlug string) int {
	needle := strings.TrimSpace(idOrSlug)
	for i, e := range list {
		if e.ID == needle {
			return i
		}
	}
	for i, e := range list {
		if strings.EqualFold(e.Slug, needle) {
			return i
		}
	}
	return -1
}

func normalizeStoredEnv(wsID string, e Environment) Environment {
	e.WorkspaceID = wsID
	e.Kind = normalizeKind(e.Kind)
	if e.Database.Engine == "" {
		e.Database.Engine = "postgres"
	}
	if e.Database.Port <= 0 {
		e.Database.Port = 5432
	}
	if e.Database.SSLMode == "" {
		e.Database.SSLMode = "prefer"
	}
	if e.Database.AccessMode == "" {
		e.Database.AccessMode = DBAccessDirect
	}
	e.Database.HasPassword = e.Database.Password != ""
	e.Database.ClearPassword = false
	for i := range e.Credentials {
		e.Credentials[i].HasPassword = e.Credentials[i].Password != ""
		e.Credentials[i].ClearPassword = false
	}
	return e
}

func normalizeIncomingEnv(env Environment, existing *Environment, now time.Time) Environment {
	env.Description = strings.TrimSpace(env.Description)
	env.KubeContext = strings.TrimSpace(env.KubeContext)
	env.KubeNamespace = strings.TrimSpace(env.KubeNamespace)
	env.BaseURL = strings.TrimSpace(env.BaseURL)
	env.HealthURL = strings.TrimSpace(env.HealthURL)
	env.LoginURL = strings.TrimSpace(env.LoginURL)
	env.TestRoutes = cleanStringSlice(env.TestRoutes)

	// Database defaults & password preservation
	db := env.Database
	db.Engine = strings.ToLower(strings.TrimSpace(db.Engine))
	if db.Engine == "" {
		db.Engine = "postgres"
	}
	db.AccessMode = normalizeDBAccessMode(db.AccessMode)
	db.Host = strings.TrimSpace(db.Host)
	if db.Port <= 0 || db.Port > 65535 {
		db.Port = 5432
	}
	db.Database = strings.TrimSpace(db.Database)
	db.Username = strings.TrimSpace(db.Username)
	db.SSLMode = strings.TrimSpace(db.SSLMode)
	if db.SSLMode == "" {
		db.SSLMode = "prefer"
	}
	db.SSHHostID = strings.TrimSpace(db.SSHHostID)
	db.K8sService = strings.TrimSpace(db.K8sService)
	db.K8sPodSelector = strings.TrimSpace(db.K8sPodSelector)
	db.K8sContainer = strings.TrimSpace(db.K8sContainer)
	db.Notes = strings.TrimSpace(db.Notes)

	if db.ClearPassword {
		db.Password = ""
		db.HasPassword = false
	} else if (db.Password == "" || db.Password == PasswordMask) && existing != nil && existing.Database.Password != "" {
		db.Password = existing.Database.Password
		db.HasPassword = true
	} else {
		if db.Password == PasswordMask {
			db.Password = ""
		}
		db.HasPassword = db.Password != ""
	}
	db.ClearPassword = false
	env.Database = db

	// Credentials normalization & password preservation
	existingCreds := make(map[string]Credential)
	if existing != nil {
		for _, c := range existing.Credentials {
			if c.ID != "" {
				existingCreds[c.ID] = c
			}
		}
	}
	creds := make([]Credential, 0, len(env.Credentials))
	for _, c := range env.Credentials {
		c.ID = strings.TrimSpace(c.ID)
		c.Label = strings.TrimSpace(c.Label)
		c.Role = strings.TrimSpace(c.Role)
		c.Username = strings.TrimSpace(c.Username)
		c.LoginURL = strings.TrimSpace(c.LoginURL)
		c.Context = strings.TrimSpace(c.Context)
		if c.Label == "" && c.Username == "" {
			continue
		}
		if c.ID == "" {
			c.ID = newID("cred")
		}
		prev, hasPrev := existingCreds[c.ID]
		if c.ClearPassword {
			c.Password = ""
			c.HasPassword = false
		} else if (c.Password == "" || c.Password == PasswordMask) && hasPrev && prev.Password != "" {
			c.Password = prev.Password
			c.HasPassword = true
		} else {
			if c.Password == PasswordMask {
				c.Password = ""
			}
			c.HasPassword = c.Password != ""
		}
		c.ClearPassword = false
		creds = append(creds, c)
	}
	env.Credentials = creds

	// Links normalization
	links := make([]ResourceLink, 0, len(env.Links))
	for _, l := range env.Links {
		l.ID = strings.TrimSpace(l.ID)
		l.Kind = normalizeLinkKind(l.Kind)
		l.Label = strings.TrimSpace(l.Label)
		l.Target = strings.TrimSpace(l.Target)
		l.Description = strings.TrimSpace(l.Description)
		if l.Label == "" && l.Target == "" {
			continue
		}
		if l.ID == "" {
			l.ID = newID("link")
		}
		links = append(links, l)
	}
	env.Links = links

	// Knowledge normalization
	knowledge := make([]KnowledgeEntry, 0, len(env.Knowledge))
	for _, k := range env.Knowledge {
		k.ID = strings.TrimSpace(k.ID)
		k.Category = normalizeKnowledgeCategory(k.Category)
		k.Title = strings.TrimSpace(k.Title)
		k.Content = strings.TrimSpace(k.Content)
		k.Tags = cleanStringSlice(k.Tags)
		k.Source = normalizeKnowledgeSource(k.Source)
		if k.Title == "" && k.Content == "" {
			continue
		}
		if k.ID == "" {
			k.ID = newID("know")
		}
		if k.CreatedAt.IsZero() {
			k.CreatedAt = now
		}
		if k.UpdatedAt.IsZero() {
			k.UpdatedAt = now
		}
		knowledge = append(knowledge, k)
	}
	env.Knowledge = knowledge

	return env
}

func normalizeKind(k EnvKind) EnvKind {
	switch EnvKind(strings.ToLower(strings.TrimSpace(string(k)))) {
	case KindProd:
		return KindProd
	case KindStaging:
		return KindStaging
	case KindDev:
		return KindDev
	case KindQA:
		return KindQA
	default:
		return KindCustom
	}
}

func normalizeDBAccessMode(m DBAccessMode) DBAccessMode {
	switch DBAccessMode(strings.ToLower(strings.TrimSpace(string(m)))) {
	case DBAccessSSHTunnel:
		return DBAccessSSHTunnel
	case DBAccessSSHK8sExec:
		return DBAccessSSHK8sExec
	default:
		return DBAccessDirect
	}
}

func normalizeKnowledgeCategory(cat string) string {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "auth", "architecture", "database", "testing", "incident", "general":
		return strings.ToLower(strings.TrimSpace(cat))
	default:
		return "general"
	}
}

func normalizeKnowledgeSource(src string) string {
	switch strings.ToLower(strings.TrimSpace(src)) {
	case "user", "agent", "browser":
		return strings.ToLower(strings.TrimSpace(src))
	default:
		return "user"
	}
}

func normalizeLinkKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "repo", "k8s_service", "ssh_host", "url", "database", "environment":
		return strings.ToLower(strings.TrimSpace(kind))
	default:
		return "url"
	}
}

func slugify(rawSlug, fallbackName string) string {
	src := strings.TrimSpace(rawSlug)
	if src == "" {
		src = strings.TrimSpace(fallbackName)
	}
	s := strings.ToLower(src)
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, " ", "-")
	s = slugUnsafe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	if s == "" {
		return "env"
	}
	return s
}

func ensureUniqueSlug(candidate, ignoreID string, existing []Environment) string {
	taken := func(s string) bool {
		for _, e := range existing {
			if e.ID == ignoreID {
				continue
			}
			if strings.EqualFold(e.Slug, s) {
				return true
			}
		}
		return false
	}
	if !taken(candidate) {
		return candidate
	}
	for i := 2; i < 1000; i++ {
		try := fmt.Sprintf("%s-%d", candidate, i)
		if !taken(try) {
			return try
		}
	}
	return candidate + "-" + newID("s")
}

func cleanStringSlice(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		trimmed := strings.TrimSpace(s)
		if trimmed == "" || seen[trimmed] {
			continue
		}
		seen[trimmed] = true
		out = append(out, trimmed)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func newID(prefix string) string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return prefix + "-" + hex.EncodeToString(b[:])
}
