package memory

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSaveWorkspaceAtomicDurabilityAndPerms(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	created, err := store.Create("ws-durable", Entry{
		Type:    TypeADR,
		Title:   "Use fsutil atomic writes",
		Content: "Ensure Sync() and 0600 permissions before rename.",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	targetPath := store.workspaceFilePath("ws-durable")
	info, err := os.Stat(targetPath)
	if err != nil {
		t.Fatalf("stat target file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected target file mode 0600, got %#o", perm)
	}

	dirInfo, err := os.Stat(store.dir)
	if err != nil {
		t.Fatalf("stat memory dir: %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm != 0o700 {
		t.Fatalf("expected memory dir mode 0700, got %#o", perm)
	}

	// Ensure neither legacy nor fsutil temp files remain on disk.
	dirEntries, err := os.ReadDir(store.dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	for _, de := range dirEntries {
		if strings.HasSuffix(de.Name(), ".tmp") {
			t.Fatalf("unexpected leftover temp file: %s", de.Name())
		}
	}

	reloaded, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("reload NewStore: %v", err)
	}
	got, ok := reloaded.Get("ws-durable", created.ID)
	if !ok {
		t.Fatalf("expected reloaded entry %s to exist", created.ID)
	}
	if got.Title != created.Title || got.Content != created.Content {
		t.Fatalf("reloaded entry mismatch: got %+v want %+v", got, created)
	}
}

func TestAcquireFileLockTokenFormatAndUniqueness(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "token.lock")

	unlock1, err := acquireFileLock(lockPath, time.Second, time.Minute)
	if err != nil {
		t.Fatalf("acquireFileLock 1: %v", err)
	}
	info, err := os.Stat(lockPath)
	if err != nil {
		t.Fatalf("stat lockfile: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected lockfile mode 0600, got %#o", perm)
	}
	raw1, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("read lockfile 1: %v", err)
	}
	parts := strings.Fields(string(raw1))
	if len(parts) != 3 {
		t.Fatalf("expected 3 token fields (pid timestamp nonce), got %d in %q", len(parts), string(raw1))
	}
	if gotPID, err := strconv.Atoi(parts[0]); err != nil || gotPID != os.Getpid() {
		t.Fatalf("expected pid %d, got %q (err=%v)", os.Getpid(), parts[0], err)
	}
	if _, err := strconv.ParseInt(parts[1], 10, 64); err != nil {
		t.Fatalf("expected integer unixnano timestamp, got %q (err=%v)", parts[1], err)
	}
	nonceBytes, err := hex.DecodeString(parts[2])
	if err != nil || len(nonceBytes) != 16 {
		t.Fatalf("expected 16-byte hex nonce, got %q (len=%d err=%v)", parts[2], len(nonceBytes), err)
	}
	unlock1()

	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("expected lockfile removed after unlock, stat err=%v", err)
	}

	unlock2, err := acquireFileLock(lockPath, time.Second, time.Minute)
	if err != nil {
		t.Fatalf("acquireFileLock 2: %v", err)
	}
	raw2, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("read lockfile 2: %v", err)
	}
	if string(raw2) == string(raw1) {
		t.Fatalf("expected distinct lock tokens across acquisitions, both were %q", string(raw1))
	}
	unlock2()
}

func TestAcquireFileLockSlowHolderDoesNotDeleteNewerLock(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "stale.lock")

	unlock1, err := acquireFileLock(lockPath, time.Second, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("holder 1 acquire: %v", err)
	}

	// Simulate holder 1 stalling past staleAfter so holder 2 reclaims the lock.
	oldTime := time.Now().Add(-2 * time.Second)
	if err := os.Chtimes(lockPath, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes stale lock: %v", err)
	}

	unlock2, err := acquireFileLock(lockPath, time.Second, 50*time.Millisecond)
	if err != nil {
		t.Fatalf("holder 2 acquire: %v", err)
	}
	holder2Token, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("read holder 2 lock token: %v", err)
	}

	// Slow holder 1 wakes up and unlocks (twice to verify idempotency).
	unlock1()
	unlock1()

	// Holder 2's lock must still exist untouched.
	afterUnlock1, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("expected holder 2 lock to survive holder 1 unlock, read err=%v", err)
	}
	if string(afterUnlock1) != string(holder2Token) {
		t.Fatalf("holder 2 lock token changed: got %q want %q", string(afterUnlock1), string(holder2Token))
	}

	// A third contender must still time out while holder 2 owns the lock.
	if _, err := acquireFileLock(lockPath, 35*time.Millisecond, time.Minute); err == nil {
		t.Fatal("expected contender to time out while holder 2 lock is intact")
	}

	// Once holder 2 unlocks, the lockfile is removed and a new holder can acquire it.
	unlock2()
	if _, err := os.Stat(lockPath); !os.IsNotExist(err) {
		t.Fatalf("expected lockfile removed after holder 2 unlock, stat err=%v", err)
	}
	unlock3, err := acquireFileLock(lockPath, time.Second, time.Minute)
	if err != nil {
		t.Fatalf("holder 3 acquire after release: %v", err)
	}
	unlock3()
}

func TestAcquireFileLockForeignOrMissingOnUnlock(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "edge.lock")

	unlock1, err := acquireFileLock(lockPath, time.Second, time.Minute)
	if err != nil {
		t.Fatalf("acquireFileLock foreign test: %v", err)
	}
	const foreign = "99999 123456 deadbeef\n"
	if err := os.WriteFile(lockPath, []byte(foreign), 0o600); err != nil {
		t.Fatalf("overwrite lockfile with foreign token: %v", err)
	}
	unlock1()
	got, err := os.ReadFile(lockPath)
	if err != nil {
		t.Fatalf("expected foreign lockfile to remain, err=%v", err)
	}
	if string(got) != foreign {
		t.Fatalf("unexpected lockfile content: got %q want %q", string(got), foreign)
	}

	// Removing the foreign lock lets a new holder acquire cleanly; unlocking after
	// external deletion must be a clean no-op.
	if err := os.Remove(lockPath); err != nil {
		t.Fatalf("remove foreign lock: %v", err)
	}
	unlockMissing, err := acquireFileLock(lockPath, time.Second, time.Minute)
	if err != nil {
		t.Fatalf("acquireFileLock missing test: %v", err)
	}
	if err := os.Remove(lockPath); err != nil {
		t.Fatalf("remove lock before unlock: %v", err)
	}
	unlockMissing()
}

func TestReloadWorkspaceUsesOpenHandleStatAndStamps(t *testing.T) {
	dataDir := t.TempDir()
	store, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	created, err := store.Create("ws-toctou", Entry{
		Type:    TypeGotcha,
		Title:   "Initial",
		Content: "Initial content",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	target := store.workspaceFilePath("ws-toctou")
	info, err := os.Stat(target)
	if err != nil {
		t.Fatalf("stat target: %v", err)
	}
	wantStamp := fileStamp{exists: true, modTime: info.ModTime(), size: info.Size()}

	store.mu.Lock()
	if got := store.stamps["ws-toctou"]; !got.equal(wantStamp) {
		store.mu.Unlock()
		t.Fatalf("stamp mismatch after Create: got %+v want %+v", got, wantStamp)
	}
	// Inject a sentinel entry while keeping the matching stamp to verify force=false skips re-read via f.Stat().
	store.entries["ws-toctou"] = []Entry{{ID: "sentinel", Title: "Sentinel"}}
	if err := store.reloadWorkspaceFileLocked("ws-toctou", false); err != nil {
		store.mu.Unlock()
		t.Fatalf("reloadWorkspaceFileLocked(false): %v", err)
	}
	if len(store.entries["ws-toctou"]) != 1 || store.entries["ws-toctou"][0].ID != "sentinel" {
		store.mu.Unlock()
		t.Fatalf("expected force=false with matching f.Stat stamp to skip reload, got %+v", store.entries["ws-toctou"])
	}
	// force=true must reload from the open handle.
	if err := store.reloadWorkspaceLocked("ws-toctou"); err != nil {
		store.mu.Unlock()
		t.Fatalf("reloadWorkspaceLocked: %v", err)
	}
	if len(store.entries["ws-toctou"]) != 1 || store.entries["ws-toctou"][0].ID != created.ID {
		store.mu.Unlock()
		t.Fatalf("expected force=true reload to restore %s, got %+v", created.ID, store.entries["ws-toctou"])
	}
	store.mu.Unlock()

	// Concurrent atomic updates via writer store and reads via reader store keep stamps and contents consistent.
	writer, err := NewStore(dataDir)
	if err != nil {
		t.Fatalf("writer NewStore: %v", err)
	}
	var wg sync.WaitGroup
	stop := make(chan struct{})
	errCh := make(chan error, 1)

	wg.Add(1)
	go func() {
		defer wg.Done()
		defer close(stop)
		for i := 0; i < 40; i++ {
			if _, err := writer.Update("ws-toctou", created.ID, Entry{
				Content: "updated-" + strconv.Itoa(i),
			}); err != nil {
				select {
				case errCh <- err:
				default:
				}
				return
			}
		}
	}()

	for {
		select {
		case <-stop:
			wg.Wait()
			select {
			case err := <-errCh:
				t.Fatalf("concurrent writer error: %v", err)
			default:
			}
			got, ok := store.Get("ws-toctou", created.ID)
			if !ok || got.Content != "updated-39" {
				t.Fatalf("expected reader to converge to updated-39, ok=%v got=%+v", ok, got)
			}
			return
		default:
			if got, ok := store.Get("ws-toctou", created.ID); !ok || (!strings.HasPrefix(got.Content, "updated-") && got.Content != "Initial content") {
				wg.Wait()
				t.Fatalf("unexpected concurrent read result: ok=%v got=%+v", ok, got)
			}
		}
	}
}

func TestRemoveStaleFileLockChecksTokenAgeAndSameFile(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), "stale.lock")
	staleToken := "424242 1700000000000000000 0102030405060708090a0b0c0d0e0f10"

	// Missing lockfile returns false.
	if removeStaleFileLock(lockPath, staleToken, 5*time.Second) {
		t.Fatal("expected false for missing lockfile")
	}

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

	// Replacing the lockfile inode (even with the exact same token and stale mtime)
	// before the os.SameFile check must abort removal and preserve the replacement.
	replacementPath := filepath.Join(filepath.Dir(lockPath), "replacement.lock")
	if err := os.WriteFile(replacementPath, []byte(staleToken+"\n"), 0o600); err != nil {
		t.Fatalf("write replacement lock: %v", err)
	}
	if err := os.Chtimes(replacementPath, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes replacement lock: %v", err)
	}
	replacementInfo, err := os.Stat(replacementPath)
	if err != nil {
		t.Fatalf("stat replacement lock: %v", err)
	}
	removed := removeStaleFileLockWithStat(lockPath, staleToken, 5*time.Second, func(path string) (os.FileInfo, error) {
		if err := os.Rename(replacementPath, path); err != nil {
			t.Fatalf("swap lockfile: %v", err)
		}
		return os.Stat(path)
	})
	if removed {
		t.Fatal("must not remove lockfile when inode changed before removal (os.SameFile mismatch)")
	}
	afterInfo, err := os.Stat(lockPath)
	if err != nil {
		t.Fatalf("replacement lockfile should still exist: %v", err)
	}
	if !os.SameFile(replacementInfo, afterInfo) {
		t.Fatal("expected replacement lockfile inode to remain intact")
	}

	// Stale lock with matching token, age, and same file IS removed.
	if !removeStaleFileLock(lockPath, staleToken, 5*time.Second) {
		t.Fatal("expected stale lockfile removal when token, age, and inode match")
	}
	if _, err := os.Stat(lockPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected stale lockfile removed, stat err=%v", err)
	}
}
