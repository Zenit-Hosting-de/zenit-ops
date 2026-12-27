// Package fsutil provides small, dependency-free filesystem and shell helpers.
package fsutil

import (
	"os"
	"path/filepath"
	"strings"
)

// WriteFileAtomic writes data to path atomically via a temporary file in the
// same directory followed by Sync, Close, and Rename. If perm is 0, it defaults
// to 0o600. For private permissions (perm&0o077 == 0), permissions are applied
// before writing data so secrets are never written with permissive defaults.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	return writeFileAtomic(path, data, perm, true)
}

// WriteFileAtomicNoSync writes data to path atomically via a temporary file in
// the same directory and Rename without calling Sync, intended for
// high-frequency caches or telemetry. If perm is 0, it defaults to 0o600.
func WriteFileAtomicNoSync(path string, data []byte, perm os.FileMode) error {
	return writeFileAtomic(path, data, perm, false)
}

// WriteFileAtomicWithDir ensures the parent directory of path exists before
// calling WriteFileAtomic. If filePerm is 0, it defaults to 0o600. If dirPerm
// is 0, it defaults to 0o700 when filePerm&0o077 == 0, and 0o755 otherwise.
func WriteFileAtomicWithDir(path string, data []byte, dirPerm, filePerm os.FileMode) error {
	return writeFileAtomicWithDir(path, data, dirPerm, filePerm, true)
}

// WriteFileAtomicWithDirNoSync ensures the parent directory of path exists
// before calling WriteFileAtomicNoSync. If filePerm is 0, it defaults to
// 0o600. If dirPerm is 0, it defaults to 0o700 when filePerm&0o077 == 0, and
// 0o755 otherwise.
func WriteFileAtomicWithDirNoSync(path string, data []byte, dirPerm, filePerm os.FileMode) error {
	return writeFileAtomicWithDir(path, data, dirPerm, filePerm, false)
}

func writeFileAtomicWithDir(path string, data []byte, dirPerm, filePerm os.FileMode, sync bool) error {
	if filePerm == 0 {
		filePerm = 0o600
	}
	if dirPerm == 0 {
		if filePerm&0o077 == 0 {
			dirPerm = 0o700
		} else {
			dirPerm = 0o755
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), dirPerm); err != nil {
		return err
	}
	return writeFileAtomic(path, data, filePerm, sync)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode, sync bool) error {
	if perm == 0 {
		perm = 0o600
	}

	dir := filepath.Dir(path)
	pattern := "." + filepath.Base(path) + ".*.tmp"
	tmp, err := os.CreateTemp(dir, pattern)
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()

	closed := false
	committed := false
	defer func() {
		if !closed {
			_ = tmp.Close()
		}
		if !committed {
			_ = os.Remove(tmpPath)
		}
	}()

	isPrivate := perm&0o077 == 0
	if isPrivate {
		if err := tmp.Chmod(perm); err != nil {
			return err
		}
	}

	if _, err := tmp.Write(data); err != nil {
		return err
	}

	if !isPrivate {
		if err := tmp.Chmod(perm); err != nil {
			return err
		}
	}

	if sync {
		if err := tmp.Sync(); err != nil {
			return err
		}
	}

	closed = true
	if err := tmp.Close(); err != nil {
		return err
	}

	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	committed = true

	if perm == 0o600 {
		if err := os.Chmod(path, perm); err != nil {
			return err
		}
	}

	return nil
}

// ShellQuote wraps s in POSIX single quotes, escaping embedded single quotes.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}
