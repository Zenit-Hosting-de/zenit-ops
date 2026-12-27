package sshclient

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
)

// SSHKey represents metadata for a managed or externally referenced SSH private key.
// Private key bytes and passphrases are NEVER serialized into ssh_keys.json or returned by any API endpoint.
type SSHKey struct {
	ID                 string    `json:"id"`
	Name               string    `json:"name"`
	Algorithm          string    `json:"algorithm"`
	PrivateKeyPath     string    `json:"privateKeyPath"`
	PublicKey          string    `json:"publicKey"`
	Fingerprint        string    `json:"fingerprint"`
	Managed            bool      `json:"managed"`
	Encrypted          bool      `json:"encrypted,omitempty"`
	Unlocked           bool      `json:"unlocked,omitempty"`
	HasSavedPassphrase bool      `json:"hasSavedPassphrase,omitempty"`
	CreatedAt          time.Time `json:"createdAt"`
}

// DiscoveredKey describes a local SSH key found in ~/.ssh during auto-discovery.
type DiscoveredKey struct {
	Name           string `json:"name"`
	PrivateKeyPath string `json:"privateKeyPath"`
	Algorithm      string `json:"algorithm"`
	PublicKey      string `json:"publicKey"`
	Fingerprint    string `json:"fingerprint"`
	Encrypted      bool   `json:"encrypted"`
}

func (s *Store) loadKeys() error {
	raw, err := os.ReadFile(s.keysFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return s.saveKeysLocked()
		}
		return err
	}
	var loaded []SSHKey
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return err
	}
	if loaded == nil {
		loaded = []SSHKey{}
	}
	s.keys = loaded
	return nil
}

func (s *Store) saveKeysLocked() error {
	raw, err := json.MarshalIndent(s.keys, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFileAtomicWithDir(s.keysFile, raw, 0o700, 0o600)
}

// ListKeys returns all registered SSH keys (public metadata only + live unlock & saved-passphrase status).
func (s *Store) ListKeys() []SSHKey {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]SSHKey, len(s.keys))
	for i, k := range s.keys {
		if _, ok := s.unlockedSigners[k.ID]; ok {
			k.Unlocked = true
		}
		if _, ok := s.savedPassphrases[k.ID]; ok {
			k.HasSavedPassphrase = true
		}
		if !k.Encrypted && k.PrivateKeyPath != "" {
			if raw, err := os.ReadFile(expandKeyPath(k.PrivateKeyPath)); err == nil {
				if _, pErr := ssh.ParsePrivateKey(raw); pErr != nil {
					var passErr *ssh.PassphraseMissingError
					if errors.As(pErr, &passErr) {
						k.Encrypted = true
					}
				}
			}
		}
		out[i] = k
	}
	return out
}

// UnlockKey decrypts a passphrase-protected SSH key into session-only RAM (never persisted to disk).
func (s *Store) UnlockKey(keyID, passphrase string) error {
	return s.UnlockKeyWithOptions(keyID, passphrase, false)
}

// UnlockKeyWithOptions decrypts a passphrase-protected SSH key into RAM and, when remember is true,
// stores the passphrase encrypted with AES-256-GCM in the local vault (0600) so the key auto-unlocks
// across restarts.
func (s *Store) UnlockKeyWithOptions(keyID, passphrase string, remember bool) error {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return errors.New("keyId is required")
	}
	if passphrase == "" {
		return errors.New("passphrase is required")
	}

	k, ok := s.GetKey(keyID)
	if !ok {
		return fmt.Errorf("ssh key %q not found", keyID)
	}
	resolved := expandKeyPath(k.PrivateKeyPath)
	raw, err := os.ReadFile(resolved)
	if err != nil {
		return fmt.Errorf("read key file: %w", err)
	}
	signer, err := ssh.ParsePrivateKeyWithPassphrase(raw, []byte(passphrase))
	if err != nil {
		return fmt.Errorf("Passphrase ungültig oder Key konnte nicht entsperrt werden: %w", err)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if remember {
		if err := s.storeEncryptedPassphraseLocked(k.ID, passphrase); err != nil {
			return fmt.Errorf("Passphrase konnte nicht im Vault gespeichert werden: %w", err)
		}
	}
	if s.unlockedSigners == nil {
		s.unlockedSigners = make(map[string]ssh.Signer)
	}
	s.unlockedSigners[k.ID] = signer
	if resolved != "" {
		s.unlockedSigners["path:"+filepath.Clean(resolved)] = signer
	}
	return nil
}

// LockKey removes a previously unlocked SSH key signer from memory.
func (s *Store) LockKey(keyID string) {
	_ = s.LockKeyWithOptions(keyID, false)
}

// LockKeyWithOptions removes a previously unlocked SSH key signer from memory and,
// when forgetPassphrase is true, also deletes any encrypted passphrase persisted for keyID.
func (s *Store) LockKeyWithOptions(keyID string, forgetPassphrase bool) error {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.unlockedSigners, keyID)
	for _, k := range s.keys {
		if k.ID == keyID && k.PrivateKeyPath != "" {
			delete(s.unlockedSigners, "path:"+filepath.Clean(expandKeyPath(k.PrivateKeyPath)))
		}
	}
	if forgetPassphrase {
		if _, ok := s.savedPassphrases[keyID]; ok {
			delete(s.savedPassphrases, keyID)
			return s.savePassphrasesLocked()
		}
	}
	return nil
}

func (s *Store) getUnlockedSigner(keyID, keyPath string) ssh.Signer {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.unlockedSigners == nil {
		return nil
	}
	if keyID != "" {
		if sig, ok := s.unlockedSigners[keyID]; ok {
			return sig
		}
	}
	if keyPath != "" {
		if sig, ok := s.unlockedSigners["path:"+filepath.Clean(expandKeyPath(keyPath))]; ok {
			return sig
		}
	}
	return nil
}

// GetKey retrieves an SSH key by ID.
func (s *Store) GetKey(id string) (SSHKey, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, k := range s.keys {
		if k.ID == id {
			if _, ok := s.unlockedSigners[k.ID]; ok {
				k.Unlocked = true
			}
			if _, ok := s.savedPassphrases[k.ID]; ok {
				k.HasSavedPassphrase = true
			}
			return k, true
		}
	}
	return SSHKey{}, false
}

// GenerateEd25519Key generates a new OpenSSH Ed25519 key pair natively in Go, stores the private key
// with 0600 permissions inside ~/.zenit-ops/keys/, and returns the key metadata + public key.
func (s *Store) GenerateEd25519Key(name, comment string) (SSHKey, error) {
	return s.GenerateEd25519KeyWithPassphrase(name, comment, "", false)
}

// GenerateEd25519KeyWithPassphrase generates a new OpenSSH Ed25519 key pair, optionally encrypted with
// passphrase. When passphrase is non-empty and savePassphrase is true, the passphrase is encrypted with
// AES-256-GCM in the local vault so the key auto-unlocks across restarts.
func (s *Store) GenerateEd25519KeyWithPassphrase(name, comment, passphrase string, savePassphrase bool) (SSHKey, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return SSHKey{}, errors.New("key name is required")
	}
	comment = strings.TrimSpace(comment)
	if comment == "" {
		comment = "zenit-ops:" + sanitizeKeyName(name)
	}

	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return SSHKey{}, fmt.Errorf("generate ed25519 key: %w", err)
	}

	var pemBlock *pem.Block
	encrypted := false
	if passphrase != "" {
		pemBlock, err = ssh.MarshalPrivateKeyWithPassphrase(priv, comment, []byte(passphrase))
		encrypted = true
	} else {
		pemBlock, err = ssh.MarshalPrivateKey(priv, comment)
	}
	if err != nil {
		return SSHKey{}, fmt.Errorf("marshal openssh private key: %w", err)
	}
	privBytes := pem.EncodeToMemory(pemBlock)

	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		return SSHKey{}, fmt.Errorf("derive ssh public key: %w", err)
	}
	pubLine := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))) + " " + comment
	fp := ssh.FingerprintSHA256(sshPub)

	var unlockedSigner ssh.Signer
	if encrypted {
		unlockedSigner, err = ssh.NewSignerFromKey(priv)
		if err != nil {
			return SSHKey{}, fmt.Errorf("create signer from generated key: %w", err)
		}
	}

	keyID := newKeyID()
	if err := os.MkdirAll(s.keysDir, 0o700); err != nil {
		return SSHKey{}, fmt.Errorf("create keys dir: %w", err)
	}
	privPath := filepath.Join(s.keysDir, keyID)
	pubPath := privPath + ".pub"
	if err := fsutil.WriteFileAtomic(privPath, privBytes, 0o600); err != nil {
		return SSHKey{}, fmt.Errorf("write private key: %w", err)
	}
	_ = fsutil.WriteFileAtomic(pubPath, []byte(pubLine+"\n"), 0o644)

	stored := SSHKey{
		ID:             keyID,
		Name:           name,
		Algorithm:      "ssh-ed25519",
		PrivateKeyPath: privPath,
		PublicKey:      pubLine,
		Fingerprint:    fp,
		Managed:        true,
		Encrypted:      encrypted,
		CreatedAt:      time.Now().UTC(),
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if encrypted && savePassphrase {
		if err := s.storeEncryptedPassphraseLocked(keyID, passphrase); err != nil {
			_ = os.Remove(privPath)
			_ = os.Remove(pubPath)
			return SSHKey{}, fmt.Errorf("save encrypted passphrase: %w", err)
		}
	}
	s.keys = append(s.keys, stored)
	if err := s.saveKeysLocked(); err != nil {
		return SSHKey{}, err
	}
	if unlockedSigner != nil {
		if s.unlockedSigners == nil {
			s.unlockedSigners = make(map[string]ssh.Signer)
		}
		s.unlockedSigners[keyID] = unlockedSigner
		s.unlockedSigners["path:"+filepath.Clean(privPath)] = unlockedSigner
	}

	out := stored
	if unlockedSigner != nil {
		out.Unlocked = true
	}
	if encrypted && savePassphrase {
		out.HasSavedPassphrase = true
	}
	return out, nil
}

// ImportKey registers either an existing local key path (e.g. ~/.ssh/id_ed25519) or imports
// raw OpenSSH/PEM private key content securely into ~/.zenit-ops/keys/ with 0600 permissions.
func (s *Store) ImportKey(name, rawPrivateKey, existingPath string) (SSHKey, error) {
	return s.ImportKeyWithPassphrase(name, rawPrivateKey, existingPath, "", false)
}

// ImportKeyWithPassphrase registers a local key path or imports raw PEM/OpenSSH private key content,
// supporting passphrase-protected keys and optional AES-256-GCM encrypted passphrase persistence.
func (s *Store) ImportKeyWithPassphrase(name, rawPrivateKey, existingPath, passphrase string, savePassphrase bool) (SSHKey, error) {
	name = strings.TrimSpace(name)
	rawPrivateKey = strings.TrimSpace(rawPrivateKey)
	existingPath = strings.TrimSpace(existingPath)
	if name == "" {
		return SSHKey{}, errors.New("key name is required")
	}
	if rawPrivateKey == "" && existingPath == "" {
		return SSHKey{}, errors.New("either privateKey content or privateKeyPath is required")
	}

	keyID := newKeyID()
	var privBytes []byte
	var finalPath string
	var managedPath string
	var managed bool
	var encrypted bool
	var pubKey ssh.PublicKey
	var pubLine string
	var unlockedSigner ssh.Signer

	readCompanionPub := func(keyFile string) ([]byte, error) {
		return fsutil.ReadFileInRoot(filepath.Dir(keyFile), filepath.Base(keyFile)+".pub", maxSSHKeyImportBytes)
	}

	if rawPrivateKey != "" {
		privBytes = []byte(rawPrivateKey + "\n")
		managed = true
	} else {
		resolved, raw, err := readExistingKeyFile(existingPath)
		if err != nil {
			return SSHKey{}, err
		}
		privBytes = raw
		finalPath = resolved
		managed = false
	}

	signer, err := ssh.ParsePrivateKey(privBytes)
	if err != nil {
		var passErr *ssh.PassphraseMissingError
		if errors.As(err, &passErr) {
			encrypted = true
			if passphrase != "" {
				decSigner, decErr := ssh.ParsePrivateKeyWithPassphrase(privBytes, []byte(passphrase))
				if decErr != nil {
					return SSHKey{}, fmt.Errorf("Passphrase ungültig oder Private Key konnte nicht entsperrt werden: %w", decErr)
				}
				unlockedSigner = decSigner
				pubKey = decSigner.PublicKey()
				pubLine = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pubKey)))
				if !managed {
					if pubRaw, pErr := readCompanionPub(finalPath); pErr == nil && strings.TrimSpace(string(pubRaw)) != "" {
						pubLine = strings.TrimSpace(string(pubRaw))
					}
				}
			} else if !managed {
				// Passphrase-protected local key without passphrase supplied at import time:
				// derive public key metadata from the companion .pub file so it can be unlocked later.
				pubRaw, pErr := readCompanionPub(finalPath)
				if pErr != nil || strings.TrimSpace(string(pubRaw)) == "" {
					return SSHKey{}, fmt.Errorf("Passphrase-geschützter Key benötigt entweder die Passphrase beim Import oder eine %s.pub Datei: %w", finalPath, err)
				}
				parsedPub, _, _, _, parsePubErr := ssh.ParseAuthorizedKey(pubRaw)
				if parsePubErr != nil {
					return SSHKey{}, fmt.Errorf("parse companion public key %s.pub: %w", finalPath, parsePubErr)
				}
				pubKey = parsedPub
				pubLine = strings.TrimSpace(string(pubRaw))
			} else {
				return SSHKey{}, fmt.Errorf("Passphrase-geschützter Private Key erkannt — bitte gib die Passphrase beim Import an: %w", err)
			}
		} else {
			return SSHKey{}, fmt.Errorf("parse SSH private key: %w", err)
		}
	} else {
		pubKey = signer.PublicKey()
		pubLine = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pubKey)))
		if !managed {
			if pubRaw, pErr := readCompanionPub(finalPath); pErr == nil && strings.TrimSpace(string(pubRaw)) != "" {
				pubLine = strings.TrimSpace(string(pubRaw))
			}
		}
	}

	if managed {
		if err := os.MkdirAll(s.keysDir, 0o700); err != nil {
			return SSHKey{}, fmt.Errorf("create keys dir: %w", err)
		}
		managedPath = filepath.Join(s.keysDir, keyID)
		finalPath = managedPath
		if err := fsutil.WriteFileAtomic(managedPath, privBytes, 0o600); err != nil {
			return SSHKey{}, fmt.Errorf("write imported private key: %w", err)
		}
		_ = fsutil.WriteFileAtomic(managedPath+".pub", []byte(pubLine+"\n"), 0o644)
	}

	stored := SSHKey{
		ID:             keyID,
		Name:           name,
		Algorithm:      pubKey.Type(),
		PrivateKeyPath: finalPath,
		PublicKey:      pubLine,
		Fingerprint:    ssh.FingerprintSHA256(pubKey),
		Managed:        managed,
		Encrypted:      encrypted,
		CreatedAt:      time.Now().UTC(),
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if encrypted && passphrase != "" && savePassphrase {
		if err := s.storeEncryptedPassphraseLocked(keyID, passphrase); err != nil {
			if managedPath != "" {
				_ = os.Remove(managedPath)
				_ = os.Remove(managedPath + ".pub")
			}
			return SSHKey{}, fmt.Errorf("save encrypted passphrase: %w", err)
		}
	}
	s.keys = append(s.keys, stored)
	if err := s.saveKeysLocked(); err != nil {
		return SSHKey{}, err
	}
	if unlockedSigner != nil {
		if s.unlockedSigners == nil {
			s.unlockedSigners = make(map[string]ssh.Signer)
		}
		s.unlockedSigners[keyID] = unlockedSigner
		if finalPath != "" {
			s.unlockedSigners["path:"+filepath.Clean(finalPath)] = unlockedSigner
		}
	}

	out := stored
	if unlockedSigner != nil {
		out.Unlocked = true
	}
	if encrypted && passphrase != "" && savePassphrase {
		out.HasSavedPassphrase = true
	}
	return out, nil
}

// DeleteKey removes a key from the store (and deletes its managed private key file and any saved passphrase).
func (s *Store) DeleteKey(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, k := range s.keys {
		if k.ID == id {
			if k.Managed && k.PrivateKeyPath != "" {
				_ = os.Remove(k.PrivateKeyPath)
				_ = os.Remove(k.PrivateKeyPath + ".pub")
			}
			delete(s.unlockedSigners, id)
			if k.PrivateKeyPath != "" {
				delete(s.unlockedSigners, "path:"+filepath.Clean(expandKeyPath(k.PrivateKeyPath)))
			}
			if _, ok := s.savedPassphrases[id]; ok {
				delete(s.savedPassphrases, id)
				_ = s.savePassphrasesLocked()
			}
			s.keys = append(s.keys[:i], s.keys[i+1:]...)
			// Clear references on hosts and groups
			for hi := range s.hosts {
				if s.hosts[hi].KeyID == id {
					s.hosts[hi].KeyID = ""
				}
			}
			for gi := range s.groups {
				if s.groups[gi].DefaultKeyID == id {
					s.groups[gi].DefaultKeyID = ""
				}
			}
			_ = s.saveLocked()
			_ = s.saveGroupsLocked()
			return s.saveKeysLocked()
		}
	}
	return errors.New("ssh key not found")
}

// DiscoverLocalKeys scans ~/.ssh for usable private keys so users can register them in 1 click.
func DiscoverLocalKeys() []DiscoveredKey {
	home, err := os.UserHomeDir()
	if err != nil {
		return []DiscoveredKey{}
	}
	sshDir := filepath.Join(home, ".ssh")
	entries, err := os.ReadDir(sshDir)
	if err != nil {
		return []DiscoveredKey{}
	}

	out := make([]DiscoveredKey, 0)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		lower := strings.ToLower(name)
		if strings.HasSuffix(lower, ".pub") || lower == "known_hosts" || lower == "known_hosts.old" || lower == "config" || lower == "authorized_keys" {
			continue
		}
		fullPath := filepath.Join(sshDir, name)
		raw, err := os.ReadFile(fullPath)
		if err != nil || len(raw) > 32768 {
			continue
		}
		if !strings.Contains(string(raw), "PRIVATE KEY") {
			continue
		}
		dk := DiscoveredKey{
			Name:           name,
			PrivateKeyPath: fullPath,
		}
		signer, parseErr := ssh.ParsePrivateKey(raw)
		if parseErr != nil {
			var passErr *ssh.PassphraseMissingError
			if errors.As(parseErr, &passErr) {
				dk.Encrypted = true
				dk.Algorithm = "encrypted"
				if pubRaw, pErr := os.ReadFile(fullPath + ".pub"); pErr == nil {
					dk.PublicKey = strings.TrimSpace(string(pubRaw))
					if pk, _, _, _, pkErr := ssh.ParseAuthorizedKey(pubRaw); pkErr == nil {
						dk.Algorithm = pk.Type()
						dk.Fingerprint = ssh.FingerprintSHA256(pk)
					}
				}
				out = append(out, dk)
			}
			continue
		}
		pk := signer.PublicKey()
		dk.Algorithm = pk.Type()
		dk.Fingerprint = ssh.FingerprintSHA256(pk)
		dk.PublicKey = strings.TrimSpace(string(ssh.MarshalAuthorizedKey(pk)))
		out = append(out, dk)
	}
	return out
}

const maxSSHKeyImportBytes = 256 * 1024

func expandKeyPath(rawPath string) string {
	p := strings.TrimSpace(rawPath)
	if strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~/"))
		}
	}
	return p
}

func readExistingKeyFile(existingPath string) (string, []byte, error) {
	trimmed := strings.TrimSpace(existingPath)
	if trimmed == "" {
		return "", nil, errors.New("SSH key path must not be empty")
	}
	if strings.ContainsRune(trimmed, 0) {
		return "", nil, errors.New("SSH key path must not contain NUL bytes")
	}
	for _, seg := range strings.Split(filepath.ToSlash(trimmed), "/") {
		if seg == ".." {
			return "", nil, fmt.Errorf("SSH key path must not contain traversal segments: %q", existingPath)
		}
	}
	expanded := expandKeyPath(trimmed)
	abs, err := filepath.Abs(expanded)
	if err != nil {
		return "", nil, fmt.Errorf("resolve key path %q: %w", existingPath, err)
	}
	resolved := filepath.Clean(abs)
	f, err := os.OpenInRoot(filepath.Dir(resolved), filepath.Base(resolved))
	if err != nil {
		return "", nil, fmt.Errorf("open key file %s: %w", resolved, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", nil, fmt.Errorf("stat key file %s: %w", resolved, err)
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("SSH key path %s is not a regular file", resolved)
	}
	if info.Size() > maxSSHKeyImportBytes {
		return "", nil, fmt.Errorf("SSH key file %s exceeds max size (%d bytes)", resolved, maxSSHKeyImportBytes)
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxSSHKeyImportBytes+1))
	if err != nil {
		return "", nil, fmt.Errorf("read key file %s: %w", resolved, err)
	}
	if int64(len(raw)) > maxSSHKeyImportBytes {
		return "", nil, fmt.Errorf("SSH key file %s exceeds max size (%d bytes)", resolved, maxSSHKeyImportBytes)
	}
	return resolved, raw, nil
}

func sanitizeKeyName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteByte('-')
		}
	}
	if b.Len() == 0 {
		return "key"
	}
	return b.String()
}

// AssignKeyToHosts assigns an existing vault SSH key to one or more SSH hosts at once,
// clearing any legacy manual KeyPath override on those hosts so they all share the vault key.
func (s *Store) AssignKeyToHosts(keyID string, hostIDs []string) ([]Host, error) {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return nil, errors.New("keyId is required")
	}
	if len(hostIDs) == 0 {
		return nil, errors.New("at least one hostId is required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	keyFound := false
	for _, k := range s.keys {
		if k.ID == keyID {
			keyFound = true
			break
		}
	}
	if !keyFound {
		return nil, fmt.Errorf("ssh key %q not found", keyID)
	}

	want := make(map[string]bool, len(hostIDs))
	for _, id := range hostIDs {
		if trimmed := strings.TrimSpace(id); trimmed != "" {
			want[trimmed] = true
		}
	}
	if len(want) == 0 {
		return nil, errors.New("at least one valid hostId is required")
	}

	updated := make([]Host, 0, len(want))
	for i := range s.hosts {
		if want[s.hosts[i].ID] {
			s.hosts[i].KeyID = keyID
			s.hosts[i].KeyPath = ""
			updated = append(updated, s.hosts[i])
		}
	}
	if len(updated) == 0 {
		return nil, errors.New("no matching ssh hosts found")
	}
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	return updated, nil
}

func newKeyID() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	return "key-" + hex.EncodeToString(b[:])
}
