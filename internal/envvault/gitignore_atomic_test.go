package envvault

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func assertNoTempFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".tmp") {
			t.Errorf("unexpected temp file left behind: %s", entry.Name())
		}
	}
}

func TestEnsureGitIgnoreEntriesAtomicCreate(t *testing.T) {
	repo := t.TempDir()
	gitIgnorePath := filepath.Join(repo, ".gitignore")

	changed, err := ensureGitIgnoreEntries(repo, ".env")
	if err != nil {
		t.Fatalf("ensureGitIgnoreEntries create failed: %v", err)
	}
	if !changed {
		t.Fatalf("expected changed=true when creating .gitignore")
	}

	data, err := os.ReadFile(gitIgnorePath)
	if err != nil {
		t.Fatalf("read .gitignore: %v", err)
	}
	content := string(data)
	want := "# Zenit Ops EnvVault - protect local env files\n.env\n.env.local\n"
	if content != want {
		t.Errorf("content = %q, want %q", content, want)
	}

	info, err := os.Stat(gitIgnorePath)
	if err != nil {
		t.Fatalf("stat .gitignore: %v", err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
		t.Errorf("permissions = %04o, want 0644", info.Mode().Perm())
	}

	assertNoTempFiles(t, repo)

	// Calling again should be a no-op with identical contents and no temp files.
	changed, err = ensureGitIgnoreEntries(repo, ".env")
	if err != nil {
		t.Fatalf("ensureGitIgnoreEntries idempotent call failed: %v", err)
	}
	if changed {
		t.Errorf("expected changed=false on idempotent call")
	}
	assertNoTempFiles(t, repo)
}

func TestEnsureGitIgnoreEntriesAtomicUpdatePreservesEntries(t *testing.T) {
	tests := []struct {
		name      string
		initial   string
		targetRel string
		want      string
	}{
		{
			name:      "no trailing newline appends missing defaults and target",
			initial:   "node_modules/\ndist",
			targetRel: ".env.development.local",
			want: "node_modules/\ndist\n\n" +
				"# Zenit Ops EnvVault - protect local env files\n" +
				".env\n.env.local\n.env.development.local\n",
		},
		{
			name:      "existing trailing newline and partial entry",
			initial:   "build/\n.env\n",
			targetRel: ".env.staging.local",
			want: "build/\n.env\n\n" +
				"# Zenit Ops EnvVault - protect local env files\n" +
				".env.local\n.env.staging.local\n",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			repo := t.TempDir()
			gitIgnorePath := filepath.Join(repo, ".gitignore")
			if err := os.WriteFile(gitIgnorePath, []byte(tc.initial), 0o644); err != nil {
				t.Fatalf("seed .gitignore: %v", err)
			}

			changed, err := ensureGitIgnoreEntries(repo, tc.targetRel)
			if err != nil {
				t.Fatalf("ensureGitIgnoreEntries update failed: %v", err)
			}
			if !changed {
				t.Fatalf("expected changed=true when adding missing entries")
			}

			data, err := os.ReadFile(gitIgnorePath)
			if err != nil {
				t.Fatalf("read .gitignore: %v", err)
			}
			if string(data) != tc.want {
				t.Errorf("content = %q, want %q", string(data), tc.want)
			}

			info, err := os.Stat(gitIgnorePath)
			if err != nil {
				t.Fatalf("stat .gitignore: %v", err)
			}
			if runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
				t.Errorf("permissions = %04o, want 0644", info.Mode().Perm())
			}

			assertNoTempFiles(t, repo)
		})
	}
}
