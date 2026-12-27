package gitforge

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/secretvault"
)

const (
	// TokenClearSentinel instructs Store.Update to explicitly remove an existing PAT.
	TokenClearSentinel = "__CLEAR__"

	forgesFileName = "forges.json"
)

type storeFile struct {
	Instances []InstanceConfig `json:"instances"`
}

// Store provides thread-safe persistence for configured GitHub and GitLab instances
// backed by <dataDir>/forges.json with 0600 file permissions.
type Store struct {
	mu        sync.RWMutex
	path      string
	vault     *secretvault.Vault
	instances []InstanceConfig
}

// NewStore opens or initializes a forge store under dataDir.
// If forges.json does not yet exist, the store starts empty cleanly.
func NewStore(dataDir string) (*Store, error) {
	dir := strings.TrimSpace(dataDir)
	if dir == "" {
		return nil, errors.New("forge store dataDir is required")
	}

	s := &Store{
		path:      filepath.Join(dir, forgesFileName),
		vault:     secretvault.New(dir),
		instances: []InstanceConfig{},
	}

	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Store) load() error {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("read %s: %w", s.path, err)
	}

	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		s.instances = []InstanceConfig{}
		return nil
	}

	var loaded []InstanceConfig
	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(data, &loaded); err != nil {
			return fmt.Errorf("parse %s: %w", s.path, err)
		}
	} else {
		var wrapper storeFile
		if err := json.Unmarshal(data, &wrapper); err != nil {
			return fmt.Errorf("parse %s: %w", s.path, err)
		}
		loaded = wrapper.Instances
	}

	s.instances = make([]InstanceConfig, 0, len(loaded))
	for _, inst := range loaded {
		if inst.Token != "" {
			dec, err := s.vault.Decrypt(inst.Token)
			if err != nil {
				return fmt.Errorf("decrypt token for forge instance %q: %w", inst.ID, err)
			}
			inst.Token = dec
		}
		inst.HasToken = strings.TrimSpace(inst.Token) != ""
		inst.TokenHint = MaskToken(inst.Token)
		inst.defaultNamespaceSet = false
		inst.insecureSkipVerifySet = false
		inst.isDefaultSet = false
		s.instances = append(s.instances, inst)
	}
	return nil
}

// List returns all configured forge instances with tokens stripped and HasToken/TokenHint populated.
func (s *Store) List() []InstanceConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]InstanceConfig, 0, len(s.instances))
	for _, inst := range s.instances {
		out = append(out, maskInstance(inst))
	}
	return out
}

// ListRaw returns a full copy of all configured forge instances including raw tokens.
func (s *Store) ListRaw() []InstanceConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()

	out := make([]InstanceConfig, 0, len(s.instances))
	for _, inst := range s.instances {
		out = append(out, rawInstance(inst))
	}
	return out
}

// Get returns a masked copy of the forge instance with the given ID.
func (s *Store) Get(id string) (InstanceConfig, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, inst := range s.instances {
		if inst.ID == id {
			return maskInstance(inst), true
		}
	}
	return InstanceConfig{}, false
}

// GetRaw returns a full copy (including token) of the forge instance with the given ID.
func (s *Store) GetRaw(id string) (InstanceConfig, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	for _, inst := range s.instances {
		if inst.ID == id {
			return rawInstance(inst), true
		}
	}
	return InstanceConfig{}, false
}

// Add validates, normalizes, and persists a new forge instance, returning its masked copy.
func (s *Store) Add(inst InstanceConfig) (InstanceConfig, error) {
	provider, err := validateProvider(inst.Provider)
	if err != nil {
		return InstanceConfig{}, err
	}
	inst.Provider = provider

	rawBase := strings.TrimSpace(inst.BaseURL)
	if hasExplicitNonHTTPScheme(rawBase) {
		return InstanceConfig{}, fmt.Errorf("invalid forge baseUrl %q: only http:// and https:// are allowed", sanitizeRemoteURLForError(rawBase))
	}
	inst.BaseURL = NormalizeBaseURL(inst.Provider, inst.BaseURL)
	if err := validateBaseURL(inst.BaseURL); err != nil {
		return InstanceConfig{}, err
	}

	if api := strings.TrimSpace(inst.APIBaseURL); api != "" {
		if hasExplicitNonHTTPScheme(api) {
			return InstanceConfig{}, fmt.Errorf("invalid forge apiBaseUrl %q: only http:// and https:// are allowed", sanitizeRemoteURLForError(api))
		}
		inst.APIBaseURL = normalizeAPIBaseURL(api)
		if err := validateAPIBaseURL(inst.APIBaseURL); err != nil {
			return InstanceConfig{}, err
		}
	} else {
		inst.APIBaseURL = ResolveAPIBaseURL(inst)
		if err := validateAPIBaseURL(inst.APIBaseURL); err != nil {
			return InstanceConfig{}, err
		}
	}

	inst.Name = strings.TrimSpace(inst.Name)
	if inst.Name == "" {
		inst.Name = defaultInstanceName(inst.Provider, inst.BaseURL)
	}

	inst.Token = strings.TrimSpace(inst.Token)
	if inst.Token == TokenClearSentinel {
		inst.Token = ""
	}
	inst.HasToken = inst.Token != ""
	inst.TokenHint = MaskToken(inst.Token)
	inst.Username = strings.TrimSpace(inst.Username)
	inst.DefaultNamespace = strings.TrimSpace(inst.DefaultNamespace)

	now := time.Now().UTC()
	inst.CreatedAt = now
	inst.UpdatedAt = now

	s.mu.Lock()
	defer s.mu.Unlock()

	id, err := s.generateUniqueIDLocked()
	if err != nil {
		return InstanceConfig{}, err
	}
	inst.ID = id

	prev := cloneInstances(s.instances)
	if inst.IsDefault {
		for i := range s.instances {
			if s.instances[i].Provider == inst.Provider {
				s.instances[i].IsDefault = false
			}
		}
	}
	s.instances = append(s.instances, inst)

	if err := s.saveLocked(); err != nil {
		s.instances = prev
		return InstanceConfig{}, err
	}

	return maskInstance(inst), nil
}

// Update modifies an existing forge instance by ID and returns the masked copy.
// When patch.Token is empty, the existing token is preserved; pass "__CLEAR__" to remove it.
// Partial updates preserve existing DefaultNamespace, InsecureSkipVerify, and IsDefault unless
// explicitly set via JSON fields, non-zero values, "__CLEAR__" sentinel, or Store.UpdatePatch.
func (s *Store) Update(id string, patch InstanceConfig) (InstanceConfig, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.indexByIDLocked(id)
	if idx < 0 {
		return InstanceConfig{}, fmt.Errorf("forge instance %q not found", id)
	}

	prev := cloneInstances(s.instances)
	updated := s.instances[idx]

	providerChanged := false
	if strings.TrimSpace(string(patch.Provider)) != "" {
		provider, err := validateProvider(patch.Provider)
		if err != nil {
			return InstanceConfig{}, err
		}
		if provider != updated.Provider {
			providerChanged = true
			updated.Provider = provider
		}
	}

	if name := strings.TrimSpace(patch.Name); name != "" {
		updated.Name = name
	}

	baseURLChanged := false
	if rawBase := strings.TrimSpace(patch.BaseURL); rawBase != "" {
		if hasExplicitNonHTTPScheme(rawBase) {
			return InstanceConfig{}, fmt.Errorf("invalid forge baseUrl %q: only http:// and https:// are allowed", sanitizeRemoteURLForError(rawBase))
		}
		normalized := NormalizeBaseURL(updated.Provider, patch.BaseURL)
		if err := validateBaseURL(normalized); err != nil {
			return InstanceConfig{}, err
		}
		if normalized != updated.BaseURL {
			baseURLChanged = true
			updated.BaseURL = normalized
		}
	}

	if api := strings.TrimSpace(patch.APIBaseURL); api != "" {
		if hasExplicitNonHTTPScheme(api) {
			return InstanceConfig{}, fmt.Errorf("invalid forge apiBaseUrl %q: only http:// and https:// are allowed", sanitizeRemoteURLForError(api))
		}
		normalizedAPI := normalizeAPIBaseURL(api)
		if err := validateAPIBaseURL(normalizedAPI); err != nil {
			return InstanceConfig{}, err
		}
		updated.APIBaseURL = normalizedAPI
	} else if baseURLChanged || providerChanged || strings.TrimSpace(updated.APIBaseURL) == "" {
		updated.APIBaseURL = ""
		resolvedAPI := ResolveAPIBaseURL(updated)
		if err := validateAPIBaseURL(resolvedAPI); err != nil {
			return InstanceConfig{}, err
		}
		updated.APIBaseURL = resolvedAPI
	}

	if patch.Token == TokenClearSentinel {
		updated.Token = ""
	} else if tok := strings.TrimSpace(patch.Token); tok != "" {
		updated.Token = tok
	}
	updated.HasToken = updated.Token != ""
	updated.TokenHint = MaskToken(updated.Token)

	if patch.Username == TokenClearSentinel {
		updated.Username = ""
	} else if user := strings.TrimSpace(patch.Username); user != "" {
		updated.Username = user
	}

	if patch.DefaultNamespace == TokenClearSentinel {
		updated.DefaultNamespace = ""
	} else if ns := strings.TrimSpace(patch.DefaultNamespace); ns != "" {
		updated.DefaultNamespace = ns
	} else if patch.defaultNamespaceSet {
		updated.DefaultNamespace = ""
	}

	if patch.InsecureSkipVerify || patch.insecureSkipVerifySet {
		updated.InsecureSkipVerify = patch.InsecureSkipVerify
	}
	if patch.IsDefault || patch.isDefaultSet {
		updated.IsDefault = patch.IsDefault
	}

	updated.defaultNamespaceSet = false
	updated.insecureSkipVerifySet = false
	updated.isDefaultSet = false
	updated.UpdatedAt = time.Now().UTC()

	if updated.IsDefault {
		for i := range s.instances {
			if i != idx && s.instances[i].Provider == updated.Provider {
				s.instances[i].IsDefault = false
			}
		}
	}
	s.instances[idx] = updated

	if err := s.saveLocked(); err != nil {
		s.instances = prev
		return InstanceConfig{}, err
	}

	return maskInstance(updated), nil
}

// UpdatePatch applies explicit pointer-based partial updates to an existing forge instance,
// allowing callers in Go to distinguish omitted fields (nil) from explicit false or empty values.
func (s *Store) UpdatePatch(id string, patch InstancePatch) (InstanceConfig, error) {
	var cfg InstanceConfig
	if patch.Name != nil {
		cfg.Name = *patch.Name
	}
	if patch.Provider != nil {
		cfg.Provider = *patch.Provider
	}
	if patch.BaseURL != nil {
		cfg.BaseURL = *patch.BaseURL
	}
	if patch.APIBaseURL != nil {
		cfg.APIBaseURL = *patch.APIBaseURL
	}
	if patch.Token != nil {
		if strings.TrimSpace(*patch.Token) == "" {
			cfg.Token = TokenClearSentinel
		} else {
			cfg.Token = *patch.Token
		}
	}
	if patch.Username != nil {
		if strings.TrimSpace(*patch.Username) == "" {
			cfg.Username = TokenClearSentinel
		} else {
			cfg.Username = *patch.Username
		}
	}
	if patch.DefaultNamespace != nil {
		cfg.DefaultNamespace = *patch.DefaultNamespace
		cfg.defaultNamespaceSet = true
	}
	if patch.InsecureSkipVerify != nil {
		cfg.InsecureSkipVerify = *patch.InsecureSkipVerify
		cfg.insecureSkipVerifySet = true
	}
	if patch.IsDefault != nil {
		cfg.IsDefault = *patch.IsDefault
		cfg.isDefaultSet = true
	}
	return s.Update(id, cfg)
}

// SetUsername updates the cached username for the specified forge instance.
func (s *Store) SetUsername(id, username string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.indexByIDLocked(id)
	if idx < 0 {
		return
	}

	clean := strings.TrimSpace(username)
	if s.instances[idx].Username == clean {
		return
	}

	prev := cloneInstances(s.instances)
	s.instances[idx].Username = clean
	s.instances[idx].UpdatedAt = time.Now().UTC()

	if err := s.saveLocked(); err != nil {
		s.instances = prev
	}
}

// Delete removes the forge instance with the given ID from the store.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	idx := s.indexByIDLocked(id)
	if idx < 0 {
		return fmt.Errorf("forge instance %q not found", id)
	}

	prev := cloneInstances(s.instances)
	s.instances = append(s.instances[:idx], s.instances[idx+1:]...)

	if err := s.saveLocked(); err != nil {
		s.instances = prev
		return err
	}
	return nil
}

// FindByHost matches a configured forge instance by host (case-insensitive, with or without port)
// and returns the raw InstanceConfig including its token.
func (s *Store) FindByHost(host string) (InstanceConfig, bool) {
	wantHostPort, wantHostname := normalizeHostKey(host)
	if wantHostname == "" {
		return InstanceConfig{}, false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	var (
		exactMatch    *InstanceConfig
		hostnameMatch *InstanceConfig
	)

	for i := range s.instances {
		inst := s.instances[i]
		instHostPort, instHostname := normalizeHostKey(inst.BaseURL)
		if instHostname == "" {
			continue
		}

		if instHostPort == wantHostPort {
			if exactMatch == nil || (!exactMatch.IsDefault && inst.IsDefault) {
				cp := inst
				exactMatch = &cp
			}
			continue
		}

		if instHostname == wantHostname {
			if hostnameMatch == nil || (!hostnameMatch.IsDefault && inst.IsDefault) {
				cp := inst
				hostnameMatch = &cp
			}
		}
	}

	if exactMatch != nil {
		return rawInstance(*exactMatch), true
	}
	if hostnameMatch != nil {
		return rawInstance(*hostnameMatch), true
	}
	return InstanceConfig{}, false
}

// DefaultForProvider returns the default raw instance for the given provider,
// falling back to the first configured instance for that provider if none is marked default.
func (s *Store) DefaultForProvider(provider ProviderType) (InstanceConfig, bool) {
	want := ProviderType(strings.ToLower(strings.TrimSpace(string(provider))))
	if want == "" {
		return InstanceConfig{}, false
	}

	s.mu.RLock()
	defer s.mu.RUnlock()

	var first *InstanceConfig
	for i := range s.instances {
		inst := s.instances[i]
		if inst.Provider != want {
			continue
		}
		if inst.IsDefault {
			return rawInstance(inst), true
		}
		if first == nil {
			cp := inst
			first = &cp
		}
	}

	if first != nil {
		return rawInstance(*first), true
	}
	return InstanceConfig{}, false
}

func (s *Store) indexByIDLocked(id string) int {
	for i := range s.instances {
		if s.instances[i].ID == id {
			return i
		}
	}
	return -1
}

func (s *Store) generateUniqueIDLocked() (string, error) {
	for attempts := 0; attempts < 10; attempts++ {
		var buf [6]byte
		if _, err := rand.Read(buf[:]); err != nil {
			return "", fmt.Errorf("generate forge id: %w", err)
		}
		candidate := "forge-" + hex.EncodeToString(buf[:])
		if s.indexByIDLocked(candidate) < 0 {
			return candidate, nil
		}
	}
	return "", errors.New("failed to generate unique forge instance id")
}

func (s *Store) saveLocked() error {
	toPersist := cloneInstances(s.instances)
	for i := range toPersist {
		if toPersist[i].Token != "" {
			enc, err := s.vault.Encrypt(toPersist[i].Token)
			if err != nil {
				return fmt.Errorf("encrypt forge token: %w", err)
			}
			toPersist[i].Token = enc
		}
	}

	payload := storeFile{Instances: toPersist}
	if payload.Instances == nil {
		payload.Instances = []InstanceConfig{}
	}

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal forge store: %w", err)
	}
	data = append(data, '\n')

	if err := fsutil.WriteFileAtomicWithDir(s.path, data, 0o700, 0o600); err != nil {
		return fmt.Errorf("write forge store file: %w", err)
	}
	return nil
}

func validateProvider(p ProviderType) (ProviderType, error) {
	normalized := ProviderType(strings.ToLower(strings.TrimSpace(string(p))))
	switch normalized {
	case ProviderGitHub, ProviderGitLab:
		return normalized, nil
	default:
		return "", fmt.Errorf("unsupported forge provider %q (expected %q or %q)", p, ProviderGitHub, ProviderGitLab)
	}
}

func hasExplicitNonHTTPScheme(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if !strings.Contains(trimmed, "://") {
		return false
	}
	lower := strings.ToLower(trimmed)
	return !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://")
}

func validateForgeURL(field, rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return fmt.Errorf("forge %s is required", field)
	}
	if hasExplicitNonHTTPScheme(trimmed) {
		return fmt.Errorf("invalid forge %s %q: only http:// and https:// are allowed", field, sanitizeRemoteURLForError(trimmed))
	}
	u, err := url.Parse(trimmed)
	if err != nil || u.Hostname() == "" {
		return fmt.Errorf("invalid forge %s %q", field, sanitizeRemoteURLForError(trimmed))
	}
	if _, err := netguard.ValidateOutboundURL(trimmed, forgeURLPolicy); err != nil {
		return fmt.Errorf("invalid forge %s: %w", field, err)
	}
	return nil
}

func validateBaseURL(baseURL string) error {
	return validateForgeURL("baseUrl", baseURL)
}

func validateAPIBaseURL(apiBaseURL string) error {
	return validateForgeURL("apiBaseUrl", apiBaseURL)
}

func normalizeAPIBaseURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	lower := strings.ToLower(trimmed)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		trimmed = "https://" + strings.TrimLeft(trimmed, "/")
	}
	return strings.TrimRight(trimmed, "/")
}

func defaultInstanceName(provider ProviderType, baseURL string) string {
	if u, err := url.Parse(baseURL); err == nil {
		host := strings.ToLower(u.Hostname())
		switch host {
		case "github.com":
			return "GitHub"
		case "gitlab.com":
			return "GitLab"
		default:
			if host != "" {
				return host
			}
		}
	}
	if provider == ProviderGitHub {
		return "GitHub"
	}
	return "GitLab"
}

func maskInstance(inst InstanceConfig) InstanceConfig {
	inst.HasToken = strings.TrimSpace(inst.Token) != ""
	inst.TokenHint = MaskToken(inst.Token)
	inst.Token = ""
	inst.defaultNamespaceSet = false
	inst.insecureSkipVerifySet = false
	inst.isDefaultSet = false
	return inst
}

func rawInstance(inst InstanceConfig) InstanceConfig {
	inst.HasToken = strings.TrimSpace(inst.Token) != ""
	inst.TokenHint = MaskToken(inst.Token)
	inst.defaultNamespaceSet = false
	inst.insecureSkipVerifySet = false
	inst.isDefaultSet = false
	return inst
}

func cloneInstances(src []InstanceConfig) []InstanceConfig {
	dst := make([]InstanceConfig, len(src))
	copy(dst, src)
	return dst
}
