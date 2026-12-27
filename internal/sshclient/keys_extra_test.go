package sshclient

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func makeTestEncryptedEd25519PEM(t *testing.T, comment, passphrase string) (pemText string, pubLine string, fingerprint string) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	block, err := ssh.MarshalPrivateKeyWithPassphrase(priv, comment, []byte(passphrase))
	if err != nil {
		t.Fatal(err)
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	pubStr := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub)))
	if comment != "" {
		pubStr += " " + comment
	}
	return string(pem.EncodeToMemory(block)), pubStr, ssh.FingerprintSHA256(sshPub)
}

func assertNoAtomicTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir %s: %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("unexpected leftover atomic temp file %q in %s", entry.Name(), dir)
		}
	}
}

func assertKeyFileModes(t *testing.T, privPath, expectedPubLine string) {
	t.Helper()
	privInfo, err := os.Stat(privPath)
	if err != nil {
		t.Fatalf("stat private key %s: %v", privPath, err)
	}
	if perm := privInfo.Mode().Perm(); perm != 0o600 {
		t.Fatalf("private key %s mode = %04o, want 0600", privPath, perm)
	}

	pubPath := privPath + ".pub"
	pubInfo, err := os.Stat(pubPath)
	if err != nil {
		t.Fatalf("stat public key %s: %v", pubPath, err)
	}
	if perm := pubInfo.Mode().Perm(); perm != 0o644 {
		t.Fatalf("public key %s mode = %04o, want 0644", pubPath, perm)
	}

	pubRaw, err := os.ReadFile(pubPath)
	if err != nil {
		t.Fatalf("read public key %s: %v", pubPath, err)
	}
	if got, want := string(pubRaw), expectedPubLine+"\n"; got != want {
		t.Fatalf("public key content = %q, want %q", got, want)
	}
}

func TestGenerateEd25519KeyPermissionsAndDefaults(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.GenerateEd25519Key("   ", "comment"); err == nil {
		t.Fatal("expected error for blank key name")
	}

	// Blank comment defaults to "zenit-ops:<sanitized-name>".
	key, err := store.GenerateEd25519Key("Prod App #1", "  ")
	if err != nil {
		t.Fatalf("GenerateEd25519Key: %v", err)
	}
	if !strings.HasSuffix(key.PublicKey, " zenit-ops:prod-app-1") {
		t.Fatalf("expected default sanitized comment, got %q", key.PublicKey)
	}
	assertKeyFileModes(t, key.PrivateKeyPath, key.PublicKey)
	assertNoAtomicTempFiles(t, store.keysDir)

	// Encrypted key without saving passphrase must still be unlocked in memory,
	// have 0600/0644 permissions, and leave no passphrase vault file behind.
	encKey, err := store.GenerateEd25519KeyWithPassphrase("Session Enc Key", "enc@zenit", "s3cr3t!", false)
	if err != nil {
		t.Fatalf("GenerateEd25519KeyWithPassphrase: %v", err)
	}
	if !encKey.Encrypted || !encKey.Unlocked || encKey.HasSavedPassphrase {
		t.Fatalf("unexpected encrypted key flags: %+v", encKey)
	}
	assertKeyFileModes(t, encKey.PrivateKeyPath, encKey.PublicKey)
	assertNoAtomicTempFiles(t, store.keysDir)
	if store.HasSavedPassphrase(encKey.ID) {
		t.Fatal("expected no saved passphrase when savePassphrase=false")
	}
}

func TestImportKeyPermissionsAndValidation(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.ImportKey("  ", "pem", ""); err == nil {
		t.Fatal("expected error for blank key name")
	}
	if _, err := store.ImportKey("No Source", "  ", "  "); err == nil {
		t.Fatal("expected error when both rawPrivateKey and existingPath are empty")
	}

	rawPEM, _, expectedFP := makeTestEd25519PEM(t, "perm-check@zenit")
	imported, err := store.ImportKey("Perm Check PEM", rawPEM, "")
	if err != nil {
		t.Fatalf("ImportKey (PEM): %v", err)
	}
	if imported.Fingerprint != expectedFP || !imported.Managed || imported.Encrypted {
		t.Fatalf("unexpected imported key metadata: %+v", imported)
	}
	assertKeyFileModes(t, imported.PrivateKeyPath, imported.PublicKey)
	assertNoAtomicTempFiles(t, store.keysDir)

	encPEM, _, encFP := makeTestEncryptedEd25519PEM(t, "enc-perm@zenit", "pass-123")
	encImported, err := store.ImportKeyWithPassphrase("Enc Perm PEM", encPEM, "", "pass-123", false)
	if err != nil {
		t.Fatalf("ImportKeyWithPassphrase (PEM): %v", err)
	}
	if encImported.Fingerprint != encFP || !encImported.Encrypted || !encImported.Unlocked || encImported.HasSavedPassphrase {
		t.Fatalf("unexpected encrypted imported key metadata: %+v", encImported)
	}
	assertKeyFileModes(t, encImported.PrivateKeyPath, encImported.PublicKey)
	assertNoAtomicTempFiles(t, store.keysDir)
}

func TestImportKeyEncryptedEdgeCasesAndCompanionPub(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	extDir := t.TempDir()
	otherDir := t.TempDir()

	// 1. Unencrypted external key without companion .pub derives public key cleanly.
	plainPEM, _, plainFP := makeTestEd25519PEM(t, "no-pub@zenit")
	plainPath := filepath.Join(extDir, "id_plain_nopub")
	if err := os.WriteFile(plainPath, []byte(plainPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	plainKey, err := store.ImportKey("Plain No Pub", "", plainPath)
	if err != nil {
		t.Fatalf("ImportKey plain without .pub: %v", err)
	}
	if plainKey.Fingerprint != plainFP || plainKey.Managed || plainKey.PublicKey == "" {
		t.Fatalf("unexpected plain key metadata: %+v", plainKey)
	}

	// 2. Unencrypted external key with oversized companion .pub falls back to derived pubkey.
	bigPubPath := filepath.Join(extDir, "id_big_pub")
	if err := os.WriteFile(bigPubPath, []byte(plainPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bigPubPath+".pub", bytes.Repeat([]byte("A"), maxSSHKeyImportBytes+1), 0o644); err != nil {
		t.Fatal(err)
	}
	bigPubKey, err := store.ImportKey("Plain Big Pub", "", bigPubPath)
	if err != nil {
		t.Fatalf("ImportKey plain with oversized .pub: %v", err)
	}
	if bigPubKey.Fingerprint != plainFP || !strings.HasPrefix(bigPubKey.PublicKey, "ssh-ed25519 ") {
		t.Fatalf("expected fallback derived pubkey when companion .pub is oversized, got %+v", bigPubKey)
	}

	// 3. Encrypted external key with passphrase and NO companion .pub.
	encPEM, encPub, encFP := makeTestEncryptedEd25519PEM(t, "enc-ext@zenit", "ext-pass")
	encNoPubPath := filepath.Join(extDir, "id_enc_nopub")
	if err := os.WriteFile(encNoPubPath, []byte(encPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ImportKeyWithPassphrase("Enc Missing Pub", "", encNoPubPath, "", false); err == nil {
		t.Fatal("expected error for encrypted local key with neither passphrase nor .pub")
	}
	if _, err := store.ImportKeyWithPassphrase("Enc Wrong Pass", "", encNoPubPath, "wrong", false); err == nil {
		t.Fatal("expected error for encrypted local key with wrong passphrase")
	}
	encUnlocked, err := store.ImportKeyWithPassphrase("Enc No Pub With Pass", "", encNoPubPath, "ext-pass", false)
	if err != nil {
		t.Fatalf("ImportKeyWithPassphrase enc without .pub: %v", err)
	}
	if !encUnlocked.Encrypted || !encUnlocked.Unlocked || encUnlocked.Fingerprint != encFP {
		t.Fatalf("unexpected encrypted key without .pub: %+v", encUnlocked)
	}

	// 4. Encrypted external key with empty, invalid, and symlink-escaping companion .pub.
	encBadPubPath := filepath.Join(extDir, "id_enc_badpub")
	if err := os.WriteFile(encBadPubPath, []byte(encPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(encBadPubPath+".pub", []byte("   \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ImportKeyWithPassphrase("Enc Empty Pub", "", encBadPubPath, "", false); err == nil {
		t.Fatal("expected error for encrypted local key with empty .pub")
	}
	if err := os.WriteFile(encBadPubPath+".pub", []byte("not-an-ssh-public-key\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ImportKeyWithPassphrase("Enc Corrupt Pub", "", encBadPubPath, "", false); err == nil {
		t.Fatal("expected error for encrypted local key with invalid .pub")
	}
	outsidePub := filepath.Join(otherDir, "outside.pub")
	if err := os.WriteFile(outsidePub, []byte(encPub+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(encBadPubPath + ".pub")
	if err := os.Symlink(outsidePub, encBadPubPath+".pub"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ImportKeyWithPassphrase("Enc Symlink Pub", "", encBadPubPath, "", false); err == nil {
		t.Fatal("expected error for encrypted local key with symlink-escaping .pub")
	}

	// 5. Encrypted external key with valid companion .pub: works both without and with passphrase.
	encWithPubPath := filepath.Join(extDir, "id_enc_withpub")
	if err := os.WriteFile(encWithPubPath, []byte(encPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(encWithPubPath+".pub", []byte(encPub+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	encMetaOnly, err := store.ImportKey("Enc Meta Only", "", encWithPubPath)
	if err != nil {
		t.Fatalf("ImportKey encrypted with valid companion .pub: %v", err)
	}
	if !encMetaOnly.Encrypted || encMetaOnly.Unlocked || encMetaOnly.Fingerprint != encFP || !strings.Contains(encMetaOnly.PublicKey, "enc-ext@zenit") {
		t.Fatalf("unexpected metadata-only encrypted key: %+v", encMetaOnly)
	}
	if err := store.UnlockKey(encMetaOnly.ID, "ext-pass"); err != nil {
		t.Fatalf("UnlockKey: %v", err)
	}
	if got, ok := store.GetKey(encMetaOnly.ID); !ok || !got.Unlocked {
		t.Fatalf("expected key unlocked after UnlockKey, got ok=%v key=%+v", ok, got)
	}
	store.LockKey(encMetaOnly.ID)
	if got, ok := store.GetKey(encMetaOnly.ID); !ok || got.Unlocked {
		t.Fatalf("expected key locked after LockKey, got ok=%v key=%+v", ok, got)
	}

	encPassAndPub, err := store.ImportKeyWithPassphrase("Enc Pass And Pub", "", encWithPubPath, "ext-pass", false)
	if err != nil {
		t.Fatalf("ImportKeyWithPassphrase with pass and .pub: %v", err)
	}
	if !encPassAndPub.Encrypted || !encPassAndPub.Unlocked || !strings.Contains(encPassAndPub.PublicKey, "enc-ext@zenit") {
		t.Fatalf("unexpected encrypted key with passphrase and .pub: %+v", encPassAndPub)
	}
}

func TestImportKeyPathTraversalAndSizeRejection(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	extDir := t.TempDir()
	otherDir := t.TempDir()
	pemContent, _, expectedFP := makeTestEd25519PEM(t, "home-key@zenit")

	if _, _, err := readExistingKeyFile("   "); err == nil {
		t.Fatal("expected error for empty path in readExistingKeyFile")
	}
	if _, err := store.ImportKey("NUL", "", filepath.Join(extDir, "k\x00ey")); err == nil {
		t.Fatal("expected error for NUL byte in path")
	}
	if _, err := store.ImportKey("Rel Traversal", "", "../secret"); err == nil {
		t.Fatal("expected error for relative traversal path")
	}
	if _, err := store.ImportKey("Dir Path", "", extDir); err == nil {
		t.Fatal("expected error when existingPath is a directory")
	}
	if _, err := store.ImportKey("Missing Path", "", filepath.Join(extDir, "does_not_exist")); err == nil {
		t.Fatal("expected error for missing key file")
	}

	oversizedPath := filepath.Join(extDir, "id_oversized")
	if err := os.WriteFile(oversizedPath, bytes.Repeat([]byte("X"), maxSSHKeyImportBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ImportKey("Oversized", "", oversizedPath); err == nil {
		t.Fatal("expected error for oversized key file")
	}

	outsideKey := filepath.Join(otherDir, "outside_key")
	if err := os.WriteFile(outsideKey, []byte(pemContent), 0o600); err != nil {
		t.Fatal(err)
	}
	linkPath := filepath.Join(extDir, "link_key")
	if err := os.Symlink(outsideKey, linkPath); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ImportKey("Symlink Escape", "", linkPath); err == nil {
		t.Fatal("expected error for symlink escaping parent directory")
	}

	// Verify "~/" expansion resolves under HOME.
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	sshDir := filepath.Join(fakeHome, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	homeKeyPath := filepath.Join(sshDir, "id_home")
	if err := os.WriteFile(homeKeyPath, []byte(pemContent), 0o600); err != nil {
		t.Fatal(err)
	}
	homeKey, err := store.ImportKey("Home Key", "", "~/.ssh/id_home")
	if err != nil {
		t.Fatalf("ImportKey with ~/ path: %v", err)
	}
	if homeKey.PrivateKeyPath != homeKeyPath || homeKey.Fingerprint != expectedFP {
		t.Fatalf("unexpected ~/ imported key: %+v", homeKey)
	}
	if got := expandKeyPath("  /abs/path  "); got != "/abs/path" {
		t.Fatalf("expandKeyPath(/abs/path) = %q", got)
	}
}

func TestUnlockLockListAndDeleteKeyLifecycle(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}

	if got := store.getUnlockedSigner("k", "/tmp/k"); got != nil {
		t.Fatal("expected nil signer on empty store")
	}
	if err := store.UnlockKeyWithOptions(" ", "pw", false); err == nil {
		t.Fatal("expected error for empty keyID")
	}
	if err := store.UnlockKeyWithOptions("key-1", "", false); err == nil {
		t.Fatal("expected error for empty passphrase")
	}
	if err := store.UnlockKeyWithOptions("key-missing", "pw", false); err == nil {
		t.Fatal("expected error for missing keyID")
	}
	if err := store.LockKeyWithOptions("  ", true); err != nil {
		t.Fatalf("LockKeyWithOptions empty keyID: %v", err)
	}
	if err := store.DeleteKey("key-missing"); err == nil {
		t.Fatal("expected error deleting unknown key")
	}
	if err := store.DeleteKeyPassphrase(""); err == nil {
		t.Fatal("expected error for empty keyID in DeleteKeyPassphrase")
	}
	if err := store.DeleteKeyPassphrase("key-missing"); err == nil {
		t.Fatal("expected error for unknown keyID in DeleteKeyPassphrase")
	}
	if store.HasSavedPassphrase("  ") {
		t.Fatal("expected false for blank keyID in HasSavedPassphrase")
	}

	key, err := store.GenerateEd25519KeyWithPassphrase("Lifecycle Key", "life@zenit", "life-pass", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UnlockKeyWithOptions(key.ID, "wrong-pass", false); err == nil {
		t.Fatal("expected error for wrong passphrase")
	}
	if sig := store.getUnlockedSigner("", key.PrivateKeyPath); sig == nil {
		t.Fatal("expected unlocked signer lookup by path")
	}
	if sig := store.getUnlockedSigner(key.ID, ""); sig == nil {
		t.Fatal("expected unlocked signer lookup by ID")
	}
	if sig := store.getUnlockedSigner("other", "/no/such/path"); sig != nil {
		t.Fatal("expected nil signer for unmatched ID and path")
	}

	// Lock without forgetting passphrase preserves HasSavedPassphrase.
	if err := store.LockKeyWithOptions(key.ID, false); err != nil {
		t.Fatalf("LockKeyWithOptions(forget=false): %v", err)
	}
	if got, ok := store.GetKey(key.ID); !ok || got.Unlocked || !got.HasSavedPassphrase {
		t.Fatalf("expected locked with saved passphrase, got ok=%v key=%+v", ok, got)
	}

	// Lock with forget=true removes saved passphrase.
	if err := store.LockKeyWithOptions(key.ID, true); err != nil {
		t.Fatalf("LockKeyWithOptions(forget=true): %v", err)
	}
	if got, ok := store.GetKey(key.ID); !ok || got.Unlocked || got.HasSavedPassphrase {
		t.Fatalf("expected locked without saved passphrase, got ok=%v key=%+v", ok, got)
	}
	if err := store.DeleteKeyPassphrase(key.ID); err != nil {
		t.Fatalf("DeleteKeyPassphrase with none saved should succeed: %v", err)
	}

	// Verify ListKeys detects encrypted key on disk even when metadata says encrypted=false.
	store.mu.Lock()
	store.keys[0].Encrypted = false
	store.mu.Unlock()
	listed := store.ListKeys()
	if len(listed) != 1 || !listed[0].Encrypted {
		t.Fatalf("expected ListKeys to detect encrypted key on disk, got %+v", listed)
	}

	// Verify UnlockKey reports error when private key file is removed from disk.
	missingKeyPath := key.PrivateKeyPath + ".gone"
	if err := os.Rename(key.PrivateKeyPath, missingKeyPath); err != nil {
		t.Fatal(err)
	}
	if err := store.UnlockKey(key.ID, "life-pass"); err == nil {
		t.Fatal("expected error when key file is missing on disk")
	}
	if err := os.Rename(missingKeyPath, key.PrivateKeyPath); err != nil {
		t.Fatal(err)
	}

	// DeleteKey clears host KeyID, group DefaultKeyID, managed priv+.pub files, and saved passphrase.
	host, err := store.Add(Host{Name: "H1", Host: "10.0.0.1", Port: 22, User: "root", KeyID: key.ID})
	if err != nil {
		t.Fatal(err)
	}
	grp, err := store.UpsertGroup(SSHGroup{Name: "G1", DefaultKeyID: key.ID, HostIDs: []string{host.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteKey(key.ID); err != nil {
		t.Fatalf("DeleteKey: %v", err)
	}
	if _, err := os.Stat(key.PrivateKeyPath); !os.IsNotExist(err) {
		t.Fatalf("expected private key removed, err=%v", err)
	}
	if _, err := os.Stat(key.PrivateKeyPath + ".pub"); !os.IsNotExist(err) {
		t.Fatalf("expected .pub file removed, err=%v", err)
	}
	if h, _ := store.Get(host.ID); h.KeyID != "" {
		t.Fatalf("expected host KeyID cleared, got %q", h.KeyID)
	}
	if g, _ := store.GetGroup(grp.ID); g.DefaultKeyID != "" {
		t.Fatalf("expected group DefaultKeyID cleared, got %q", g.DefaultKeyID)
	}
	if _, ok := store.GetKey(key.ID); ok {
		t.Fatal("expected deleted key not found in GetKey")
	}

	// loadKeys handles JSON null and rejects malformed JSON.
	if err := os.WriteFile(store.keysFile, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.loadKeys(); err != nil {
		t.Fatalf("loadKeys(null): %v", err)
	}
	if store.keys == nil || len(store.keys) != 0 {
		t.Fatalf("expected empty non-nil keys slice for JSON null, got %#v", store.keys)
	}
	if err := os.WriteFile(store.keysFile, []byte("{bad"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := store.loadKeys(); err == nil {
		t.Fatal("expected error for malformed ssh_keys.json")
	}
}

func TestDiscoverLocalKeys(t *testing.T) {
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)

	if got := DiscoverLocalKeys(); len(got) != 0 {
		t.Fatalf("expected empty list when ~/.ssh is missing, got %+v", got)
	}

	sshDir := filepath.Join(fakeHome, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatal(err)
	}
	// Entries that must be skipped.
	if err := os.Mkdir(filepath.Join(sshDir, "subdir"), 0o700); err != nil {
		t.Fatal(err)
	}
	for _, skipName := range []string{"id_ed25519.pub", "known_hosts", "known_hosts.old", "config", "authorized_keys"} {
		if err := os.WriteFile(filepath.Join(sshDir, skipName), []byte("PRIVATE KEY"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sshDir, "huge_key"), bytes.Repeat([]byte("A"), 32769), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "notes.txt"), []byte("hello world"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "broken_key"), []byte("-----BEGIN OPENSSH PRIVATE KEY-----\nbad"), 0o600); err != nil {
		t.Fatal(err)
	}

	plainPEM, _, plainFP := makeTestEd25519PEM(t, "disc-plain@zenit")
	if err := os.WriteFile(filepath.Join(sshDir, "id_plain"), []byte(plainPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	encPEM, encPub, encFP := makeTestEncryptedEd25519PEM(t, "disc-enc@zenit", "disc-pass")
	if err := os.WriteFile(filepath.Join(sshDir, "id_enc_pub"), []byte(encPEM), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "id_enc_pub.pub"), []byte(encPub+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "id_enc_nopub"), []byte(encPEM), 0o600); err != nil {
		t.Fatal(err)
	}

	found := DiscoverLocalKeys()
	byName := make(map[string]DiscoveredKey, len(found))
	for _, dk := range found {
		byName[dk.Name] = dk
	}
	if len(byName) != 3 {
		t.Fatalf("expected 3 discovered keys, got %+v", found)
	}
	if dk := byName["id_plain"]; dk.Encrypted || dk.Fingerprint != plainFP || dk.Algorithm != "ssh-ed25519" {
		t.Fatalf("unexpected id_plain discovery: %+v", dk)
	}
	if dk := byName["id_enc_pub"]; !dk.Encrypted || dk.Fingerprint != encFP || dk.Algorithm != "ssh-ed25519" {
		t.Fatalf("unexpected id_enc_pub discovery: %+v", dk)
	}
	if dk := byName["id_enc_nopub"]; !dk.Encrypted || dk.Algorithm != "encrypted" || dk.Fingerprint != "" {
		t.Fatalf("unexpected id_enc_nopub discovery: %+v", dk)
	}
}

func TestAssignKeyToHostsAndSanitizeKeyName(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	key, err := store.GenerateEd25519Key("Shared Key", "shared@zenit")
	if err != nil {
		t.Fatal(err)
	}
	h1, err := store.Add(Host{Name: "N1", Host: "10.0.1.1", Port: 22, User: "ops", KeyPath: "~/.ssh/legacy"})
	if err != nil {
		t.Fatal(err)
	}
	h2, err := store.Add(Host{Name: "N2", Host: "10.0.1.2", Port: 22, User: "ops"})
	if err != nil {
		t.Fatal(err)
	}

	if _, err := store.AssignKeyToHosts(" ", []string{h1.ID}); err == nil {
		t.Fatal("expected error for blank keyID")
	}
	if _, err := store.AssignKeyToHosts(key.ID, nil); err == nil {
		t.Fatal("expected error for empty hostIDs")
	}
	if _, err := store.AssignKeyToHosts("key-missing", []string{h1.ID}); err == nil {
		t.Fatal("expected error for unknown keyID")
	}
	if _, err := store.AssignKeyToHosts(key.ID, []string{"  "}); err == nil {
		t.Fatal("expected error for whitespace-only hostIDs")
	}
	if _, err := store.AssignKeyToHosts(key.ID, []string{"ssh-missing"}); err == nil {
		t.Fatal("expected error when no hosts match")
	}

	updated, err := store.AssignKeyToHosts(key.ID, []string{h1.ID})
	if err != nil {
		t.Fatalf("AssignKeyToHosts: %v", err)
	}
	if len(updated) != 1 || updated[0].KeyID != key.ID || updated[0].KeyPath != "" {
		t.Fatalf("unexpected updated hosts: %+v", updated)
	}
	if got, _ := store.Get(h2.ID); got.KeyID != "" {
		t.Fatalf("unrelated host should not be modified: %+v", got)
	}

	cases := map[string]string{
		"  My Prod Key! #1  ": "my-prod-key-1",
		"!!!":                 "key",
		"":                    "key",
		"web_01-eu":           "web_01-eu",
	}
	for in, want := range cases {
		if got := sanitizeKeyName(in); got != want {
			t.Errorf("sanitizeKeyName(%q) = %q, want %q", in, got, want)
		}
	}
}
