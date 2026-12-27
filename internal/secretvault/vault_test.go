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
	"testing"
)

func TestEmptyStringsDoNotTouchDisk(t *testing.T) {
	dataDir := t.TempDir()
	keyPath := filepath.Join(dataDir, "keys", KeyFileName)
	v := New(dataDir)

	if enc, err := v.Encrypt(""); err != nil || enc != "" {
		t.Fatalf("Encrypt(\"\") = (%q, %v), want (\"\", nil)", enc, err)
	}
	if dec, err := v.Decrypt(""); err != nil || dec != "" {
		t.Fatalf("Decrypt(\"\") = (%q, %v), want (\"\", nil)", dec, err)
	}
	if enc, err := v.EncryptRaw(""); err != nil || enc != "" {
		t.Fatalf("EncryptRaw(\"\") = (%q, %v), want (\"\", nil)", enc, err)
	}
	if dec, err := v.DecryptRaw(""); err != nil || dec != "" {
		t.Fatalf("DecryptRaw(\"\") = (%q, %v), want (\"\", nil)", dec, err)
	}

	if _, err := os.Stat(keyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected key file %s not to exist, got err=%v", keyPath, err)
	}
}

func TestEncryptDecryptRoundTripAndKeyPerms(t *testing.T) {
	dataDir := t.TempDir()
	keyPath := filepath.Join(dataDir, "keys", KeyFileName)
	v := New(dataDir)

	plaintext := "super-secret-token-with-üñîçødé\nline2"
	enc1, err := v.Encrypt(plaintext)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	enc2, err := v.Encrypt(plaintext)
	if err != nil {
		t.Fatalf("second Encrypt failed: %v", err)
	}
	if !IsEncrypted(enc1) || !strings.HasPrefix(enc1, EncryptedPrefix) {
		t.Fatalf("expected encrypted prefix on %q", enc1)
	}
	if enc1 == plaintext {
		t.Fatalf("encrypted output matched plaintext")
	}
	if enc1 == enc2 {
		t.Fatalf("expected random nonces to produce distinct ciphertexts")
	}

	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("expected key file at %s: %v", keyPath, err)
	}
	if perms := info.Mode().Perm(); perms != 0o600 {
		t.Fatalf("key file perms = %#o, want 0o600", perms)
	}

	// Verify fresh Vault instance reloads the persisted key cleanly.
	vReload := New(dataDir)
	dec, err := vReload.Decrypt(enc1)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}
	if dec != plaintext {
		t.Fatalf("Decrypt = %q, want %q", dec, plaintext)
	}
}

func TestDecryptLegacyPlaintextDoesNotCreateKey(t *testing.T) {
	dataDir := t.TempDir()
	keyPath := filepath.Join(dataDir, "keys", KeyFileName)
	v := New(dataDir)

	legacy := "plain-legacy-password"
	if IsEncrypted(legacy) {
		t.Fatalf("legacy plaintext should not be detected as encrypted")
	}
	got, err := v.Decrypt(legacy)
	if err != nil {
		t.Fatalf("Decrypt legacy plaintext failed: %v", err)
	}
	if got != legacy {
		t.Fatalf("Decrypt legacy = %q, want %q", got, legacy)
	}

	if _, err := os.Stat(keyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Decrypt legacy plaintext created key file or stat failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "keys")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Decrypt legacy plaintext created keys dir or stat failed: %v", err)
	}
}

func TestDecryptMissingKeyReturnsError(t *testing.T) {
	src := New(t.TempDir())
	enc, err := src.Encrypt("secret-value")
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	encRaw, err := src.EncryptRaw("raw-secret")
	if err != nil {
		t.Fatalf("EncryptRaw failed: %v", err)
	}

	dstDir := t.TempDir()
	dstKeyPath := filepath.Join(dstDir, "keys", KeyFileName)
	dst := New(dstDir)

	if got, err := dst.Decrypt(enc); err == nil {
		t.Fatalf("expected error decrypting with missing key, got %q", got)
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected wrapped os.ErrNotExist, got %v", err)
	}
	if got, err := dst.Decrypt(EncryptedPrefix); err == nil {
		t.Fatalf("expected error decrypting bare prefix with missing key, got %q", got)
	}
	if got, err := dst.DecryptRaw(encRaw); err == nil {
		t.Fatalf("expected error DecryptRaw with missing key, got %q", got)
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected wrapped os.ErrNotExist from DecryptRaw, got %v", err)
	}

	if _, err := os.Stat(dstKeyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Decrypt with missing key must not create %s, got err=%v", dstKeyPath, err)
	}
}

func TestDecryptInvalidAndTamperedCiphertexts(t *testing.T) {
	dataDir := t.TempDir()
	v := New(dataDir)

	enc, err := v.Encrypt("sensitive-data")
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}

	// Tamper with one byte inside the decoded ciphertext.
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, EncryptedPrefix))
	if err != nil {
		t.Fatalf("decode ciphertext failed: %v", err)
	}
	raw[len(raw)-1] ^= 0xff
	tampered := EncryptedPrefix + base64.StdEncoding.EncodeToString(raw)

	cases := []struct {
		name  string
		input string
	}{
		{name: "tampered", input: tampered},
		{name: "bare prefix", input: EncryptedPrefix},
		{name: "whitespace payload", input: EncryptedPrefix + "   "},
		{name: "invalid base64", input: EncryptedPrefix + "%%%not-base64%%%"},
		{name: "truncated base64", input: EncryptedPrefix + base64.StdEncoding.EncodeToString([]byte("short"))},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := v.Decrypt(tc.input); err == nil {
				t.Fatalf("Decrypt(%s) succeeded with %q, want error", tc.name, got)
			}
		})
	}

	// Wrong key must fail explicitly.
	other := New(t.TempDir())
	if _, err := other.Encrypt("bootstrap-key"); err != nil {
		t.Fatalf("other Encrypt failed: %v", err)
	}
	if got, err := other.Decrypt(enc); err == nil {
		t.Fatalf("Decrypt with wrong key succeeded with %q, want error", got)
	}
}

func TestPreExistingKeyFormatsReused(t *testing.T) {
	rawKey := make([]byte, keyByteLen)
	if _, err := io.ReadFull(rand.Reader, rawKey); err != nil {
		t.Fatalf("generate test key: %v", err)
	}

	tests := []struct {
		name     string
		fileBody []byte
	}{
		{
			name:     "base64 with newline",
			fileBody: []byte(base64.StdEncoding.EncodeToString(rawKey) + "\n"),
		},
		{
			name:     "raw 32 bytes",
			fileBody: rawKey,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dataDir := t.TempDir()
			keysDir := filepath.Join(dataDir, "keys")
			if err := os.MkdirAll(keysDir, 0o700); err != nil {
				t.Fatalf("mkdir keys: %v", err)
			}
			keyPath := filepath.Join(keysDir, KeyFileName)
			if err := os.WriteFile(keyPath, tc.fileBody, 0o600); err != nil {
				t.Fatalf("write key: %v", err)
			}

			// Encrypt directly with rawKey in sshclient format (base64(nonce || ciphertext)).
			block, err := aes.NewCipher(rawKey)
			if err != nil {
				t.Fatalf("aes.NewCipher: %v", err)
			}
			gcm, err := cipher.NewGCM(block)
			if err != nil {
				t.Fatalf("cipher.NewGCM: %v", err)
			}
			nonce := make([]byte, gcm.NonceSize())
			if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
				t.Fatalf("nonce: %v", err)
			}
			const want = "ssh-passphrase-123"
			sealed := base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte(want), nil))

			v := New(dataDir)
			gotRaw, err := v.DecryptRaw(sealed)
			if err != nil {
				t.Fatalf("DecryptRaw failed: %v", err)
			}
			if gotRaw != want {
				t.Fatalf("DecryptRaw = %q, want %q", gotRaw, want)
			}

			gotPrefixed, err := v.Decrypt(EncryptedPrefix + sealed)
			if err != nil {
				t.Fatalf("Decrypt prefixed failed: %v", err)
			}
			if gotPrefixed != want {
				t.Fatalf("Decrypt = %q, want %q", gotPrefixed, want)
			}

			// EncryptRaw output must also decrypt using rawKey directly.
			encRaw, err := v.EncryptRaw(want)
			if err != nil {
				t.Fatalf("EncryptRaw failed: %v", err)
			}
			if IsEncrypted(encRaw) {
				t.Fatalf("EncryptRaw must not add %q prefix", EncryptedPrefix)
			}
			decodedSealed, err := base64.StdEncoding.DecodeString(encRaw)
			if err != nil {
				t.Fatalf("decode EncryptRaw: %v", err)
			}
			plain, err := gcm.Open(nil, decodedSealed[:gcm.NonceSize()], decodedSealed[gcm.NonceSize():], nil)
			if err != nil {
				t.Fatalf("gcm.Open on EncryptRaw output failed: %v", err)
			}
			if string(plain) != want {
				t.Fatalf("gcm.Open = %q, want %q", string(plain), want)
			}

			// Confirm key file content was preserved untouched.
			afterBody, err := os.ReadFile(keyPath)
			if err != nil {
				t.Fatalf("read key after use: %v", err)
			}
			if string(afterBody) != string(tc.fileBody) {
				t.Fatalf("pre-existing key file was modified")
			}
		})
	}
}

func TestCorruptExistingKeyIsNotOverwritten(t *testing.T) {
	dataDir := t.TempDir()
	keyPath := filepath.Join(dataDir, "keys", KeyFileName)
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		t.Fatalf("mkdir keys: %v", err)
	}
	corrupt := []byte("corrupt-key")
	if err := os.WriteFile(keyPath, corrupt, 0o600); err != nil {
		t.Fatalf("write corrupt key: %v", err)
	}

	v := New(dataDir)
	if _, err := v.Encrypt("secret"); err == nil {
		t.Fatalf("expected error on corrupt existing key")
	}
	after, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read key: %v", err)
	}
	if string(after) != string(corrupt) {
		t.Fatalf("corrupt key file was overwritten: got %q, want %q", string(after), string(corrupt))
	}
}

func TestNewWithKeyFile(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "custom", "my.key")
	v := NewWithKeyFile(keyPath)
	enc, err := v.Encrypt("custom-key-secret")
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	dec, err := v.Decrypt(enc)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}
	if dec != "custom-key-secret" {
		t.Fatalf("Decrypt = %q, want %q", dec, "custom-key-secret")
	}
	if info, err := os.Stat(keyPath); err != nil {
		t.Fatalf("stat custom key: %v", err)
	} else if info.Mode().Perm() != 0o600 {
		t.Fatalf("custom key perms = %#o, want 0o600", info.Mode().Perm())
	}
}

func TestConcurrentEncryptDecryptRaceFree(t *testing.T) {
	const workers = 32
	const iters = 16

	dataDir := t.TempDir()
	v := New(dataDir)

	var wg sync.WaitGroup
	errCh := make(chan error, workers)

	start := make(chan struct{})
	for i := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			<-start
			for j := range iters {
				want := fmt.Sprintf("worker-%d-iter-%d-secret", id, j)
				enc, err := v.Encrypt(want)
				if err != nil {
					errCh <- fmt.Errorf("Encrypt: %w", err)
					return
				}
				if !IsEncrypted(enc) {
					errCh <- fmt.Errorf("expected prefix on %q", enc)
					return
				}
				got, err := v.Decrypt(enc)
				if err != nil {
					errCh <- fmt.Errorf("Decrypt: %w", err)
					return
				}
				if got != want {
					errCh <- fmt.Errorf("Decrypt = %q, want %q", got, want)
					return
				}
				rawEnc, err := v.EncryptRaw(want)
				if err != nil {
					errCh <- fmt.Errorf("EncryptRaw: %w", err)
					return
				}
				rawGot, err := v.DecryptRaw(rawEnc)
				if err != nil {
					errCh <- fmt.Errorf("DecryptRaw: %w", err)
					return
				}
				if rawGot != want {
					errCh <- fmt.Errorf("DecryptRaw = %q, want %q", rawGot, want)
					return
				}
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatal(err)
	}

	keyPath := filepath.Join(dataDir, "keys", KeyFileName)
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat key after concurrent cold start: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key perms = %#o, want 0o600", info.Mode().Perm())
	}
}

func TestConcurrentCrossInstanceColdStart(t *testing.T) {
	const instances = 16

	dataDir := t.TempDir()
	ciphertexts := make([]string, instances)
	plaintexts := make([]string, instances)
	errs := make([]error, instances)

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range instances {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			v := New(dataDir)
			want := fmt.Sprintf("cross-instance-%d-secret", id)
			plaintexts[id] = want
			<-start
			enc, err := v.Encrypt(want)
			if err != nil {
				errs[id] = err
				return
			}
			ciphertexts[id] = enc
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("instance %d Encrypt failed: %v", i, err)
		}
	}

	fresh := New(dataDir)
	for i := range instances {
		got, err := fresh.Decrypt(ciphertexts[i])
		if err != nil {
			t.Fatalf("fresh Vault failed to decrypt instance %d ciphertext: %v", i, err)
		}
		if got != plaintexts[i] {
			t.Fatalf("instance %d decrypted = %q, want %q", i, got, plaintexts[i])
		}
	}

	keysDir := filepath.Join(dataDir, "keys")
	keyPath := filepath.Join(keysDir, KeyFileName)
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat key: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key perms = %#o, want 0o600", info.Mode().Perm())
	}
	entries, err := os.ReadDir(keysDir)
	if err != nil {
		t.Fatalf("readdir keys: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != KeyFileName {
		t.Fatalf("unexpected files in keys dir after concurrent cold start: %v", entries)
	}
}
