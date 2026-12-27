package tasks

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSaveWorkspaceLockedAtomicPermissionsAndNoTempFiles(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	task, err := store.Create("ws-atomic", Task{Title: "Persist durably"})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if task.ID == "" {
		t.Fatal("expected generated task ID")
	}

	tasksDir := filepath.Join(dataDir, "tasks")
	target := filepath.Join(tasksDir, "ws-atomic.json")
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat target: %v", err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("expected task file perm 0600, got %04o", perm)
		}
		dirInfo, err := os.Stat(tasksDir)
		if err != nil {
			t.Fatalf("stat tasks dir: %v", err)
		}
		if perm := dirInfo.Mode().Perm(); perm != 0o700 {
			t.Fatalf("expected tasks dir perm 0700, got %04o", perm)
		}
	}

	entries, err := os.ReadDir(tasksDir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("unexpected leftover temp file: %s", entry.Name())
		}
	}

	// Re-open store from disk to confirm durable persisted content.
	reloaded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload NewStore: %v", err)
	}
	got, ok := reloaded.Get("ws-atomic", task.ID)
	if !ok || got.Title != "Persist durably" {
		t.Fatalf("reloaded task mismatch: ok=%v task=%+v", ok, got)
	}
}

func TestAcquireFileLockWritesPIDAndUniqueNonceToken(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "tasks.lock")

	var tokens [2]string
	for i := range tokens {
		unlock, err := acquireFileLock(lockPath, time.Second, time.Minute)
		if err != nil {
			t.Fatalf("acquireFileLock[%d]: %v", i, err)
		}
		raw, err := os.ReadFile(lockPath)
		if err != nil {
			unlock()
			t.Fatalf("read lock[%d]: %v", i, err)
		}
		tok := strings.TrimSpace(string(raw))
		parts := strings.Fields(tok)
		if len(parts) != 3 {
			unlock()
			t.Fatalf("expected lock token '<pid> <timestamp> <nonce>', got %q", tok)
		}
		if parts[0] != strconv.Itoa(os.Getpid()) {
			unlock()
			t.Fatalf("expected PID %d, got %q", os.Getpid(), parts[0])
		}
		if _, err := strconv.ParseInt(parts[1], 10, 64); err != nil {
			unlock()
			t.Fatalf("expected numeric timestamp, got %q: %v", parts[1], err)
		}
		nonceBytes, err := hex.DecodeString(parts[2])
		if err != nil || len(nonceBytes) != 16 {
			unlock()
			t.Fatalf("expected 16-byte hex nonce, got %q (err=%v)", parts[2], err)
		}
		tokens[i] = tok
		unlock()
		if _, err := os.Stat(lockPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected lockfile removed on unlock[%d], stat err=%v", i, err)
		}
	}

	if tokens[0] == tokens[1] {
		t.Fatalf("expected unique lock tokens across acquisitions, both were %q", tokens[0])
	}
}

func TestAcquireFileLockUnlockDoesNotRemoveOtherHolderLock(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "tasks.lock")

	unlockFirst, err := acquireFileLock(lockPath, time.Second, time.Minute)
	if err != nil {
		t.Fatalf("acquireFileLock first: %v", err)
	}

	// Simulate lock takeover by another process/holder with a different token.
	otherToken := "999999 1700000000000000000 deadbeefdeadbeefdeadbeefdeadbeef"
	tmpPath := lockPath + ".replacement"
	if err := os.WriteFile(tmpPath, []byte(otherToken+"\n"), 0o600); err != nil {
		t.Fatalf("write replacement lock: %v", err)
	}
	if err := os.Rename(tmpPath, lockPath); err != nil {
		t.Fatalf("replace lock: %v", err)
	}

	// First holder's unlock must NOT delete the new holder's lockfile.
	unlockFirst()

	raw, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("expected replacement lockfile to remain intact, read err=%v", err)
	}
	if got := strings.TrimSpace(string(raw)); got != otherToken {
		t.Fatalf("expected replacement token %q, got %q", otherToken, got)
	}

	// Double unlock after a legitimate re-acquisition must also leave the new lock alone.
	if err := os.Remove(lockPath); err != nil {
		t.Fatalf("cleanup replacement lock: %v", err)
	}
	unlockA, err := acquireFileLock(lockPath, time.Second, time.Minute)
	if err != nil {
		t.Fatalf("acquireFileLock A: %v", err)
	}
	unlockA()
	unlockB, err := acquireFileLock(lockPath, time.Second, time.Minute)
	if err != nil {
		t.Fatalf("acquireFileLock B: %v", err)
	}
	unlockA()
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("second unlockA removed lock B: %v", err)
	}
	unlockB()
}

func TestRemoveStaleFileLockChecksTokenAndAge(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "stale.lock")
	staleToken := "424242 1700000000000000000 0102030405060708090a0b0c0d0e0f10"
	if err := os.WriteFile(lockPath, []byte(staleToken+"\n"), 0o600); err != nil {
		t.Fatalf("write lock: %v", err)
	}

	// Fresh lock with matching token must NOT be removed.
	if removeStaleFileLock(lockPath, staleToken, 5*time.Second) {
		t.Fatal("must not remove fresh lockfile")
	}
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("fresh lockfile should still exist: %v", err)
	}

	// Make lock stale.
	oldTime := time.Now().Add(-30 * time.Second)
	if err := os.Chtimes(lockPath, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes stale lock: %v", err)
	}

	// Stale lock with mismatched token must NOT be removed.
	if removeStaleFileLock(lockPath, "different-token", 5*time.Second) {
		t.Fatal("must not remove stale lockfile when token does not match")
	}
	if _, err := os.Stat(lockPath); err != nil {
		t.Fatalf("stale lockfile should still exist after token mismatch: %v", err)
	}

	// Stale lock with matching token IS removed.
	if !removeStaleFileLock(lockPath, staleToken, 5*time.Second) {
		t.Fatal("expected stale lockfile removal when both token and age match")
	}
	if _, err := os.Stat(lockPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected stale lockfile removed, stat err=%v", err)
	}
}

func TestAcquireFileLockRecoversStaleLock(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "recover.lock")
	staleToken := "111111 1700000000000000000 aaaabbbbccccddddeeeeffff00001111"
	if err := os.WriteFile(lockPath, []byte(staleToken+"\n"), 0o600); err != nil {
		t.Fatalf("write stale lock: %v", err)
	}
	oldTime := time.Now().Add(-30 * time.Second)
	if err := os.Chtimes(lockPath, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes stale lock: %v", err)
	}

	unlock, err := acquireFileLock(lockPath, time.Second, 5*time.Second)
	if err != nil {
		t.Fatalf("acquireFileLock stale recovery: %v", err)
	}
	defer unlock()

	raw, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("read recovered lock: %v", err)
	}
	if got := strings.TrimSpace(string(raw)); got == "" || got == staleToken {
		t.Fatalf("expected new lock token after stale recovery, got %q", got)
	}
}

func TestLoadAllSkipsHiddenDotfilesAndInvalidWorkspaceFilenames(t *testing.T) {
	dataDir := t.TempDir()
	tasksDir := filepath.Join(dataDir, "tasks")
	if err := os.MkdirAll(tasksDir, 0o700); err != nil {
		t.Fatalf("mkdir tasks: %v", err)
	}

	// Hidden dotfiles (even with malformed JSON) must be skipped.
	skipped := map[string]string{
		".json":                  "{invalid",
		".hidden.json":           "{invalid",
		".ws-valid.json.123.tmp": "{invalid",
		"..json":                 "{invalid",
		"...json":                "{invalid",
		" ws-untrimmed .json":    "{invalid",
		"   .json":               "{invalid",
		"ws-valid.json":          `[{"id":"task-1","workspaceId":"ws-valid","title":"Valid task"}]`,
	}
	for name, content := range skipped {
		if err := os.WriteFile(filepath.Join(tasksDir, name), []byte(content), 0o600); err != nil {
			t.Fatalf("write %q: %v", name, err)
		}
	}

	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore should ignore hidden/invalid filenames, got: %v", err)
	}
	if got := store.List("ws-valid"); len(got) != 1 || got[0].ID != "task-1" {
		t.Fatalf("expected ws-valid task to load, got %+v", got)
	}
	if got := store.List(".hidden"); len(got) != 0 {
		t.Fatalf("expected .hidden not loaded, got %+v", got)
	}
	if got := store.List("ws-untrimmed"); len(got) != 0 {
		t.Fatalf("expected untrimmed workspace file not loaded, got %+v", got)
	}
}

func TestValidateWorkspaceIDRejectsNULBytes(t *testing.T) {
	cases := []string{
		"\x00",
		"ws\x00id",
		"ws-id\x00",
		"\x00ws-id",
		"  ws\x00id  ",
	}
	for _, wsID := range cases {
		if got, err := validateWorkspaceID(wsID); !errors.Is(err, ErrInvalidTask) {
			t.Errorf("validateWorkspaceID(%q) = (%q, %v), want ErrInvalidTask", wsID, got, err)
		}
	}

	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if _, err := store.Create("ws\x00evil", Task{Title: "Should fail"}); !errors.Is(err, ErrInvalidTask) {
		t.Fatalf("Create with NUL workspaceID: got %v, want ErrInvalidTask", err)
	}
}
