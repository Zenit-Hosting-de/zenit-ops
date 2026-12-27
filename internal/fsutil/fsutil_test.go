package fsutil

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir(%q): %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("unexpected leftover temp file %q in %q", entry.Name(), dir)
		}
	}
}

func TestWriteFileAtomicRoundTripAndPerms(t *testing.T) {
	tests := []struct {
		name     string
		perm     os.FileMode
		wantPerm os.FileMode
		data     []byte
	}{
		{name: "default_zero_perm", perm: 0, wantPerm: 0o600, data: []byte("secret default")},
		{name: "private_0600", perm: 0o600, wantPerm: 0o600, data: []byte("secret 0600")},
		{name: "private_0400", perm: 0o400, wantPerm: 0o400, data: []byte("readonly 0400")},
		{name: "public_0644", perm: 0o644, wantPerm: 0o644, data: []byte("public 0644")},
		{name: "exec_0755", perm: 0o755, wantPerm: 0o755, data: []byte("#!/bin/sh\necho ok\n")},
		{name: "empty_content", perm: 0o600, wantPerm: 0o600, data: []byte{}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "target.txt")

			if err := WriteFileAtomic(path, tc.data, tc.perm); err != nil {
				t.Fatalf("WriteFileAtomic: %v", err)
			}

			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("ReadFile: %v", err)
			}
			if !bytes.Equal(got, tc.data) {
				t.Fatalf("content mismatch: got %q, want %q", got, tc.data)
			}

			info, err := os.Stat(path)
			if err != nil {
				t.Fatalf("Stat: %v", err)
			}
			if gotPerm := info.Mode().Perm(); gotPerm != tc.wantPerm {
				t.Fatalf("perm mismatch: got %04o, want %04o", gotPerm, tc.wantPerm)
			}

			assertNoTempFiles(t, dir)
		})
	}
}

func TestWriteFileAtomicHardensExistingFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")

	if err := os.WriteFile(path, []byte("old-longer-content-with-loose-perms"), 0o644); err != nil {
		t.Fatalf("os.WriteFile: %v", err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatalf("os.Chmod: %v", err)
	}

	want := []byte("new-secret")
	if err := WriteFileAtomic(path, want, 0o600); err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("content mismatch: got %q, want %q", got, want)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if gotPerm := info.Mode().Perm(); gotPerm != 0o600 {
		t.Fatalf("perm mismatch: got %04o, want 0600", gotPerm)
	}

	assertNoTempFiles(t, dir)
}

func TestWriteFileAtomicNoSync(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "telemetry.json")
	want := []byte(`{"ok":true}`)

	if err := WriteFileAtomicNoSync(path, want, 0o644); err != nil {
		t.Fatalf("WriteFileAtomicNoSync: %v", err)
	}

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("content mismatch: got %q, want %q", got, want)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if gotPerm := info.Mode().Perm(); gotPerm != 0o644 {
		t.Fatalf("perm mismatch: got %04o, want 0644", gotPerm)
	}

	assertNoTempFiles(t, dir)
}

func TestWriteFileAtomicWithDir(t *testing.T) {
	tests := []struct {
		name         string
		dirPerm      os.FileMode
		filePerm     os.FileMode
		wantDirPerm  os.FileMode
		wantFilePerm os.FileMode
		noSync       bool
	}{
		{
			name:         "default_private_dir_and_file",
			dirPerm:      0,
			filePerm:     0,
			wantDirPerm:  0o700,
			wantFilePerm: 0o600,
		},
		{
			name:         "default_private_dir_for_0600",
			dirPerm:      0,
			filePerm:     0o600,
			wantDirPerm:  0o700,
			wantFilePerm: 0o600,
		},
		{
			name:         "default_public_dir_for_0644",
			dirPerm:      0,
			filePerm:     0o644,
			wantDirPerm:  0o755,
			wantFilePerm: 0o644,
		},
		{
			name:         "explicit_dir_perm_nosync",
			dirPerm:      0o750,
			filePerm:     0o640,
			wantDirPerm:  0o750,
			wantFilePerm: 0o640,
			noSync:       true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			parent := filepath.Join(root, "a", "b")
			path := filepath.Join(parent, "file.dat")
			want := []byte("nested-payload")

			var err error
			if tc.noSync {
				err = WriteFileAtomicWithDirNoSync(path, want, tc.dirPerm, tc.filePerm)
			} else {
				err = WriteFileAtomicWithDir(path, want, tc.dirPerm, tc.filePerm)
			}
			if err != nil {
				t.Fatalf("write failed: %v", err)
			}

			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("ReadFile: %v", err)
			}
			if !bytes.Equal(got, want) {
				t.Fatalf("content mismatch: got %q, want %q", got, want)
			}

			fileInfo, err := os.Stat(path)
			if err != nil {
				t.Fatalf("Stat file: %v", err)
			}
			if gotPerm := fileInfo.Mode().Perm(); gotPerm != tc.wantFilePerm {
				t.Fatalf("file perm mismatch: got %04o, want %04o", gotPerm, tc.wantFilePerm)
			}

			dirInfo, err := os.Stat(parent)
			if err != nil {
				t.Fatalf("Stat dir: %v", err)
			}
			if gotDirPerm := dirInfo.Mode().Perm(); gotDirPerm != tc.wantDirPerm {
				t.Fatalf("dir perm mismatch: got %04o, want %04o", gotDirPerm, tc.wantDirPerm)
			}

			assertNoTempFiles(t, parent)
		})
	}
}

func TestWriteFileAtomicFailureCleansUpTempFile(t *testing.T) {
	dir := t.TempDir()
	// Target path is an existing directory, so os.Rename fails.
	targetDir := filepath.Join(dir, "is-a-dir")
	if err := os.Mkdir(targetDir, 0o755); err != nil {
		t.Fatalf("Mkdir: %v", err)
	}

	if err := WriteFileAtomic(targetDir, []byte("cannot overwrite dir"), 0o600); err == nil {
		t.Fatal("expected error overwriting directory, got nil")
	}

	assertNoTempFiles(t, dir)
}

func TestWriteFileAtomicConcurrentWriters(t *testing.T) {
	const (
		writers    = 16
		iterations = 20
	)
	dir := t.TempDir()
	path := filepath.Join(dir, "shared.txt")

	valid := make(map[string]struct{}, writers*iterations)
	payloads := make([][]byte, writers)
	for w := range writers {
		// Distinct lengths and markers detect truncation or torn writes.
		body := strings.Repeat(fmt.Sprintf("writer-%02d-", w), 64+w*8)
		s := fmt.Sprintf("BEGIN:%02d:%s:END:%02d", w, body, w)
		valid[s] = struct{}{}
		payloads[w] = []byte(s)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, writers*iterations)
	start := make(chan struct{})

	for w := range writers {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			<-start
			for i := range iterations {
				var err error
				if i%2 == 0 {
					err = WriteFileAtomic(path, payloads[id], 0o600)
				} else {
					err = WriteFileAtomicNoSync(path, payloads[id], 0o600)
				}
				if err != nil {
					errCh <- fmt.Errorf("writer %d iter %d: %w", id, i, err)
					return
				}
				got, err := os.ReadFile(path)
				if err != nil {
					errCh <- fmt.Errorf("writer %d iter %d read: %w", id, i, err)
					return
				}
				if _, ok := valid[string(got)]; !ok {
					errCh <- fmt.Errorf("writer %d iter %d observed invalid/corrupted content (len=%d)", id, i, len(got))
					return
				}
			}
		}(w)
	}

	close(start)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Error(err)
	}

	final, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("final ReadFile: %v", err)
	}
	if _, ok := valid[string(final)]; !ok {
		t.Fatalf("final content invalid/corrupted (len=%d)", len(final))
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if gotPerm := info.Mode().Perm(); gotPerm != 0o600 {
		t.Fatalf("final perm mismatch: got %04o, want 0600", gotPerm)
	}

	assertNoTempFiles(t, dir)
}

func TestShellQuote(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{in: "", want: "''"},
		{in: "simple", want: "'simple'"},
		{in: "O'Connor", want: "'O'\\''Connor'"},
		{in: "$HOME", want: "'$HOME'"},
		{in: "`id`", want: "'`id`'"},
		{in: "a\nb", want: "'a\nb'"},
		{in: "with spaces & ; |", want: "'with spaces & ; |'"},
		{in: "'", want: "''\\'''"},
		{in: "''", want: "''\\'''\\'''"},
	}

	for _, tc := range tests {
		if got := ShellQuote(tc.in); got != tc.want {
			t.Errorf("ShellQuote(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestWriteFileAtomicRejectsInvalidPaths(t *testing.T) {
	if err := WriteFileAtomic("", []byte("x"), 0o600); err == nil {
		t.Error("expected error for empty path")
	}
	if err := WriteFileAtomic("bad\x00path", []byte("x"), 0o600); err == nil {
		t.Error("expected error for NUL byte path")
	}
}

func TestSanitizeFileID(t *testing.T) {
	if got := SanitizeFileID("../../etc/passwd"); got != "etcpasswd" {
		t.Errorf("got %q, want etcpasswd", got)
	}
	if got := SanitizeFileID("ws_123-abc"); got != "ws_123-abc" {
		t.Errorf("got %q, want ws_123-abc", got)
	}
	if got := SanitizeFileID("../../../..."); got != "default" {
		t.Errorf("got %q, want default", got)
	}
	if got := SanitizeFileID(strings.Repeat("a", 200)); len(got) != 128 {
		t.Errorf("expected max len 128, got %d", len(got))
	}
}

func TestSafeJoinUnder(t *testing.T) {
	base := t.TempDir()
	got, err := SafeJoinUnder(base, filepath.Join("sub", "file.json"))
	if err != nil {
		t.Fatalf("SafeJoinUnder valid path: %v", err)
	}
	if !strings.HasPrefix(got, filepath.Clean(base)+string(filepath.Separator)) {
		t.Fatalf("expected path inside base, got %q", got)
	}
	if _, err := SafeJoinUnder(base, filepath.Join("..", "outside.json")); err == nil {
		t.Error("expected traversal path to be rejected")
	}
	if _, err := SafeJoinUnder(base, "bad\x00file"); err == nil {
		t.Error("expected NUL path to be rejected")
	}
}

func TestReadFileInRoot(t *testing.T) {
	root := t.TempDir()
	outsideDir := t.TempDir()

	insideFile := filepath.Join(root, "data.txt")
	if err := os.WriteFile(insideFile, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	outsideFile := filepath.Join(outsideDir, "secret.txt")
	if err := os.WriteFile(outsideFile, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideFile, filepath.Join(root, "escape.txt")); err != nil {
		t.Fatal(err)
	}

	got, err := ReadFileInRoot(root, "data.txt", 10)
	if err != nil || string(got) != "hello" {
		t.Fatalf("ReadFileInRoot(data.txt): got (%q, %v), want (hello, nil)", got, err)
	}
	if _, err := ReadFileInRoot(root, "data.txt", 3); err == nil {
		t.Error("expected maxBytes error for data.txt with limit 3")
	}
	if _, err := ReadFileInRoot(root, "escape.txt", 100); err == nil {
		t.Error("expected symlink escape to be rejected by ReadFileInRoot")
	}
	if _, err := ReadFileInRoot(root, filepath.Join("..", filepath.Base(outsideDir), "secret.txt"), 100); err == nil {
		t.Error("expected parent traversal to be rejected by ReadFileInRoot")
	}
}
