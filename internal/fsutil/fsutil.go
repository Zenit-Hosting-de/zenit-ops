// Package fsutil provides small, dependency-free filesystem and shell helpers.
package fsutil

import (
	"errors"
	"fmt"
	"io"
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

func validateAtomicPath(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("fsutil: path must not be empty")
	}
	if strings.ContainsRune(path, 0) {
		return "", errors.New("fsutil: path must not contain NUL bytes")
	}
	return filepath.Clean(path), nil
}

func writeFileAtomicWithDir(path string, data []byte, dirPerm, filePerm os.FileMode, sync bool) error {
	cleanPath, err := validateAtomicPath(path)
	if err != nil {
		return err
	}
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
	if err := os.MkdirAll(filepath.Dir(cleanPath), dirPerm); err != nil {
		return err
	}
	return writeFileAtomic(cleanPath, data, filePerm, sync)
}

func writeFileAtomic(path string, data []byte, perm os.FileMode, sync bool) error {
	cleanPath, err := validateAtomicPath(path)
	if err != nil {
		return err
	}
	if perm == 0 {
		perm = 0o600
	}

	dir := filepath.Dir(cleanPath)
	pattern := "." + filepath.Base(cleanPath) + ".*.tmp"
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

	if err := os.Rename(tmpPath, cleanPath); err != nil {
		return err
	}
	committed = true

	return nil
}

// SanitizeFileID restricts an identifier to ASCII [A-Za-z0-9_-] characters
// (max 128 bytes), falling back to "default" if the result is empty.
func SanitizeFileID(id string) string {
	trimmed := strings.TrimSpace(id)
	var b strings.Builder
	b.Grow(min(len(trimmed), 128))
	for i := 0; i < len(trimmed) && b.Len() < 128; i++ {
		c := trimmed[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteByte(c)
		}
	}
	if b.Len() == 0 {
		return "default"
	}
	return b.String()
}

// SafeJoinUnder joins relPath beneath baseDir and verifies the cleaned path
// remains strictly inside baseDir.
func SafeJoinUnder(baseDir, relPath string) (string, error) {
	if strings.TrimSpace(baseDir) == "" || strings.TrimSpace(relPath) == "" {
		return "", errors.New("fsutil: baseDir and relPath must not be empty")
	}
	if strings.ContainsRune(baseDir, 0) || strings.ContainsRune(relPath, 0) {
		return "", errors.New("fsutil: path must not contain NUL bytes")
	}
	absBase, err := filepath.Abs(baseDir)
	if err != nil {
		return "", err
	}
	absBase = filepath.Clean(absBase)
	cleanTarget := filepath.Clean(filepath.Join(absBase, relPath))
	prefix := absBase + string(filepath.Separator)
	if !strings.HasPrefix(cleanTarget, prefix) {
		return "", fmt.Errorf("fsutil: path %q escapes base directory", relPath)
	}
	return cleanTarget, nil
}

// ReadFileInRoot reads relPath inside rootDir using Go 1.24 os.OpenInRoot so
// traversal and symlink escapes are enforced by the OS root handle. When
// maxBytes > 0, reading beyond maxBytes returns an error.
func ReadFileInRoot(rootDir, relPath string, maxBytes int64) ([]byte, error) {
	if strings.TrimSpace(rootDir) == "" || strings.TrimSpace(relPath) == "" {
		return nil, errors.New("fsutil: rootDir and relPath must not be empty")
	}
	if strings.ContainsRune(rootDir, 0) || strings.ContainsRune(relPath, 0) {
		return nil, errors.New("fsutil: path must not contain NUL bytes")
	}
	f, err := os.OpenInRoot(rootDir, relPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	if maxBytes > 0 {
		data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
		if err != nil {
			return nil, err
		}
		if int64(len(data)) > maxBytes {
			return nil, fmt.Errorf("fsutil: file %q exceeds max size of %d bytes", relPath, maxBytes)
		}
		return data, nil
	}
	return io.ReadAll(f)
}

// ShellQuote wraps s in POSIX single quotes, escaping embedded single quotes.
func ShellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'"
}
