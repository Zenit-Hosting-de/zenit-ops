package fsutil

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteFileAtomicWithDirDefaultsAndSyncModes(t *testing.T) {
	tests := []struct {
		name         string
		dirPerm      os.FileMode
		filePerm     os.FileMode
		wantDirPerm  os.FileMode
		wantFilePerm os.FileMode
		noSync       bool
	}{
		{
			name:         "sync_zero_zero",
			dirPerm:      0,
			filePerm:     0,
			wantDirPerm:  0o700,
			wantFilePerm: 0o600,
		},
		{
			name:         "nosync_zero_zero",
			dirPerm:      0,
			filePerm:     0,
			wantDirPerm:  0o700,
			wantFilePerm: 0o600,
			noSync:       true,
		},
		{
			name:         "sync_zero_0600",
			dirPerm:      0,
			filePerm:     0o600,
			wantDirPerm:  0o700,
			wantFilePerm: 0o600,
		},
		{
			name:         "nosync_zero_0600",
			dirPerm:      0,
			filePerm:     0o600,
			wantDirPerm:  0o700,
			wantFilePerm: 0o600,
			noSync:       true,
		},
		{
			name:         "sync_zero_0644",
			dirPerm:      0,
			filePerm:     0o644,
			wantDirPerm:  0o755,
			wantFilePerm: 0o644,
		},
		{
			name:         "nosync_zero_0644",
			dirPerm:      0,
			filePerm:     0o644,
			wantDirPerm:  0o755,
			wantFilePerm: 0o644,
			noSync:       true,
		},
		{
			name:         "sync_zero_0400_private_dir",
			dirPerm:      0,
			filePerm:     0o400,
			wantDirPerm:  0o700,
			wantFilePerm: 0o400,
		},
		{
			name:         "nosync_zero_0640_public_dir",
			dirPerm:      0,
			filePerm:     0o640,
			wantDirPerm:  0o755,
			wantFilePerm: 0o640,
			noSync:       true,
		},
		{
			name:         "sync_explicit_dir_zero_file",
			dirPerm:      0o750,
			filePerm:     0,
			wantDirPerm:  0o750,
			wantFilePerm: 0o600,
		},
		{
			name:         "nosync_explicit_dir_zero_file",
			dirPerm:      0o750,
			filePerm:     0,
			wantDirPerm:  0o750,
			wantFilePerm: 0o600,
			noSync:       true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			parent := filepath.Join(root, "deep", "nested")
			path := filepath.Join(parent, "payload.bin")
			want := []byte("dir-default-check")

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

			dirInfo, err := os.Stat(parent)
			if err != nil {
				t.Fatalf("Stat dir: %v", err)
			}
			if gotPerm := dirInfo.Mode().Perm(); gotPerm != tc.wantDirPerm {
				t.Fatalf("dir perm mismatch: got %04o, want %04o", gotPerm, tc.wantDirPerm)
			}

			fileInfo, err := os.Stat(path)
			if err != nil {
				t.Fatalf("Stat file: %v", err)
			}
			if gotPerm := fileInfo.Mode().Perm(); gotPerm != tc.wantFilePerm {
				t.Fatalf("file perm mismatch: got %04o, want %04o", gotPerm, tc.wantFilePerm)
			}

			assertNoTempFiles(t, parent)
		})
	}
}

func TestWriteFileAtomicWithDirAndNoSyncErrors(t *testing.T) {
	t.Run("invalid_paths", func(t *testing.T) {
		badPaths := []string{"", "   \t\n", "bad\x00file"}
		for _, p := range badPaths {
			if err := WriteFileAtomicWithDir(p, []byte("x"), 0, 0); err == nil {
				t.Errorf("WriteFileAtomicWithDir(%q): expected error, got nil", p)
			}
			if err := WriteFileAtomicWithDirNoSync(p, []byte("x"), 0, 0); err == nil {
				t.Errorf("WriteFileAtomicWithDirNoSync(%q): expected error, got nil", p)
			}
			if err := WriteFileAtomicNoSync(p, []byte("x"), 0); err == nil {
				t.Errorf("WriteFileAtomicNoSync(%q): expected error, got nil", p)
			}
		}
	})

	t.Run("mkdir_fails_when_parent_is_file", func(t *testing.T) {
		dir := t.TempDir()
		blocker := filepath.Join(dir, "blocker")
		if err := os.WriteFile(blocker, []byte("not a dir"), 0o600); err != nil {
			t.Fatalf("WriteFile: %v", err)
		}

		target := filepath.Join(blocker, "child", "file.txt")
		if err := WriteFileAtomicWithDir(target, []byte("data"), 0, 0); err == nil {
			t.Fatal("expected MkdirAll error when parent is a file, got nil")
		}
		if err := WriteFileAtomicWithDirNoSync(target, []byte("data"), 0, 0o644); err == nil {
			t.Fatal("expected MkdirAll error for NoSync when parent is a file, got nil")
		}
	})

	t.Run("create_temp_fails_when_parent_missing", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "does-not-exist", "file.txt")
		if err := WriteFileAtomic(target, []byte("data"), 0o600); err == nil {
			t.Fatal("expected error writing into missing directory, got nil")
		}
		if err := WriteFileAtomicNoSync(target, []byte("data"), 0); err == nil {
			t.Fatal("expected error writing (NoSync) into missing directory, got nil")
		}
	})

	t.Run("nosync_default_zero_perm", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "default.bin")
		want := []byte("nosync-default")
		if err := WriteFileAtomicNoSync(path, want, 0); err != nil {
			t.Fatalf("WriteFileAtomicNoSync: %v", err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("Stat: %v", err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("perm mismatch: got %04o, want 0600", got)
		}
		assertNoTempFiles(t, dir)
	})
}

func TestSafeJoinUnderEdgeCases(t *testing.T) {
	parent := t.TempDir()
	base := filepath.Join(parent, "root")
	absBase, err := filepath.Abs(base)
	if err != nil {
		t.Fatalf("filepath.Abs: %v", err)
	}
	absBase = filepath.Clean(absBase)

	tests := []struct {
		name    string
		baseDir string
		relPath string
		want    string
		wantErr bool
	}{
		{name: "empty_base", baseDir: "", relPath: "a.txt", wantErr: true},
		{name: "whitespace_base", baseDir: "   \t ", relPath: "a.txt", wantErr: true},
		{name: "empty_rel", baseDir: base, relPath: "", wantErr: true},
		{name: "whitespace_rel", baseDir: base, relPath: "  \n ", wantErr: true},
		{name: "nul_in_base", baseDir: base + "\x00bad", relPath: "a.txt", wantErr: true},
		{name: "nul_in_rel", baseDir: base, relPath: "a\x00.txt", wantErr: true},
		{name: "dot_resolves_to_base", baseDir: base, relPath: ".", wantErr: true},
		{name: "dot_slash_resolves_to_base", baseDir: base, relPath: "./", wantErr: true},
		{name: "parent_escape", baseDir: base, relPath: "..", wantErr: true},
		{name: "deep_parent_escape", baseDir: base, relPath: filepath.Join("sub", "..", "..", "escape.txt"), wantErr: true},
		{name: "sibling_prefix_collision", baseDir: base, relPath: filepath.Join("..", "root-other", "secret.txt"), wantErr: true},
		{name: "valid_cleanable_nested", baseDir: base, relPath: filepath.Join("a", "..", "b", "c.txt"), want: filepath.Join(absBase, "b", "c.txt")},
		{name: "base_with_trailing_sep", baseDir: base + string(filepath.Separator), relPath: "file.txt", want: filepath.Join(absBase, "file.txt")},
		{name: "leading_sep_joined_under_base", baseDir: base, relPath: string(filepath.Separator) + filepath.Join("etc", "passwd"), want: filepath.Join(absBase, "etc", "passwd")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := SafeJoinUnder(tc.baseDir, tc.relPath)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("SafeJoinUnder(%q, %q) = %q, expected error", tc.baseDir, tc.relPath, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("SafeJoinUnder(%q, %q) unexpected error: %v", tc.baseDir, tc.relPath, err)
			}
			if got != tc.want {
				t.Fatalf("SafeJoinUnder(%q, %q) = %q, want %q", tc.baseDir, tc.relPath, got, tc.want)
			}
		})
	}
}

func TestReadFileInRootEdgeCases(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()

	payload := []byte("0123456789")
	if err := os.WriteFile(filepath.Join(root, "ten.txt"), payload, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "empty.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	subDir := filepath.Join(root, "sub")
	if err := os.Mkdir(subDir, 0o700); err != nil {
		t.Fatal(err)
	}
	nestedContent := []byte("nested-ok")
	if err := os.WriteFile(filepath.Join(subDir, "item.txt"), nestedContent, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "dir-escape")); err != nil {
		t.Fatal(err)
	}

	t.Run("invalid_arguments", func(t *testing.T) {
		cases := []struct {
			name    string
			rootDir string
			relPath string
		}{
			{name: "empty_root", rootDir: "", relPath: "ten.txt"},
			{name: "whitespace_root", rootDir: "  \t ", relPath: "ten.txt"},
			{name: "empty_rel", rootDir: root, relPath: ""},
			{name: "whitespace_rel", rootDir: root, relPath: " \n "},
			{name: "nul_root", rootDir: root + "\x00", relPath: "ten.txt"},
			{name: "nul_rel", rootDir: root, relPath: "ten\x00.txt"},
		}
		for _, tc := range cases {
			if _, err := ReadFileInRoot(tc.rootDir, tc.relPath, 100); err == nil {
				t.Errorf("%s: expected error, got nil", tc.name)
			}
		}
	})

	t.Run("exact_size_boundary", func(t *testing.T) {
		got, err := ReadFileInRoot(root, "ten.txt", int64(len(payload)))
		if err != nil {
			t.Fatalf("exact maxBytes failed: %v", err)
		}
		if !bytes.Equal(got, payload) {
			t.Fatalf("got %q, want %q", got, payload)
		}

		if _, err := ReadFileInRoot(root, "ten.txt", int64(len(payload))-1); err == nil {
			t.Fatal("expected error when file exceeds maxBytes by 1 byte")
		}
	})

	t.Run("empty_file", func(t *testing.T) {
		for _, limit := range []int64{0, 1, -1} {
			got, err := ReadFileInRoot(root, "empty.txt", limit)
			if err != nil {
				t.Fatalf("limit=%d: unexpected error: %v", limit, err)
			}
			if len(got) != 0 {
				t.Fatalf("limit=%d: got %q, want empty", limit, got)
			}
		}
	})

	t.Run("unlimited_read", func(t *testing.T) {
		for _, limit := range []int64{0, -1} {
			got, err := ReadFileInRoot(root, "ten.txt", limit)
			if err != nil {
				t.Fatalf("limit=%d: unexpected error: %v", limit, err)
			}
			if !bytes.Equal(got, payload) {
				t.Fatalf("limit=%d: got %q, want %q", limit, got, payload)
			}
		}
	})

	t.Run("nested_file", func(t *testing.T) {
		got, err := ReadFileInRoot(root, filepath.Join("sub", "item.txt"), 64)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !bytes.Equal(got, nestedContent) {
			t.Fatalf("got %q, want %q", got, nestedContent)
		}
	})

	t.Run("missing_file_and_root", func(t *testing.T) {
		if _, err := ReadFileInRoot(root, "missing.txt", 10); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("expected ErrNotExist for missing file, got %v", err)
		}
		if _, err := ReadFileInRoot(filepath.Join(root, "no-such-root"), "ten.txt", 10); err == nil {
			t.Fatal("expected error for missing root directory, got nil")
		}
	})

	t.Run("directory_returns_error", func(t *testing.T) {
		if _, err := ReadFileInRoot(root, "sub", 10); err == nil {
			t.Fatal("expected error reading directory with maxBytes > 0, got nil")
		}
		if _, err := ReadFileInRoot(root, "sub", 0); err == nil {
			t.Fatal("expected error reading directory with maxBytes == 0, got nil")
		}
	})

	t.Run("symlink_dir_escape_rejected", func(t *testing.T) {
		if _, err := ReadFileInRoot(root, filepath.Join("dir-escape", "any.txt"), 100); err == nil {
			t.Fatal("expected error for symlink directory escape, got nil")
		}
	})
}

func TestSanitizeFileIDEdgeCases(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: "default"},
		{name: "whitespace_only", in: " \t\r\n ", want: "default"},
		{name: "only_unicode", in: "äöü日本🚀Привет", want: "default"},
		{name: "mixed_unicode_and_ascii", in: "äöü-user_1日本🚀Z9", want: "-user_1Z9"},
		{name: "control_chars_stripped", in: "a\x00b\x07c\x08d\te\nf\rg\x1bh\x7fi", want: "abcdefghi"},
		{name: "only_control_chars", in: "\x00\x01\x02\x1b\x7f", want: "default"},
		{name: "only_punctuation", in: "!@#$%^&*()+={}[]|\\:;\"'<>,.?/~`", want: "default"},
		{name: "all_allowed_classes", in: "  AZaz09_-  ", want: "AZaz09_-"},
		{name: "exact_128_with_outer_space", in: "   " + strings.Repeat("x", 128) + "   ", want: strings.Repeat("x", 128)},
		{name: "truncates_129_to_128", in: strings.Repeat("A", 127) + "BC", want: strings.Repeat("A", 127) + "B"},
		{name: "stripped_unicode_does_not_consume_limit", in: strings.Repeat("é", 100) + strings.Repeat("b", 130), want: strings.Repeat("b", 128)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := SanitizeFileID(tc.in); got != tc.want {
				t.Errorf("SanitizeFileID(%q) = %q (len %d), want %q (len %d)", tc.in, got, len(got), tc.want, len(tc.want))
			}
		})
	}
}
