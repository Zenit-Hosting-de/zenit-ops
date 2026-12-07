// Package wsfile holds the helpers shared by the per-workspace JSON stores
// (<dir>/<workspaceID>.json): change detection, a cross-process lockfile and
// workspace-ID validation.
package wsfile

import (
	"errors"
	"fmt"
	"hash/maphash"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	defaultLockTimeout  = 10 * time.Second
	defaultLockStaleAge = 15 * time.Second
)

// hashSeed is per process; stamps are never persisted or shared.
var hashSeed = maphash.MakeSeed()

// Stamp records a file's existence, mtime, size and content hash so a cache can detect writes by
// other processes, including same-size rewrites within one mtime tick.
// The zero value means "file does not exist".
type Stamp struct {
	exists  bool
	modTime time.Time
	size    int64
	sum     uint64
	hashed  bool
}

// StampOf returns the stamp of an existing file without a content hash. Such a stamp never equals
// another existing-file stamp, so a cache keyed on it reloads on every check; prefer StampContent.
func StampOf(info os.FileInfo) Stamp {
	return Stamp{exists: true, modTime: info.ModTime(), size: info.Size()}
}

// StampContent returns the stamp of an existing file whose content (as read and parsed) is raw.
func StampContent(info os.FileInfo, raw []byte) Stamp {
	st := StampOf(info)
	st.sum = maphash.Bytes(hashSeed, raw)
	st.hashed = true
	return st
}

// Stat returns the content stamp of path, or the zero Stamp when it cannot be stat'ed or read.
func Stat(path string) Stamp {
	info, err := os.Stat(path)
	if err != nil {
		return Stamp{}
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return Stamp{}
	}
	return StampContent(info, raw)
}

// Equal reports whether both stamps describe the same file state.
func (a Stamp) Equal(b Stamp) bool {
	if a.exists != b.exists {
		return false
	}
	if !a.exists {
		return true
	}
	return a.hashed && b.hashed && a.sum == b.sum && a.size == b.size && a.modTime.Equal(b.modTime)
}

// AcquireLock creates an atomic cross-process advisory lockfile using O_CREATE|O_EXCL,
// retrying with short backoff up to timeout and recovering stale lockfiles older than staleAfter.
// Non-positive durations fall back to 10s / 15s.
func AcquireLock(lockPath string, timeout, staleAfter time.Duration) (func(), error) {
	if timeout <= 0 {
		timeout = defaultLockTimeout
	}
	if staleAfter <= 0 {
		staleAfter = defaultLockStaleAge
	}
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o700); err != nil {
		return nil, fmt.Errorf("ensure lock dir: %w", err)
	}

	deadline := time.Now().Add(timeout)
	backoff := 2 * time.Millisecond
	for {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "%d %d\n", os.Getpid(), time.Now().UTC().UnixNano())
			_ = f.Close()
			return func() {
				_ = os.Remove(lockPath)
			}, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("acquire lock %s: %w", filepath.Base(lockPath), err)
		}

		// Recover stale locks left behind by crashed processes.
		if info, statErr := os.Stat(lockPath); statErr == nil && time.Since(info.ModTime()) > staleAfter {
			_ = os.Remove(lockPath)
			continue
		}

		if time.Now().After(deadline) {
			return nil, fmt.Errorf("timeout acquiring lock %s after %s", filepath.Base(lockPath), timeout)
		}
		time.Sleep(backoff)
		if backoff < 20*time.Millisecond {
			backoff *= 2
		}
	}
}

// CleanID trims a workspace ID and reports whether it is safe to use as a single file name
// component (no separators, not "." or "..", no volume name).
func CleanID(raw string) (string, bool) {
	id := strings.TrimSpace(raw)
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, `/\`) || filepath.Base(id) != id {
		return "", false
	}
	return id, true
}
