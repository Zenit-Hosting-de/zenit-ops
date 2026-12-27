//go:build unix

package secretvault

import (
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func withZeroFileSizeLimit(t *testing.T) {
	t.Helper()
	var orig syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_FSIZE, &orig); err != nil {
		t.Skipf("getrlimit RLIMIT_FSIZE unavailable: %v", err)
	}
	// Ignore SIGXFSZ so write(2) returns EFBIG instead of terminating the test binary.
	signal.Ignore(syscall.SIGXFSZ)
	t.Cleanup(func() {
		signal.Reset(syscall.SIGXFSZ)
	})

	zero := syscall.Rlimit{Cur: 0, Max: orig.Max}
	if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &zero); err != nil {
		t.Skipf("setrlimit RLIMIT_FSIZE=0 unavailable: %v", err)
	}
	t.Cleanup(func() {
		_ = syscall.Setrlimit(syscall.RLIMIT_FSIZE, &orig)
	})
}

func TestWriteKeyWriteFailureCleansUpOnFileSizeLimit(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, KeyFileName)

	withZeroFileSizeLimit(t)

	if err := writeKeyAtomic(keyPath, make([]byte, keyByteLen)); err == nil || !strings.Contains(err.Error(), "write temp vault key") {
		t.Fatalf("writeKeyAtomic with RLIMIT_FSIZE=0 err = %v, want write temp vault key error", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir after atomic write failure: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected temp file cleanup after atomic write failure, found %v", entries)
	}

	if err := writeKeyExclusive(keyPath, []byte("encoded-key-payload\n")); err == nil || !strings.Contains(err.Error(), "write vault key") {
		t.Fatalf("writeKeyExclusive with RLIMIT_FSIZE=0 err = %v, want write vault key error", err)
	}
	entries, err = os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir after exclusive write failure: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected partial key cleanup after exclusive write failure, found %v", entries)
	}
}
