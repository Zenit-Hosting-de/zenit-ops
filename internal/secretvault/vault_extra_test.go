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
	"testing"
)

func TestVaultNilAndEmptyKeyFileErrors(t *testing.T) {
	var nilVault *Vault
	vaults := []struct {
		name string
		v    *Vault
	}{
		{name: "nil vault", v: nilVault},
		{name: "empty key file", v: NewWithKeyFile("")},
		{name: "whitespace key file", v: NewWithKeyFile("   \t\n  ")},
		{name: "zero value vault", v: &Vault{}},
	}

	encSample := EncryptedPrefix + base64.StdEncoding.EncodeToString(make([]byte, 32))
	rawSample := base64.StdEncoding.EncodeToString(make([]byte, 32))

	for _, tc := range vaults {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := tc.v.Encrypt("secret"); err == nil {
				t.Fatalf("Encrypt succeeded with %q, want error", got)
			}
			if got, err := tc.v.EncryptRaw("secret"); err == nil {
				t.Fatalf("EncryptRaw succeeded with %q, want error", got)
			}
			if got, err := tc.v.Decrypt(encSample); err == nil {
				t.Fatalf("Decrypt succeeded with %q, want error", got)
			}
			if got, err := tc.v.DecryptRaw(rawSample); err == nil {
				t.Fatalf("DecryptRaw succeeded with %q, want error", got)
			}
			// Empty inputs and legacy plaintext still short-circuit without touching disk.
			if got, err := tc.v.Encrypt(""); err != nil || got != "" {
				t.Fatalf("Encrypt(\"\") = (%q, %v), want (\"\", nil)", got, err)
			}
			if got, err := tc.v.Decrypt("legacy"); err != nil || got != "legacy" {
				t.Fatalf("Decrypt(legacy) = (%q, %v), want (\"legacy\", nil)", got, err)
			}
			if got, err := tc.v.DecryptRaw(""); err != nil || got != "" {
				t.Fatalf("DecryptRaw(\"\") = (%q, %v), want (\"\", nil)", got, err)
			}
		})
	}
}

func TestNewTrimsWhitespacePaths(t *testing.T) {
	dataDir := t.TempDir()
	keyPath := filepath.Join(dataDir, "keys", KeyFileName)

	v := New("  " + dataDir + " \n")
	enc, err := v.Encrypt("trimmed-dir-secret")
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	if _, err := os.Stat(keyPath); err != nil {
		t.Fatalf("expected key at %s: %v", keyPath, err)
	}

	v2 := NewWithKeyFile("\t" + keyPath + "  ")
	got, err := v2.Decrypt(enc)
	if err != nil {
		t.Fatalf("Decrypt with trimmed key file failed: %v", err)
	}
	if got != "trimmed-dir-secret" {
		t.Fatalf("Decrypt = %q, want %q", got, "trimmed-dir-secret")
	}
}

func TestLegacyPlaintextPassthroughVariants(t *testing.T) {
	cases := []struct {
		name  string
		value string
	}{
		{name: "empty", value: ""},
		{name: "plain", value: "plain-password"},
		{name: "partial prefix enc", value: "enc:"},
		{name: "partial prefix version", value: "enc:v1"},
		{name: "wrong version prefix", value: "enc:v2:YWJj"},
		{name: "uppercase prefix", value: "ENC:V1:YWJj"},
		{name: "leading whitespace before prefix", value: " " + EncryptedPrefix + "YWJj"},
		{name: "prefix substring mid string", value: "foo-" + EncryptedPrefix + "bar"},
	}

	// Verify passthrough without any key file on disk.
	noKeyDir := t.TempDir()
	vNoKey := New(noKeyDir)
	for _, tc := range cases {
		t.Run("without_key/"+tc.name, func(t *testing.T) {
			if IsEncrypted(tc.value) {
				t.Fatalf("IsEncrypted(%q) = true, want false", tc.value)
			}
			got, err := vNoKey.Decrypt(tc.value)
			if err != nil {
				t.Fatalf("Decrypt(%q) failed: %v", tc.value, err)
			}
			if got != tc.value {
				t.Fatalf("Decrypt(%q) = %q, want unchanged", tc.value, got)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(noKeyDir, "keys")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy passthrough created keys dir, stat err = %v", err)
	}

	// Verify passthrough still applies when a key is already loaded.
	loaded := New(t.TempDir())
	if _, err := loaded.Encrypt("bootstrap"); err != nil {
		t.Fatalf("bootstrap Encrypt failed: %v", err)
	}
	for _, tc := range cases {
		t.Run("with_loaded_key/"+tc.name, func(t *testing.T) {
			got, err := loaded.Decrypt(tc.value)
			if err != nil {
				t.Fatalf("Decrypt(%q) failed: %v", tc.value, err)
			}
			if got != tc.value {
				t.Fatalf("Decrypt(%q) = %q, want unchanged", tc.value, got)
			}
		})
	}
}

func TestCorruptedEnvelopesAndBoundaryLengths(t *testing.T) {
	v := New(t.TempDir())
	rawEnc, err := v.EncryptRaw("envelope-secret")
	if err != nil {
		t.Fatalf("EncryptRaw failed: %v", err)
	}
	rawBytes, err := base64.StdEncoding.DecodeString(rawEnc)
	if err != nil {
		t.Fatalf("decode rawEnc: %v", err)
	}

	// Standard AES-256-GCM uses a 12-byte nonce and a 16-byte authentication tag.
	const nonceSize = 12
	const tagSize = 16

	tamperAt := func(idx int) string {
		cp := cloneBytes(rawBytes)
		cp[idx] ^= 0x01
		return base64.StdEncoding.EncodeToString(cp)
	}

	cases := []struct {
		name    string
		raw     string
		wantErr string
	}{
		{
			name:    "invalid base64",
			raw:     "not!valid@base64",
			wantErr: "decode ciphertext",
		},
		{
			name:    "whitespace only",
			raw:     "   \n\t  ",
			wantErr: "invalid ciphertext",
		},
		{
			name:    "empty decoded payload",
			raw:     base64.StdEncoding.EncodeToString(nil),
			wantErr: "invalid ciphertext",
		},
		{
			name:    "one byte below minimum envelope length",
			raw:     base64.StdEncoding.EncodeToString(make([]byte, nonceSize+tagSize-1)),
			wantErr: "invalid ciphertext",
		},
		{
			name:    "exact minimum envelope length zeroes fails auth",
			raw:     base64.StdEncoding.EncodeToString(make([]byte, nonceSize+tagSize)),
			wantErr: "decrypt ciphertext",
		},
		{
			name:    "truncated one byte from valid envelope",
			raw:     base64.StdEncoding.EncodeToString(rawBytes[:len(rawBytes)-1]),
			wantErr: "decrypt ciphertext",
		},
		{
			name:    "extra trailing byte on valid envelope",
			raw:     base64.StdEncoding.EncodeToString(append(cloneBytes(rawBytes), 0x42)),
			wantErr: "decrypt ciphertext",
		},
		{
			name:    "flipped nonce bit",
			raw:     tamperAt(0),
			wantErr: "decrypt ciphertext",
		},
		{
			name:    "flipped ciphertext bit",
			raw:     tamperAt(nonceSize),
			wantErr: "decrypt ciphertext",
		},
		{
			name:    "flipped tag bit",
			raw:     tamperAt(len(rawBytes) - 1),
			wantErr: "decrypt ciphertext",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got, err := v.Decrypt(EncryptedPrefix + tc.raw); err == nil {
				t.Fatalf("Decrypt succeeded with %q, want error containing %q", got, tc.wantErr)
			} else if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Decrypt err = %v, want substring %q", err, tc.wantErr)
			}

			if tc.raw == "" {
				return
			}
			if got, err := v.DecryptRaw(tc.raw); err == nil {
				t.Fatalf("DecryptRaw succeeded with %q, want error containing %q", got, tc.wantErr)
			} else if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("DecryptRaw err = %v, want substring %q", err, tc.wantErr)
			}
		})
	}
}

func TestWrongKeyRejectionRawAndPrefixed(t *testing.T) {
	v1 := New(t.TempDir())
	v2 := New(t.TempDir())

	enc, err := v1.Encrypt("v1-secret")
	if err != nil {
		t.Fatalf("v1.Encrypt failed: %v", err)
	}
	rawEnc, err := v1.EncryptRaw("v1-raw-secret")
	if err != nil {
		t.Fatalf("v1.EncryptRaw failed: %v", err)
	}
	// Ensure v2 has its own distinct persisted key.
	if _, err := v2.Encrypt("v2-bootstrap"); err != nil {
		t.Fatalf("v2.Encrypt failed: %v", err)
	}

	if got, err := v2.Decrypt(enc); err == nil {
		t.Fatalf("v2.Decrypt accepted v1 ciphertext: %q", got)
	} else if !strings.Contains(err.Error(), "decrypt ciphertext") {
		t.Fatalf("v2.Decrypt err = %v, want decrypt ciphertext error", err)
	}
	if got, err := v2.DecryptRaw(rawEnc); err == nil {
		t.Fatalf("v2.DecryptRaw accepted v1 ciphertext: %q", got)
	} else if !strings.Contains(err.Error(), "decrypt ciphertext") {
		t.Fatalf("v2.DecryptRaw err = %v, want decrypt ciphertext error", err)
	}
}

func TestRawHelperEdgeCases(t *testing.T) {
	v := New(t.TempDir())

	plaintext := "raw-edge-case-value"
	rawEnc, err := v.EncryptRaw(plaintext)
	if err != nil {
		t.Fatalf("EncryptRaw failed: %v", err)
	}
	if IsEncrypted(rawEnc) {
		t.Fatalf("EncryptRaw must not include %q prefix", EncryptedPrefix)
	}

	// DecryptRaw and Decrypt tolerate surrounding whitespace in the base64 payload.
	gotRaw, err := v.DecryptRaw("  \n" + rawEnc + "\t ")
	if err != nil {
		t.Fatalf("DecryptRaw with whitespace failed: %v", err)
	}
	if gotRaw != plaintext {
		t.Fatalf("DecryptRaw = %q, want %q", gotRaw, plaintext)
	}
	gotPrefixed, err := v.Decrypt(EncryptedPrefix + "\n  " + rawEnc + "  \n")
	if err != nil {
		t.Fatalf("Decrypt with whitespace failed: %v", err)
	}
	if gotPrefixed != plaintext {
		t.Fatalf("Decrypt = %q, want %q", gotPrefixed, plaintext)
	}

	// DecryptRaw must reject values carrying the enc:v1: prefix (invalid base64 due to ':').
	if got, err := v.DecryptRaw(EncryptedPrefix + rawEnc); err == nil {
		t.Fatalf("DecryptRaw accepted prefixed value and returned %q", got)
	}

	// Direct seal/open round-trip for empty plaintext produces a valid minimum-length envelope.
	key, err := v.loadKey()
	if err != nil {
		t.Fatalf("loadKey failed: %v", err)
	}
	emptySealed, err := seal(key, "")
	if err != nil {
		t.Fatalf("seal(\"\") failed: %v", err)
	}
	gotEmptyRaw, err := v.DecryptRaw(emptySealed)
	if err != nil || gotEmptyRaw != "" {
		t.Fatalf("DecryptRaw(emptySealed) = (%q, %v), want (\"\", nil)", gotEmptyRaw, err)
	}
	gotEmpty, err := v.Decrypt(EncryptedPrefix + emptySealed)
	if err != nil || gotEmpty != "" {
		t.Fatalf("Decrypt(emptySealed) = (%q, %v), want (\"\", nil)", gotEmpty, err)
	}

	// Mutating the slice returned by loadKey/ensureKey must not affect the cached key.
	key[0] ^= 0xff
	gotAfterMutate, err := v.DecryptRaw(rawEnc)
	if err != nil || gotAfterMutate != plaintext {
		t.Fatalf("DecryptRaw after caller mutation = (%q, %v), want (%q, nil)", gotAfterMutate, err, plaintext)
	}
}

func TestSealAndOpenRejectInvalidKeyLengths(t *testing.T) {
	badKeys := [][]byte{nil, {}, make([]byte, 15), make([]byte, 31), make([]byte, 33)}
	validEncoded := base64.StdEncoding.EncodeToString(make([]byte, 32))

	for _, key := range badKeys {
		t.Run(fmt.Sprintf("len_%d", len(key)), func(t *testing.T) {
			if _, err := seal(key, "hello"); err == nil {
				t.Fatalf("seal with %d-byte key succeeded, want error", len(key))
			}
			if _, err := open(key, validEncoded); err == nil {
				t.Fatalf("open with %d-byte key succeeded, want error", len(key))
			}
		})
	}
}

func TestParseKeyVariants(t *testing.T) {
	rawKey := make([]byte, keyByteLen)
	if _, err := io.ReadFull(rand.Reader, rawKey); err != nil {
		t.Fatalf("generate test key: %v", err)
	}

	t.Run("base64 with surrounding whitespace", func(t *testing.T) {
		input := []byte("  \t" + base64.StdEncoding.EncodeToString(rawKey) + "\r\n  ")
		got, err := parseKey(input)
		if err != nil {
			t.Fatalf("parseKey failed: %v", err)
		}
		if string(got) != string(rawKey) {
			t.Fatalf("decoded key mismatch")
		}
	})

	t.Run("raw 32 bytes non-base64", func(t *testing.T) {
		raw := []byte("!@#$%^&*()_+-=[]{}|;:',.<>?/0123")
		if len(raw) != keyByteLen {
			t.Fatalf("test fixture length = %d, want %d", len(raw), keyByteLen)
		}
		got, err := parseKey(raw)
		if err != nil {
			t.Fatalf("parseKey failed: %v", err)
		}
		if string(got) != string(raw) {
			t.Fatalf("raw key mismatch")
		}
		// Returned slice must be a clone.
		got[0] ^= 0xff
		if raw[0] == got[0] {
			t.Fatalf("parseKey returned alias to input slice")
		}
	})

	t.Run("32-byte base64 decoding to 24 bytes falls back to raw", func(t *testing.T) {
		raw := []byte(base64.StdEncoding.EncodeToString(make([]byte, 24)))
		if len(raw) != keyByteLen {
			t.Fatalf("fixture length = %d, want %d", len(raw), keyByteLen)
		}
		got, err := parseKey(raw)
		if err != nil {
			t.Fatalf("parseKey failed: %v", err)
		}
		if string(got) != string(raw) {
			t.Fatalf("expected raw 32-byte fallback")
		}
	})

	invalid := []struct {
		name string
		raw  []byte
	}{
		{name: "empty", raw: nil},
		{name: "too short raw", raw: make([]byte, 31)},
		{name: "too long raw", raw: make([]byte, 33)},
		{name: "base64 of 16 bytes", raw: []byte(base64.StdEncoding.EncodeToString(make([]byte, 16)))},
		{name: "base64 of 33 bytes", raw: []byte(base64.StdEncoding.EncodeToString(make([]byte, 33)))},
		{name: "corrupt text", raw: []byte("not-a-valid-key")},
	}
	for _, tc := range invalid {
		t.Run("invalid/"+tc.name, func(t *testing.T) {
			if _, err := parseKey(tc.raw); err == nil {
				t.Fatalf("parseKey(%s) succeeded, want error", tc.name)
			} else if !strings.Contains(err.Error(), "invalid vault key length") {
				t.Fatalf("parseKey(%s) err = %v, want invalid vault key length", tc.name, err)
			}
		})
	}
}

func TestCorruptKeyFailsDecryptAndDecryptRaw(t *testing.T) {
	dataDir := t.TempDir()
	keyPath := filepath.Join(dataDir, "keys", KeyFileName)
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		t.Fatalf("mkdir keys: %v", err)
	}
	if err := os.WriteFile(keyPath, []byte("invalid-key-material"), 0o600); err != nil {
		t.Fatalf("write corrupt key: %v", err)
	}

	v := New(dataDir)
	encSample := EncryptedPrefix + base64.StdEncoding.EncodeToString(make([]byte, 32))
	rawSample := base64.StdEncoding.EncodeToString(make([]byte, 32))

	if _, err := v.Decrypt(encSample); err == nil || !strings.Contains(err.Error(), "parse vault key") {
		t.Fatalf("Decrypt err = %v, want parse vault key error", err)
	}
	if _, err := v.DecryptRaw(rawSample); err == nil || !strings.Contains(err.Error(), "parse vault key") {
		t.Fatalf("DecryptRaw err = %v, want parse vault key error", err)
	}
}

func TestKeyPathFilesystemErrors(t *testing.T) {
	encSample := EncryptedPrefix + base64.StdEncoding.EncodeToString(make([]byte, 32))

	t.Run("key file is a directory", func(t *testing.T) {
		dirAsKey := filepath.Join(t.TempDir(), "key-dir")
		if err := os.MkdirAll(dirAsKey, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		v := NewWithKeyFile(dirAsKey)
		if _, err := v.Encrypt("secret"); err == nil || !strings.Contains(err.Error(), "read vault key") {
			t.Fatalf("Encrypt err = %v, want read vault key error", err)
		}
		if _, err := v.Decrypt(encSample); err == nil || !strings.Contains(err.Error(), "read vault key") {
			t.Fatalf("Decrypt err = %v, want read vault key error", err)
		}
	})

	t.Run("parent directory is a regular file", func(t *testing.T) {
		parentFile := filepath.Join(t.TempDir(), "not-a-dir")
		if err := os.WriteFile(parentFile, []byte("blocker"), 0o600); err != nil {
			t.Fatalf("write blocker: %v", err)
		}
		v := NewWithKeyFile(filepath.Join(parentFile, KeyFileName))
		if _, err := v.Encrypt("secret"); err == nil || !strings.Contains(err.Error(), "read vault key") {
			t.Fatalf("Encrypt err = %v, want read vault key error", err)
		}
		if err := writeKeyAtomic(filepath.Join(parentFile, KeyFileName), make([]byte, keyByteLen)); err == nil || !strings.Contains(err.Error(), "create vault key dir") {
			t.Fatalf("writeKeyAtomic err = %v, want create vault key dir error", err)
		}
	})

	t.Run("read-only directory prevents temp key creation", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignores directory permissions")
		}
		roDir := filepath.Join(t.TempDir(), "readonly")
		if err := os.MkdirAll(roDir, 0o700); err != nil {
			t.Fatalf("mkdir readonly: %v", err)
		}
		if err := os.Chmod(roDir, 0o500); err != nil {
			t.Fatalf("chmod readonly: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(roDir, 0o700) })

		keyPath := filepath.Join(roDir, KeyFileName)
		v := NewWithKeyFile(keyPath)
		if _, err := v.Encrypt("secret"); err == nil || !strings.Contains(err.Error(), "create temp vault key") {
			t.Fatalf("Encrypt err = %v, want create temp vault key error", err)
		}
	})

	t.Run("unreadable existing key file", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignores file permissions")
		}
		keyPath := filepath.Join(t.TempDir(), KeyFileName)
		if err := os.WriteFile(keyPath, make([]byte, keyByteLen), 0o600); err != nil {
			t.Fatalf("write key: %v", err)
		}
		if err := os.Chmod(keyPath, 0o000); err != nil {
			t.Fatalf("chmod 0000: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(keyPath, 0o600) })

		v := NewWithKeyFile(keyPath)
		if _, err := v.Encrypt("secret"); err == nil || !strings.Contains(err.Error(), "read vault key") {
			t.Fatalf("Encrypt err = %v, want read vault key error", err)
		}
		if _, err := v.Decrypt(encSample); err == nil || !strings.Contains(err.Error(), "read vault key") {
			t.Fatalf("Decrypt err = %v, want read vault key error", err)
		}
	})
}

func TestWriteKeyAtomicAndExclusivePermissionsAndErrors(t *testing.T) {
	t.Run("atomic creates 0700 dir, 0600 file, no leftover temp files", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "nested", "keys")
		keyPath := filepath.Join(dir, KeyFileName)
		key := make([]byte, keyByteLen)
		for i := range key {
			key[i] = byte(i + 1)
		}

		if err := writeKeyAtomic(keyPath, key); err != nil {
			t.Fatalf("writeKeyAtomic failed: %v", err)
		}
		dirInfo, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat dir: %v", err)
		}
		if dirInfo.Mode().Perm() != 0o700 {
			t.Fatalf("keys dir perms = %#o, want 0o700", dirInfo.Mode().Perm())
		}
		fileInfo, err := os.Stat(keyPath)
		if err != nil {
			t.Fatalf("stat key: %v", err)
		}
		if fileInfo.Mode().Perm() != 0o600 {
			t.Fatalf("key file perms = %#o, want 0o600", fileInfo.Mode().Perm())
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatalf("readdir: %v", err)
		}
		if len(entries) != 1 || entries[0].Name() != KeyFileName {
			t.Fatalf("unexpected entries in keys dir: %v", entries)
		}

		// Calling writeKeyAtomic again when keyFile exists must return os.ErrExist and preserve content.
		otherKey := make([]byte, keyByteLen)
		if err := writeKeyAtomic(keyPath, otherKey); !errors.Is(err, os.ErrExist) {
			t.Fatalf("second writeKeyAtomic err = %v, want os.ErrExist", err)
		}
		gotRaw, err := os.ReadFile(keyPath)
		if err != nil {
			t.Fatalf("read key: %v", err)
		}
		parsed, err := parseKey(gotRaw)
		if err != nil || string(parsed) != string(key) {
			t.Fatalf("existing key modified after ErrExist: err=%v", err)
		}
		// Temp file must still have been cleaned up.
		entries, err = os.ReadDir(dir)
		if err != nil {
			t.Fatalf("readdir after ErrExist: %v", err)
		}
		if len(entries) != 1 || entries[0].Name() != KeyFileName {
			t.Fatalf("leftover temp file after ErrExist: %v", entries)
		}
	})

	t.Run("exclusive writes 0600 file and refuses overwrite", func(t *testing.T) {
		keyPath := filepath.Join(t.TempDir(), KeyFileName)
		payload := []byte(base64.StdEncoding.EncodeToString(make([]byte, keyByteLen)) + "\n")

		if err := writeKeyExclusive(keyPath, payload); err != nil {
			t.Fatalf("writeKeyExclusive failed: %v", err)
		}
		info, err := os.Stat(keyPath)
		if err != nil {
			t.Fatalf("stat key: %v", err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("exclusive key perms = %#o, want 0o600", info.Mode().Perm())
		}
		got, err := os.ReadFile(keyPath)
		if err != nil {
			t.Fatalf("read key: %v", err)
		}
		if string(got) != string(payload) {
			t.Fatalf("exclusive key content mismatch")
		}

		// Second call returns os.ErrExist and preserves existing content.
		if err := writeKeyExclusive(keyPath, []byte("overwrite-attempt")); !errors.Is(err, os.ErrExist) {
			t.Fatalf("second writeKeyExclusive err = %v, want os.ErrExist", err)
		}
		after, err := os.ReadFile(keyPath)
		if err != nil {
			t.Fatalf("read key after ErrExist: %v", err)
		}
		if string(after) != string(payload) {
			t.Fatalf("exclusive key was overwritten: got %q", string(after))
		}
	})

	t.Run("exclusive missing parent dir returns wrapped error", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "does-not-exist", KeyFileName)
		if err := writeKeyExclusive(missing, []byte("data")); err == nil || errors.Is(err, os.ErrExist) {
			t.Fatalf("writeKeyExclusive err = %v, want non-ErrExist error", err)
		} else if !strings.Contains(err.Error(), "create vault key") {
			t.Fatalf("writeKeyExclusive err = %v, want create vault key error", err)
		}
	})
}

func TestIsHardLinkUnsupported(t *testing.T) {
	yes := []struct {
		name string
		err  error
	}{
		{name: "ErrUnsupported", err: errors.ErrUnsupported},
		{name: "EPERM", err: syscall.EPERM},
		{name: "ENOSYS", err: syscall.ENOSYS},
		{name: "EOPNOTSUPP", err: syscall.EOPNOTSUPP},
		{name: "EXDEV", err: syscall.EXDEV},
		{name: "wrapped EXDEV", err: fmt.Errorf("link failed: %w", syscall.EXDEV)},
	}
	for _, tc := range yes {
		if !isHardLinkUnsupported(tc.err) {
			t.Fatalf("isHardLinkUnsupported(%s) = false, want true", tc.name)
		}
	}

	no := []struct {
		name string
		err  error
	}{
		{name: "nil", err: nil},
		{name: "ErrExist", err: os.ErrExist},
		{name: "ErrPermission", err: os.ErrPermission},
		{name: "ENOENT", err: syscall.ENOENT},
		{name: "generic", err: errors.New("boom")},
	}
	for _, tc := range no {
		if isHardLinkUnsupported(tc.err) {
			t.Fatalf("isHardLinkUnsupported(%s) = true, want false", tc.name)
		}
	}
}

func TestKeyPathLockNormalizesEquivalentPaths(t *testing.T) {
	dir := t.TempDir()
	p1 := filepath.Join(dir, "keys", KeyFileName)
	p2 := filepath.Join(dir, "keys", "..", "keys", KeyFileName)

	mu1 := keyPathLock(p1)
	mu2 := keyPathLock(p2)
	if mu1 != mu2 {
		t.Fatalf("expected equivalent paths %q and %q to share the same mutex", p1, p2)
	}
	muOther := keyPathLock(filepath.Join(dir, "other", KeyFileName))
	if mu1 == muOther {
		t.Fatalf("expected distinct paths to use distinct mutexes")
	}
}

func TestConcurrentDecryptColdStartAndMixedResults(t *testing.T) {
	dataDir := t.TempDir()
	seed := New(dataDir)
	const items = 12
	plaintexts := make([]string, items)
	ciphertexts := make([]string, items)
	for i := range items {
		plaintexts[i] = fmt.Sprintf("preexisting-secret-%d", i)
		enc, err := seed.Encrypt(plaintexts[i])
		if err != nil {
			t.Fatalf("seed Encrypt(%d) failed: %v", i, err)
		}
		ciphertexts[i] = enc
	}

	// Build a wrong-key ciphertext to mix failing and succeeding decryptions concurrently.
	wrongEnc, err := New(t.TempDir()).Encrypt("wrong-key-secret")
	if err != nil {
		t.Fatalf("wrong Encrypt failed: %v", err)
	}

	// Also confirm direct aes/gcm compatibility against persisted key file.
	rawFile, err := os.ReadFile(filepath.Join(dataDir, "keys", KeyFileName))
	if err != nil {
		t.Fatalf("read key file: %v", err)
	}
	key, err := parseKey(rawFile)
	if err != nil {
		t.Fatalf("parse key file: %v", err)
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatalf("aes.NewCipher: %v", err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		t.Fatalf("cipher.NewGCM: %v", err)
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		t.Fatalf("rand nonce: %v", err)
	}
	directRaw := base64.StdEncoding.EncodeToString(gcm.Seal(nonce, nonce, []byte("direct-secret"), nil))

	fresh := New(dataDir)
	const workers = 24
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	start := make(chan struct{})

	for i := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			<-start
			idx := id % items
			got, err := fresh.Decrypt(ciphertexts[idx])
			if err != nil || got != plaintexts[idx] {
				errCh <- fmt.Errorf("worker %d Decrypt = (%q, %v), want (%q, nil)", id, got, err, plaintexts[idx])
				return
			}
			gotDirect, err := fresh.DecryptRaw(directRaw)
			if err != nil || gotDirect != "direct-secret" {
				errCh <- fmt.Errorf("worker %d DecryptRaw = (%q, %v), want direct-secret", id, gotDirect, err)
				return
			}
			if _, err := fresh.Decrypt(wrongEnc); err == nil {
				errCh <- fmt.Errorf("worker %d Decrypt(wrongEnc) unexpectedly succeeded", id)
				return
			}
			if gotLegacy, err := fresh.Decrypt("legacy-value"); err != nil || gotLegacy != "legacy-value" {
				errCh <- fmt.Errorf("worker %d Decrypt(legacy) = (%q, %v)", id, gotLegacy, err)
				return
			}
		}(i)
	}
	close(start)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Fatal(err)
	}
}

type failingReader struct {
	err error
}

func (f failingReader) Read([]byte) (int, error) {
	return 0, f.err
}

func TestRandReaderFailurePaths(t *testing.T) {
	sentinel := errors.New("entropy exhausted")
	origReader := rand.Reader
	rand.Reader = failingReader{err: sentinel}
	defer func() {
		rand.Reader = origReader
	}()

	dataDir := t.TempDir()
	keyPath := filepath.Join(dataDir, "keys", KeyFileName)
	v := New(dataDir)

	if _, err := v.Encrypt("secret"); !errors.Is(err, sentinel) || !strings.Contains(err.Error(), "generate vault key") {
		t.Fatalf("Encrypt with failing rand.Reader err = %v, want wrapped generate vault key error", err)
	}
	if _, err := os.Stat(keyPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed key generation must not create %s, stat err = %v", keyPath, err)
	}

	key := make([]byte, keyByteLen)
	if _, err := seal(key, "secret"); !errors.Is(err, sentinel) {
		t.Fatalf("seal with failing rand.Reader err = %v, want %v", err, sentinel)
	}
}

func TestEncryptReusesPreExistingKeyColdStart(t *testing.T) {
	dataDir := t.TempDir()
	keyPath := filepath.Join(dataDir, "keys", KeyFileName)
	rawKey := make([]byte, keyByteLen)
	for i := range rawKey {
		rawKey[i] = byte(0xa0 + i)
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		t.Fatalf("mkdir keys: %v", err)
	}
	keyContent := []byte(base64.StdEncoding.EncodeToString(rawKey) + "\n")
	if err := os.WriteFile(keyPath, keyContent, 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}

	// Call Encrypt directly on a cold Vault (without calling Decrypt first).
	v := New(dataDir)
	enc, err := v.Encrypt("cold-encrypt-secret")
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}
	got, err := New(dataDir).Decrypt(enc)
	if err != nil || got != "cold-encrypt-secret" {
		t.Fatalf("Decrypt = (%q, %v), want (\"cold-encrypt-secret\", nil)", got, err)
	}
	after, err := os.ReadFile(keyPath)
	if err != nil {
		t.Fatalf("read key: %v", err)
	}
	if string(after) != string(keyContent) {
		t.Fatalf("pre-existing key was modified during cold Encrypt")
	}
}

type hookReader struct {
	once   sync.Once
	onRead func()
	next   io.Reader
}

func (h *hookReader) Read(p []byte) (int, error) {
	h.once.Do(func() {
		if h.onRead != nil {
			h.onRead()
		}
	})
	return h.next.Read(p)
}

func withRandReader(t *testing.T, r io.Reader) {
	t.Helper()
	orig := rand.Reader
	rand.Reader = r
	t.Cleanup(func() {
		rand.Reader = orig
	})
}

func TestEnsureKeyErrExistRacePaths(t *testing.T) {
	t.Run("valid base64 key wins race", func(t *testing.T) {
		keyPath := filepath.Join(t.TempDir(), "keys", KeyFileName)
		winnerKey := make([]byte, keyByteLen)
		for i := range winnerKey {
			winnerKey[i] = byte(0x30 + i)
		}
		winnerBody := []byte(base64.StdEncoding.EncodeToString(winnerKey) + "\n")

		orig := rand.Reader
		var hookErr error
		withRandReader(t, &hookReader{
			next: orig,
			onRead: func() {
				if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
					hookErr = err
					return
				}
				hookErr = os.WriteFile(keyPath, winnerBody, 0o600)
			},
		})

		v := NewWithKeyFile(keyPath)
		enc, err := v.Encrypt("race-winner-secret")
		if hookErr != nil {
			t.Fatalf("race hook failed: %v", hookErr)
		}
		if err != nil {
			t.Fatalf("Encrypt failed during ErrExist race: %v", err)
		}

		// Confirm ciphertext decrypts using the winning key directly (not the discarded generated key).
		block, err := aes.NewCipher(winnerKey)
		if err != nil {
			t.Fatalf("aes.NewCipher: %v", err)
		}
		gcm, err := cipher.NewGCM(block)
		if err != nil {
			t.Fatalf("cipher.NewGCM: %v", err)
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(enc, EncryptedPrefix))
		if err != nil {
			t.Fatalf("decode ciphertext: %v", err)
		}
		plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
		if err != nil {
			t.Fatalf("expected ciphertext to decrypt with winning key: %v", err)
		}
		if string(plain) != "race-winner-secret" {
			t.Fatalf("decrypted = %q, want %q", string(plain), "race-winner-secret")
		}

		gotBody, err := os.ReadFile(keyPath)
		if err != nil {
			t.Fatalf("read keyPath: %v", err)
		}
		if string(gotBody) != string(winnerBody) {
			t.Fatalf("winning key file was modified during ErrExist race")
		}
	})

	t.Run("raw 32-byte key wins race", func(t *testing.T) {
		keyPath := filepath.Join(t.TempDir(), "keys", KeyFileName)
		winnerKey := make([]byte, keyByteLen)
		for i := range winnerKey {
			winnerKey[i] = byte(0x50 + i)
		}

		orig := rand.Reader
		var hookErr error
		withRandReader(t, &hookReader{
			next: orig,
			onRead: func() {
				if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
					hookErr = err
					return
				}
				hookErr = os.WriteFile(keyPath, winnerKey, 0o600)
			},
		})

		v := NewWithKeyFile(keyPath)
		encRaw, err := v.EncryptRaw("race-raw-secret")
		if hookErr != nil {
			t.Fatalf("race hook failed: %v", hookErr)
		}
		if err != nil {
			t.Fatalf("EncryptRaw failed during ErrExist race: %v", err)
		}

		got, err := NewWithKeyFile(keyPath).DecryptRaw(encRaw)
		if err != nil || got != "race-raw-secret" {
			t.Fatalf("DecryptRaw = (%q, %v), want (%q, nil)", got, err, "race-raw-secret")
		}
	})

	t.Run("corrupt key wins race", func(t *testing.T) {
		keyPath := filepath.Join(t.TempDir(), "keys", KeyFileName)
		corrupt := []byte("corrupt-race-key")

		orig := rand.Reader
		var hookErr error
		withRandReader(t, &hookReader{
			next: orig,
			onRead: func() {
				if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
					hookErr = err
					return
				}
				hookErr = os.WriteFile(keyPath, corrupt, 0o600)
			},
		})

		v := NewWithKeyFile(keyPath)
		if _, err := v.Encrypt("secret"); err == nil || !strings.Contains(err.Error(), "parse vault key") {
			t.Fatalf("Encrypt err = %v, want parse vault key error", err)
		}
		if hookErr != nil {
			t.Fatalf("race hook failed: %v", hookErr)
		}
		after, err := os.ReadFile(keyPath)
		if err != nil || string(after) != string(corrupt) {
			t.Fatalf("corrupt winning key was modified or unreadable: (%q, %v)", string(after), err)
		}
	})

	t.Run("directory created at key path wins race", func(t *testing.T) {
		keyPath := filepath.Join(t.TempDir(), "keys", KeyFileName)

		orig := rand.Reader
		var hookErr error
		withRandReader(t, &hookReader{
			next: orig,
			onRead: func() {
				hookErr = os.MkdirAll(keyPath, 0o700)
			},
		})

		v := NewWithKeyFile(keyPath)
		if _, err := v.Encrypt("secret"); err == nil || !strings.Contains(err.Error(), "read vault key") {
			t.Fatalf("Encrypt err = %v, want read vault key error", err)
		}
		if hookErr != nil {
			t.Fatalf("race hook failed: %v", hookErr)
		}
	})
}

func TestDanglingSymlinkKeyPathIsNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, KeyFileName)
	missingTarget := filepath.Join(dir, "missing-target")
	if err := os.Symlink(missingTarget, keyPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	v := NewWithKeyFile(keyPath)
	if _, err := v.Encrypt("secret"); err == nil || !strings.Contains(err.Error(), "read vault key") {
		t.Fatalf("Encrypt on dangling symlink err = %v, want read vault key error", err)
	}
	if _, err := os.Stat(missingTarget); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("dangling symlink target must not be created, stat err = %v", err)
	}
	if info, err := os.Lstat(keyPath); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected symlink at %s to remain intact, info=%v err=%v", keyPath, info, err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != KeyFileName {
		t.Fatalf("leftover temp files after symlink error: %v", entries)
	}
}

func TestWriteKeyAtomicCommitError(t *testing.T) {
	dir := t.TempDir()
	// Exceed NAME_MAX (255 bytes on Linux/macOS) so os.CreateTemp succeeds
	// while os.Link(tmpName, keyFile) fails with a non-ErrExist, non-unsupported error.
	tooLongKey := filepath.Join(dir, strings.Repeat("k", 300))

	err := writeKeyAtomic(tooLongKey, make([]byte, keyByteLen))
	if err == nil {
		t.Fatalf("expected error from writeKeyAtomic with overly long key filename")
	}
	if errors.Is(err, os.ErrExist) {
		t.Fatalf("expected non-ErrExist commit error, got %v", err)
	}
	if !strings.Contains(err.Error(), "commit vault key") {
		t.Fatalf("writeKeyAtomic err = %v, want commit vault key error", err)
	}
	entries, readErr := os.ReadDir(dir)
	if readErr != nil {
		t.Fatalf("readdir: %v", readErr)
	}
	if len(entries) != 0 {
		t.Fatalf("expected temp file cleanup after commit error, found %v", entries)
	}
}

func TestWriteKeyAtomicAndExclusiveEdgeCases(t *testing.T) {
	t.Run("atomic rejects existing directory", func(t *testing.T) {
		parent := t.TempDir()
		dirAsKey := filepath.Join(parent, "existing-dir")
		if err := os.MkdirAll(dirAsKey, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := writeKeyAtomic(dirAsKey, make([]byte, keyByteLen)); !errors.Is(err, os.ErrExist) {
			t.Fatalf("writeKeyAtomic(dir) err = %v, want os.ErrExist", err)
		}
		entries, err := os.ReadDir(parent)
		if err != nil {
			t.Fatalf("readdir: %v", err)
		}
		if len(entries) != 1 || entries[0].Name() != "existing-dir" {
			t.Fatalf("leftover temp file after ErrExist on dir: %v", entries)
		}
	})

	t.Run("exclusive rejects existing directory", func(t *testing.T) {
		dirAsKey := filepath.Join(t.TempDir(), "existing-dir")
		if err := os.MkdirAll(dirAsKey, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := writeKeyExclusive(dirAsKey, []byte("data")); !errors.Is(err, os.ErrExist) {
			t.Fatalf("writeKeyExclusive(dir) err = %v, want os.ErrExist", err)
		}
	})

	t.Run("exclusive fails on read-only directory", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root ignores directory permissions")
		}
		roDir := filepath.Join(t.TempDir(), "readonly")
		if err := os.MkdirAll(roDir, 0o700); err != nil {
			t.Fatalf("mkdir readonly: %v", err)
		}
		if err := os.Chmod(roDir, 0o500); err != nil {
			t.Fatalf("chmod readonly: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(roDir, 0o700) })

		err := writeKeyExclusive(filepath.Join(roDir, KeyFileName), []byte("data"))
		if err == nil || errors.Is(err, os.ErrExist) {
			t.Fatalf("writeKeyExclusive(roDir) err = %v, want non-ErrExist error", err)
		}
		if !strings.Contains(err.Error(), "create vault key") {
			t.Fatalf("writeKeyExclusive(roDir) err = %v, want create vault key error", err)
		}
	})
}

func TestEncryptDecryptLargeAndSpecialPayloads(t *testing.T) {
	v := New(t.TempDir())

	cases := []struct {
		name      string
		plaintext string
	}{
		{name: "single byte", plaintext: "x"},
		{name: "binary NUL and high bytes", plaintext: "\x00\x01\x02\x7f\xfe\xff\r\n\t"},
		{name: "nested encrypted prefix", plaintext: EncryptedPrefix + "not-really-encrypted"},
		{name: "1 MiB payload", plaintext: strings.Repeat("ZenitOps-0123456789abcdef", 42000)},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			enc1, err := v.Encrypt(tc.plaintext)
			if err != nil {
				t.Fatalf("Encrypt failed: %v", err)
			}
			enc2, err := v.Encrypt(tc.plaintext)
			if err != nil {
				t.Fatalf("second Encrypt failed: %v", err)
			}
			if !IsEncrypted(enc1) || enc1 == enc2 {
				t.Fatalf("expected distinct prefixed ciphertexts")
			}
			got, err := v.Decrypt(enc1)
			if err != nil {
				t.Fatalf("Decrypt failed: %v", err)
			}
			if got != tc.plaintext {
				t.Fatalf("Decrypt mismatch: len(got)=%d len(want)=%d", len(got), len(tc.plaintext))
			}

			rawEnc, err := v.EncryptRaw(tc.plaintext)
			if err != nil {
				t.Fatalf("EncryptRaw failed: %v", err)
			}
			if IsEncrypted(rawEnc) {
				t.Fatalf("EncryptRaw unexpectedly added prefix")
			}
			gotRaw, err := v.DecryptRaw(rawEnc)
			if err != nil {
				t.Fatalf("DecryptRaw failed: %v", err)
			}
			if gotRaw != tc.plaintext {
				t.Fatalf("DecryptRaw mismatch: len(got)=%d len(want)=%d", len(gotRaw), len(tc.plaintext))
			}
		})
	}

	// Empty inputs remain no-ops even after the key is loaded in memory.
	if got, err := v.Encrypt(""); err != nil || got != "" {
		t.Fatalf("Encrypt(\"\") with loaded key = (%q, %v), want (\"\", nil)", got, err)
	}
	if got, err := v.Decrypt(""); err != nil || got != "" {
		t.Fatalf("Decrypt(\"\") with loaded key = (%q, %v), want (\"\", nil)", got, err)
	}
	if got, err := v.EncryptRaw(""); err != nil || got != "" {
		t.Fatalf("EncryptRaw(\"\") with loaded key = (%q, %v), want (\"\", nil)", got, err)
	}
	if got, err := v.DecryptRaw(""); err != nil || got != "" {
		t.Fatalf("DecryptRaw(\"\") with loaded key = (%q, %v), want (\"\", nil)", got, err)
	}
}

func TestTamperedAndTruncatedEveryPosition(t *testing.T) {
	v := New(t.TempDir())
	rawEnc, err := v.EncryptRaw("hi")
	if err != nil {
		t.Fatalf("EncryptRaw failed: %v", err)
	}
	rawBytes, err := base64.StdEncoding.DecodeString(rawEnc)
	if err != nil {
		t.Fatalf("decode rawEnc: %v", err)
	}

	for n := range len(rawBytes) {
		trunc := base64.StdEncoding.EncodeToString(rawBytes[:n])
		if got, err := v.Decrypt(EncryptedPrefix + trunc); err == nil {
			t.Fatalf("Decrypt(trunc=%d) succeeded with %q, want error", n, got)
		}
		if trunc == "" {
			continue
		}
		if got, err := v.DecryptRaw(trunc); err == nil {
			t.Fatalf("DecryptRaw(trunc=%d) succeeded with %q, want error", n, got)
		}
	}

	for i := range rawBytes {
		cp := cloneBytes(rawBytes)
		cp[i] ^= 0x01
		flipped := base64.StdEncoding.EncodeToString(cp)
		if got, err := v.Decrypt(EncryptedPrefix + flipped); err == nil {
			t.Fatalf("Decrypt(flip byte %d) succeeded with %q, want error", i, got)
		} else if !strings.Contains(err.Error(), "decrypt ciphertext") {
			t.Fatalf("Decrypt(flip byte %d) err = %v, want decrypt ciphertext error", i, err)
		}
		if got, err := v.DecryptRaw(flipped); err == nil {
			t.Fatalf("DecryptRaw(flip byte %d) succeeded with %q, want error", i, got)
		} else if !strings.Contains(err.Error(), "decrypt ciphertext") {
			t.Fatalf("DecryptRaw(flip byte %d) err = %v, want decrypt ciphertext error", i, err)
		}
	}
}

func TestRecoverAfterCorruptOrMissingKeyOnSameVault(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "keys", KeyFileName)
	if err := os.MkdirAll(filepath.Dir(keyPath), 0o700); err != nil {
		t.Fatalf("mkdir keys: %v", err)
	}
	if err := os.WriteFile(keyPath, []byte("bad-key"), 0o600); err != nil {
		t.Fatalf("write corrupt key: %v", err)
	}

	v := NewWithKeyFile(keyPath)
	rawSample := base64.StdEncoding.EncodeToString(make([]byte, 32))
	if _, err := v.Encrypt("secret"); err == nil || !strings.Contains(err.Error(), "parse vault key") {
		t.Fatalf("Encrypt err = %v, want parse vault key error", err)
	}
	if _, err := v.EncryptRaw("secret"); err == nil || !strings.Contains(err.Error(), "parse vault key") {
		t.Fatalf("EncryptRaw err = %v, want parse vault key error", err)
	}
	if _, err := v.DecryptRaw(rawSample); err == nil || !strings.Contains(err.Error(), "parse vault key") {
		t.Fatalf("DecryptRaw err = %v, want parse vault key error", err)
	}

	// Replace with a valid key; the same Vault instance must not have cached a bad state.
	validKey := make([]byte, keyByteLen)
	for i := range validKey {
		validKey[i] = byte(i + 7)
	}
	if err := os.WriteFile(keyPath, []byte(base64.StdEncoding.EncodeToString(validKey)+"\n"), 0o600); err != nil {
		t.Fatalf("write valid key: %v", err)
	}

	enc, err := v.Encrypt("recovered-secret")
	if err != nil {
		t.Fatalf("Encrypt after recovery failed: %v", err)
	}
	got, err := v.Decrypt(enc)
	if err != nil || got != "recovered-secret" {
		t.Fatalf("Decrypt after recovery = (%q, %v), want (%q, nil)", got, err, "recovered-secret")
	}

	// Missing key failure on Decrypt must also recover once the key is created.
	missingKeyPath := filepath.Join(t.TempDir(), "keys", KeyFileName)
	vMissing := NewWithKeyFile(missingKeyPath)
	if _, err := vMissing.Decrypt(enc); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("Decrypt with missing key err = %v, want os.ErrNotExist", err)
	}
	encNew, err := vMissing.Encrypt("created-later")
	if err != nil {
		t.Fatalf("Encrypt after missing-key Decrypt failed: %v", err)
	}
	gotNew, err := vMissing.Decrypt(encNew)
	if err != nil || gotNew != "created-later" {
		t.Fatalf("Decrypt after key creation = (%q, %v), want (%q, nil)", gotNew, err, "created-later")
	}
}

func TestEncryptRawAndDecryptRawKeyFileErrors(t *testing.T) {
	rawSample := base64.StdEncoding.EncodeToString(make([]byte, 32))

	t.Run("key path is directory", func(t *testing.T) {
		dirAsKey := filepath.Join(t.TempDir(), "key-dir")
		if err := os.MkdirAll(dirAsKey, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		v := NewWithKeyFile(dirAsKey)
		if _, err := v.EncryptRaw("secret"); err == nil || !strings.Contains(err.Error(), "read vault key") {
			t.Fatalf("EncryptRaw err = %v, want read vault key error", err)
		}
		if _, err := v.DecryptRaw(rawSample); err == nil || !strings.Contains(err.Error(), "read vault key") {
			t.Fatalf("DecryptRaw err = %v, want read vault key error", err)
		}
	})

	for _, keyLen := range []int{31, 33} {
		t.Run(fmt.Sprintf("wrong_key_len_%d", keyLen), func(t *testing.T) {
			keyPath := filepath.Join(t.TempDir(), KeyFileName)
			if err := os.WriteFile(keyPath, make([]byte, keyLen), 0o600); err != nil {
				t.Fatalf("write key: %v", err)
			}
			v := NewWithKeyFile(keyPath)
			if _, err := v.EncryptRaw("secret"); err == nil || !strings.Contains(err.Error(), "parse vault key") {
				t.Fatalf("EncryptRaw err = %v, want parse vault key error", err)
			}
			if _, err := v.DecryptRaw(rawSample); err == nil || !strings.Contains(err.Error(), "parse vault key") {
				t.Fatalf("DecryptRaw err = %v, want parse vault key error", err)
			}
		})
	}
}

func TestConcurrentEquivalentKeyPathsColdStart(t *testing.T) {
	const workers = 16
	dataDir := t.TempDir()
	keysDir := filepath.Join(dataDir, "keys")
	paths := []string{
		filepath.Join(keysDir, KeyFileName),
		filepath.Join(keysDir, ".", KeyFileName),
		filepath.Join(keysDir, "..", "keys", KeyFileName),
	}

	prefixed := make([]string, workers)
	rawEncs := make([]string, workers)
	wants := make([]string, workers)
	errs := make([]error, workers)

	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range workers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			v := NewWithKeyFile(paths[id%len(paths)])
			want := fmt.Sprintf("equiv-path-worker-%d", id)
			wants[id] = want
			<-start
			p, err := v.Encrypt(want)
			if err != nil {
				errs[id] = err
				return
			}
			r, err := v.EncryptRaw(want)
			if err != nil {
				errs[id] = err
				return
			}
			prefixed[id] = p
			rawEncs[id] = r
		}(i)
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("worker %d failed: %v", i, err)
		}
	}

	fresh := New(dataDir)
	for i := range workers {
		if got, err := fresh.Decrypt(prefixed[i]); err != nil || got != wants[i] {
			t.Fatalf("worker %d Decrypt = (%q, %v), want (%q, nil)", i, got, err, wants[i])
		}
		if got, err := fresh.DecryptRaw(rawEncs[i]); err != nil || got != wants[i] {
			t.Fatalf("worker %d DecryptRaw = (%q, %v), want (%q, nil)", i, got, err, wants[i])
		}
	}

	entries, err := os.ReadDir(keysDir)
	if err != nil {
		t.Fatalf("readdir keys: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != KeyFileName {
		t.Fatalf("unexpected files in keys dir: %v", entries)
	}
	info, err := os.Stat(filepath.Join(keysDir, KeyFileName))
	if err != nil {
		t.Fatalf("stat key: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key perms = %#o, want 0o600", info.Mode().Perm())
	}
}
