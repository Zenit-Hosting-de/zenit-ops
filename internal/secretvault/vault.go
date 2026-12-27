// Package secretvault provides lazy AES-256-GCM encryption at rest compatible
// with Zenit Ops' existing <dataDir>/keys/.vault.key format.
package secretvault

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
)

const (
	// EncryptedPrefix marks values encrypted by Vault.Encrypt.
	EncryptedPrefix = "enc:v1:"
	// KeyFileName is the filename of the 32-byte AES-256 master key.
	KeyFileName = ".vault.key"
	keyByteLen  = 32
)

var (
	keyPathLocksMu sync.Mutex
	keyPathLocks   = map[string]*sync.Mutex{}
)

func keyPathLock(keyFile string) *sync.Mutex {
	cleaned := filepath.Clean(keyFile)
	if abs, err := filepath.Abs(cleaned); err == nil {
		cleaned = abs
	}
	keyPathLocksMu.Lock()
	defer keyPathLocksMu.Unlock()
	mu, ok := keyPathLocks[cleaned]
	if !ok {
		mu = &sync.Mutex{}
		keyPathLocks[cleaned] = mu
	}
	return mu
}

// Vault encrypts and decrypts secrets using AES-256-GCM backed by a key file.
// Keys are loaded lazily and generated only when encrypting non-empty input.
type Vault struct {
	mu      sync.Mutex
	keyFile string
	key     []byte
}

// New creates a Vault storing its master key at <dataDir>/keys/.vault.key.
func New(dataDir string) *Vault {
	return NewWithKeyFile(filepath.Join(strings.TrimSpace(dataDir), "keys", KeyFileName))
}

// NewWithKeyFile creates a Vault using an explicit master key file path.
func NewWithKeyFile(keyFile string) *Vault {
	return &Vault{keyFile: strings.TrimSpace(keyFile)}
}

// IsEncrypted reports whether value carries the EncryptedPrefix marker.
func IsEncrypted(value string) bool {
	return strings.HasPrefix(value, EncryptedPrefix)
}

// Encrypt encrypts plaintext with AES-256-GCM and returns EncryptedPrefix plus
// standard base64(nonce || ciphertext). Empty input returns "" without touching disk.
func (v *Vault) Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	encoded, err := v.EncryptRaw(plaintext)
	if err != nil {
		return "", err
	}
	return EncryptedPrefix + encoded, nil
}

// Decrypt decrypts a value produced by Encrypt. Empty input and legacy plaintext
// values without EncryptedPrefix are returned unchanged without touching disk.
// Encrypted values fail explicitly if the key file is missing or decryption fails.
func (v *Vault) Decrypt(value string) (string, error) {
	if value == "" || !IsEncrypted(value) {
		return value, nil
	}
	payload := strings.TrimPrefix(value, EncryptedPrefix)
	return v.decryptRawRequired(payload)
}

// EncryptRaw encrypts plaintext with AES-256-GCM and returns unprefixed standard
// base64(nonce || ciphertext), matching sshclient's passphrase vault format.
// Empty input returns "" without touching disk.
func (v *Vault) EncryptRaw(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	key, err := v.ensureKey()
	if err != nil {
		return "", err
	}
	return seal(key, plaintext)
}

// DecryptRaw decrypts an unprefixed standard base64(nonce || ciphertext) value
// without creating a new key file if it is missing. Empty input returns "".
func (v *Vault) DecryptRaw(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	return v.decryptRawRequired(encoded)
}

func (v *Vault) decryptRawRequired(encoded string) (string, error) {
	key, err := v.loadKey()
	if err != nil {
		return "", err
	}
	return open(key, encoded)
}

func (v *Vault) loadKey() ([]byte, error) {
	if v == nil || v.keyFile == "" {
		return nil, errors.New("vault key file path is empty")
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.loadKeyLocked()
}

func (v *Vault) loadKeyLocked() ([]byte, error) {
	if len(v.key) == keyByteLen {
		return cloneBytes(v.key), nil
	}
	raw, err := os.ReadFile(v.keyFile)
	if err != nil {
		return nil, fmt.Errorf("read vault key: %w", err)
	}
	key, err := parseKey(raw)
	if err != nil {
		return nil, fmt.Errorf("parse vault key: %w", err)
	}
	v.key = key
	return cloneBytes(v.key), nil
}

func (v *Vault) ensureKey() ([]byte, error) {
	if v == nil || v.keyFile == "" {
		return nil, errors.New("vault key file path is empty")
	}
	v.mu.Lock()
	defer v.mu.Unlock()

	if len(v.key) == keyByteLen {
		return cloneBytes(v.key), nil
	}

	pathMu := keyPathLock(v.keyFile)
	pathMu.Lock()
	defer pathMu.Unlock()

	raw, err := os.ReadFile(v.keyFile)
	if err == nil {
		key, parseErr := parseKey(raw)
		if parseErr != nil {
			return nil, fmt.Errorf("parse vault key: %w", parseErr)
		}
		v.key = key
		return cloneBytes(v.key), nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("read vault key: %w", err)
	}

	key := make([]byte, keyByteLen)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("generate vault key: %w", err)
	}
	if err := writeKeyAtomic(v.keyFile, key); err != nil {
		if errors.Is(err, os.ErrExist) {
			raw, readErr := os.ReadFile(v.keyFile)
			if readErr != nil {
				return nil, fmt.Errorf("read vault key: %w", readErr)
			}
			existing, parseErr := parseKey(raw)
			if parseErr != nil {
				return nil, fmt.Errorf("parse vault key: %w", parseErr)
			}
			v.key = existing
			return cloneBytes(v.key), nil
		}
		return nil, err
	}
	v.key = key
	return cloneBytes(v.key), nil
}

func parseKey(raw []byte) ([]byte, error) {
	trimmed := strings.TrimSpace(string(raw))
	if decoded, err := base64.StdEncoding.DecodeString(trimmed); err == nil && len(decoded) == keyByteLen {
		return decoded, nil
	}
	if len(raw) == keyByteLen {
		return cloneBytes(raw), nil
	}
	return nil, fmt.Errorf("invalid vault key length: expected %d-byte base64 or raw key", keyByteLen)
}

func writeKeyAtomic(keyFile string, key []byte) error {
	dir := filepath.Dir(keyFile)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create vault key dir: %w", err)
	}

	encoded := []byte(base64.StdEncoding.EncodeToString(key) + "\n")
	tmp, err := os.CreateTemp(dir, KeyFileName+".tmp.*")
	if err != nil {
		return fmt.Errorf("create temp vault key: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		_ = os.Remove(tmpName)
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("chmod temp vault key: %w", err)
	}
	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp vault key: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync temp vault key: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp vault key: %w", err)
	}

	if err := os.Link(tmpName, keyFile); err != nil {
		if errors.Is(err, os.ErrExist) {
			return err
		}
		if isHardLinkUnsupported(err) {
			return writeKeyExclusive(keyFile, encoded)
		}
		return fmt.Errorf("commit vault key: %w", err)
	}

	if err := os.Chmod(keyFile, 0o600); err != nil {
		return fmt.Errorf("chmod vault key: %w", err)
	}
	return nil
}

func writeKeyExclusive(keyFile string, encoded []byte) error {
	f, err := os.OpenFile(keyFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return err
		}
		return fmt.Errorf("create vault key: %w", err)
	}
	if _, err := f.Write(encoded); err != nil {
		_ = f.Close()
		_ = os.Remove(keyFile)
		return fmt.Errorf("write vault key: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(keyFile)
		return fmt.Errorf("sync vault key: %w", err)
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(keyFile)
		return fmt.Errorf("close vault key: %w", err)
	}
	if err := os.Chmod(keyFile, 0o600); err != nil {
		return fmt.Errorf("chmod vault key: %w", err)
	}
	return nil
}

func isHardLinkUnsupported(err error) bool {
	return errors.Is(err, errors.ErrUnsupported) ||
		errors.Is(err, syscall.EPERM) ||
		errors.Is(err, syscall.ENOSYS) ||
		errors.Is(err, syscall.EOPNOTSUPP) ||
		errors.Is(err, syscall.EXDEV)
}

func seal(key []byte, plaintext string) (string, error) {
	block, err := aes.NewCipher(key)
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

func open(key []byte, encoded string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonceSize := gcm.NonceSize()
	if len(raw) < nonceSize+gcm.Overhead() {
		return "", errors.New("invalid ciphertext")
	}
	nonce, ciphertext := raw[:nonceSize], raw[nonceSize:]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt ciphertext: %w", err)
	}
	return string(plain), nil
}

func cloneBytes(in []byte) []byte {
	out := make([]byte, len(in))
	copy(out, in)
	return out
}
