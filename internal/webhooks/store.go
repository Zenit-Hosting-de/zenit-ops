package webhooks

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

var (
	// ErrInvalidWorkspaceID is returned when a workspace identifier is empty or contains unsafe path characters.
	ErrInvalidWorkspaceID = errors.New("invalid workspace id")
)

type workspaceState struct {
	Config     Config     `json:"config"`
	Deliveries []Delivery `json:"deliveries"`
	// Rejected holds deliveries refused before authentication, kept apart so spam cannot evict real entries.
	Rejected []Delivery `json:"rejected,omitempty"`
	// SeenKeys remembers recent delivery IDs and body hashes (newest last) for replay protection.
	SeenKeys []string `json:"seenKeys,omitempty"`
}

const (
	maxRejectedDeliveries = 5
	maxSeenKeys           = 1000
)

// Store persists per-workspace webhook configuration and recent delivery logs
// atomically under <dataDir>/webhooks/<wsID>.json with 0600 permissions.
type Store struct {
	mu  sync.RWMutex
	dir string
}

// NewStore creates or opens a webhook store under <dataDir>/webhooks.
func NewStore(dataDir string) (*Store, error) {
	dataDir = strings.TrimSpace(dataDir)
	if dataDir == "" {
		return nil, errors.New("webhooks: dataDir is required")
	}
	dir := filepath.Join(dataDir, "webhooks")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("webhooks: create store directory: %w", err)
	}
	return &Store{dir: dir}, nil
}

func validateWorkspaceID(wsID string) (string, error) {
	wsID = strings.TrimSpace(wsID)
	if wsID == "" || strings.ContainsAny(wsID, `/\`) || strings.Contains(wsID, "..") || strings.ContainsRune(wsID, 0) {
		return "", fmt.Errorf("%w: %q", ErrInvalidWorkspaceID, wsID)
	}
	return wsID, nil
}

func (s *Store) filePath(wsID string) string {
	return filepath.Join(s.dir, wsID+".json")
}

func (s *Store) loadLocked(wsID string) (workspaceState, error) {
	path := s.filePath(wsID)
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return workspaceState{
				Deliveries: []Delivery{},
			}, nil
		}
		return workspaceState{}, fmt.Errorf("webhooks: read state for %s: %w", wsID, err)
	}
	var st workspaceState
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &st); err != nil {
			return workspaceState{}, fmt.Errorf("webhooks: decode state for %s: %w", wsID, err)
		}
	}
	if st.Deliveries == nil {
		st.Deliveries = []Delivery{}
	}
	st.Config.HasSecret = strings.TrimSpace(st.Config.Secret) != ""
	return st, nil
}

func (s *Store) saveLocked(wsID string, st workspaceState) error {
	if st.Deliveries == nil {
		st.Deliveries = []Delivery{}
	}
	if len(st.Deliveries) > MaxDeliveries {
		st.Deliveries = st.Deliveries[:MaxDeliveries]
	}
	st.Config.HasSecret = strings.TrimSpace(st.Config.Secret) != ""

	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return fmt.Errorf("webhooks: encode state for %s: %w", wsID, err)
	}
	data = append(data, '\n')

	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return fmt.Errorf("webhooks: ensure store directory: %w", err)
	}

	if err := config.WriteFileAtomic(s.filePath(wsID), data, 0o600); err != nil {
		return fmt.Errorf("webhooks: write state file: %w", err)
	}
	return nil
}

// GetConfig returns the webhook configuration for wsID (defaults if not yet saved).
func (s *Store) GetConfig(wsID string) (Config, error) {
	id, err := validateWorkspaceID(wsID)
	if err != nil {
		return Config{}, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	st, err := s.loadLocked(id)
	if err != nil {
		return Config{}, err
	}
	return st.Config, nil
}

// SetConfig updates and persists the webhook configuration for wsID.
// If cfg.Secret is empty or equals RedactedSecretMask ("••••••••"), any existing secret is preserved.
func (s *Store) SetConfig(wsID string, cfg Config) (Config, error) {
	id, err := validateWorkspaceID(wsID)
	if err != nil {
		return Config{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.loadLocked(id)
	if err != nil {
		return Config{}, err
	}

	incomingSecret := strings.TrimSpace(cfg.Secret)
	if incomingSecret == "" || incomingSecret == RedactedSecretMask {
		cfg.Secret = st.Config.Secret
	} else {
		cfg.Secret = incomingSecret
	}
	cfg.HasSecret = strings.TrimSpace(cfg.Secret) != ""
	cfg.IssueLabelFilter = strings.TrimSpace(cfg.IssueLabelFilter)
	cfg.UpdatedAt = time.Now().UTC()

	st.Config = cfg
	if err := s.saveLocked(id, st); err != nil {
		return Config{}, err
	}
	return st.Config, nil
}

// RecordDelivery stores a webhook delivery at the front of the workspace delivery log,
// keeping at most MaxDeliveries (50) entries.
func (s *Store) RecordDelivery(wsID string, d Delivery) (Delivery, error) {
	id, err := validateWorkspaceID(wsID)
	if err != nil {
		return Delivery{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.loadLocked(id)
	if err != nil {
		return Delivery{}, err
	}

	if strings.TrimSpace(d.ID) == "" {
		d.ID = newDeliveryID()
	}
	// Rejected deliveries are logged before authentication; EventType is the raw event header (up to 1 MiB).
	d.EventType = config.TruncateRunes(d.EventType, 128)
	d.Summary = config.TruncateRunes(d.Summary, 1024)
	d.WorkspaceID = id
	if d.ReceivedAt.IsZero() {
		d.ReceivedAt = time.Now().UTC()
	}

	deliveries := make([]Delivery, 0, len(st.Deliveries)+1)
	deliveries = append(deliveries, d)
	deliveries = append(deliveries, st.Deliveries...)
	if len(deliveries) > MaxDeliveries {
		deliveries = deliveries[:MaxDeliveries]
	}
	st.Deliveries = deliveries

	if err := s.saveLocked(id, st); err != nil {
		return Delivery{}, err
	}
	return d, nil
}

// RecordRejected logs a delivery refused before authentication in a small separate list,
// coalescing it into the newest entry when provider and reason match.
func (s *Store) RecordRejected(wsID string, d Delivery) error {
	id, err := validateWorkspaceID(wsID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.loadLocked(id)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if len(st.Rejected) > 0 && st.Rejected[0].Provider == d.Provider && st.Rejected[0].ActionTaken == d.ActionTaken {
		st.Rejected[0].Count = max(st.Rejected[0].Count, 1) + 1
		st.Rejected[0].ReceivedAt = now
	} else {
		d.ID = newDeliveryID()
		d.EventType = config.TruncateRunes(d.EventType, 128)
		d.Summary = config.TruncateRunes(d.Summary, 1024)
		d.WorkspaceID = id
		d.ReceivedAt = now
		d.Count = 1
		st.Rejected = append([]Delivery{d}, st.Rejected...)
		if len(st.Rejected) > maxRejectedDeliveries {
			st.Rejected = st.Rejected[:maxRejectedDeliveries]
		}
	}
	return s.saveLocked(id, st)
}

// MarkSeen atomically records the given delivery keys and reports whether any of them was seen before.
func (s *Store) MarkSeen(wsID string, keys ...string) (bool, error) {
	id, err := validateWorkspaceID(wsID)
	if err != nil {
		return false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.loadLocked(id)
	if err != nil {
		return false, err
	}
	for _, k := range keys {
		if k != "" && slices.Contains(st.SeenKeys, k) {
			return true, nil
		}
	}
	for _, k := range keys {
		if k != "" {
			st.SeenKeys = append(st.SeenKeys, k)
		}
	}
	if len(st.SeenKeys) > maxSeenKeys {
		st.SeenKeys = st.SeenKeys[len(st.SeenKeys)-maxSeenKeys:]
	}
	return false, s.saveLocked(id, st)
}

// ForgetSeen removes delivery keys again, so a provider retry of a delivery that failed is processed.
func (s *Store) ForgetSeen(wsID string, keys ...string) error {
	id, err := validateWorkspaceID(wsID)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	st, err := s.loadLocked(id)
	if err != nil {
		return err
	}
	st.SeenKeys = slices.DeleteFunc(st.SeenKeys, func(k string) bool { return slices.Contains(keys, k) })
	return s.saveLocked(id, st)
}

// ListDeliveries returns the recent webhook deliveries for wsID (newest first).
func (s *Store) ListDeliveries(wsID string) ([]Delivery, error) {
	id, err := validateWorkspaceID(wsID)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	st, err := s.loadLocked(id)
	if err != nil {
		return nil, err
	}
	out := append(slices.Clone(st.Deliveries), st.Rejected...)
	slices.SortStableFunc(out, func(a, b Delivery) int { return b.ReceivedAt.Compare(a.ReceivedAt) })
	return out, nil
}

func newDeliveryID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return fmt.Sprintf("whd_%d", time.Now().UnixNano())
	}
	return "whd_" + hex.EncodeToString(buf[:])
}
