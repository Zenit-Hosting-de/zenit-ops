package sshclient

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/fsutil"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/secretvault"
)

const (
	vaultKeyFileName        = ".vault.key"
	passphraseVaultFileName = "ssh_key_passphrases.enc"
)

type passphraseVaultData struct {
	Version int               `json:"version"`
	Entries map[string]string `json:"entries"` // keyID -> base64(nonce || AES-256-GCM ciphertext)
}

func (s *Store) passphraseVaultLocked() *secretvault.Vault {
	if s.vault == nil {
		s.vault = secretvault.NewWithKeyFile(s.vaultKeyFile)
	}
	return s.vault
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
	return fsutil.WriteFileAtomicWithDir(s.passphraseVaultFile, raw, 0o700, 0o600)
}

func (s *Store) storeEncryptedPassphraseLocked(keyID, passphrase string) error {
	enc, err := s.passphraseVaultLocked().EncryptRaw(passphrase)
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
	vault := s.passphraseVaultLocked()
	if s.unlockedSigners == nil {
		s.unlockedSigners = make(map[string]ssh.Signer)
	}
	for _, k := range s.keys {
		enc, ok := s.savedPassphrases[k.ID]
		if !ok || enc == "" || k.PrivateKeyPath == "" {
			continue
		}
		passphrase, decErr := vault.DecryptRaw(enc)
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
