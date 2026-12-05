package sshclient

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"
)

const (
	vaultKeyFileName        = ".vault.key"
	passphraseVaultFileName = "ssh_key_passphrases.enc"
)

type passphraseVaultData struct {
	Version int               `json:"version"`
	Entries map[string]string `json:"entries"` // keyID -> base64(nonce || AES-256-GCM ciphertext)
}

func (s *Store) ensureVaultKeyLocked() ([]byte, error) {
	if len(s.vaultKey) == 32 {
		return s.vaultKey, nil
	}
	if raw, err := os.ReadFile(s.vaultKeyFile); err == nil {
		if decoded, decErr := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw))); decErr == nil && len(decoded) == 32 {
			s.vaultKey = decoded
			return s.vaultKey, nil
		}
		if len(raw) == 32 {
			s.vaultKey = raw
			return s.vaultKey, nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read vault key: %w", err)
	}

	if err := os.MkdirAll(filepath.Dir(s.vaultKeyFile), 0o700); err != nil {
		return nil, fmt.Errorf("create vault key dir: %w", err)
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate vault key: %w", err)
	}
	encoded := []byte(base64.StdEncoding.EncodeToString(key) + "\n")
	tmp := s.vaultKeyFile + ".tmp"
	if err := os.WriteFile(tmp, encoded, 0o600); err != nil {
		return nil, fmt.Errorf("write vault key: %w", err)
	}
	if err := os.Rename(tmp, s.vaultKeyFile); err != nil {
		_ = os.Remove(tmp)
		return nil, fmt.Errorf("commit vault key: %w", err)
	}
	s.vaultKey = key
	return s.vaultKey, nil
}

func encryptPassphrase(vaultKey []byte, plaintext string) (string, error) {
	block, err := aes.NewCipher(vaultKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func decryptPassphrase(vaultKey []byte, encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(vaultKey)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize {
		return "", errors.New("invalid ciphertext")
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

func (s *Store) loadPassphrases() error {
	raw, err := os.ReadFile(s.passphraseVaultFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			s.savedPassphrases = make(map[string]string)
			return nil
		}
		return err
	}
	var data passphraseVaultData
	if err := json.Unmarshal(raw, &data); err != nil {
		return err
	}
	if data.Entries == nil {
		data.Entries = make(map[string]string)
	}
	s.savedPassphrases = data.Entries
	return nil
}

func (s *Store) savePassphrasesLocked() error {
	if len(s.savedPassphrases) == 0 {
		if err := os.Remove(s.passphraseVaultFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	data := passphraseVaultData{
		Version: 1,
		Entries: s.savedPassphrases,
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.passphraseVaultFile + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.passphraseVaultFile)
}

func (s *Store) storeEncryptedPassphraseLocked(keyID, passphrase string) error {
	vaultKey, err := s.ensureVaultKeyLocked()
	if err != nil {
		return err
	}
	enc, err := encryptPassphrase(vaultKey, passphrase)
	if err != nil {
		return fmt.Errorf("encrypt passphrase: %w", err)
	}
	if s.savedPassphrases == nil {
		s.savedPassphrases = make(map[string]string)
	}
	s.savedPassphrases[keyID] = enc
	return s.savePassphrasesLocked()
}

// autoUnlockSavedPassphrases decrypts any persisted SSH key passphrases on startup
// and populates unlockedSigners in RAM so SSH & K8s-over-SSH work seamlessly across restarts.
func (s *Store) autoUnlockSavedPassphrases() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.savedPassphrases) == 0 {
		return
	}
	vaultKey, err := s.ensureVaultKeyLocked()
	if err != nil {
		return
	}
	if s.unlockedSigners == nil {
		s.unlockedSigners = make(map[string]ssh.Signer)
	}
	for _, k := range s.keys {
		enc, ok := s.savedPassphrases[k.ID]
		if !ok || enc == "" || k.PrivateKeyPath == "" {
			continue
		}
		passphrase, decErr := decryptPassphrase(vaultKey, enc)
		if decErr != nil || passphrase == "" {
			continue
		}
		resolved := expandKeyPath(k.PrivateKeyPath)
		raw, readErr := os.ReadFile(resolved)
		if readErr != nil {
			continue
		}
		signer, parseErr := ssh.ParsePrivateKeyWithPassphrase(raw, []byte(passphrase))
		if parseErr != nil {
			continue
		}
		s.unlockedSigners[k.ID] = signer
		if resolved != "" {
			s.unlockedSigners["path:"+filepath.Clean(resolved)] = signer
		}
	}
}

// HasSavedPassphrase reports whether an encrypted passphrase is persisted for keyID.
func (s *Store) HasSavedPassphrase(keyID string) bool {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.savedPassphrases[keyID]
	return ok
}

// DeleteKeyPassphrase removes any persisted passphrase for keyID and locks its in-memory signer.
func (s *Store) DeleteKeyPassphrase(keyID string) error {
	keyID = strings.TrimSpace(keyID)
	if keyID == "" {
		return errors.New("keyId is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	found := false
	for _, k := range s.keys {
		if k.ID == keyID {
			found = true
			if k.PrivateKeyPath != "" {
				delete(s.unlockedSigners, "path:"+filepath.Clean(expandKeyPath(k.PrivateKeyPath)))
			}
			break
		}
	}
	if !found {
		return fmt.Errorf("ssh key %q not found", keyID)
	}
	delete(s.unlockedSigners, keyID)
	if _, ok := s.savedPassphrases[keyID]; ok {
		delete(s.savedPassphrases, keyID)
		return s.savePassphrasesLocked()
	}
	return nil
}
