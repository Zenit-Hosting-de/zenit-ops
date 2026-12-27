package gitops

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func assertNoTmpFiles(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read dir %s: %v", dir, err)
	}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".tmp") {
			t.Fatalf("unexpected leftover temp file %q in %s", entry.Name(), dir)
		}
	}
}

func TestSaveConflictResolution_AtomicWritePermissionsAndNoTmpFiles(t *testing.T) {
	ctx := context.Background()

	cases := []struct {
		name      string
		relPath   string
		initial   string
		initPerm  os.FileMode
		newBody   string
		wantPerm  os.FileMode
		stage     bool
		createPre bool
	}{
		{
			name:      "preserves executable mode on overwrite",
			relPath:   "scripts/deploy.sh",
			initial:   "#!/bin/sh\necho old\n",
			initPerm:  0o755,
			newBody:   "#!/bin/sh\necho resolved\n",
			wantPerm:  0o755,
			stage:     true,
			createPre: true,
		},
		{
			name:      "preserves restricted mode on overwrite",
			relPath:   "conf/local.env",
			initial:   "KEY=old\n",
			initPerm:  0o600,
			newBody:   "KEY=resolved\n",
			wantPerm:  0o600,
			stage:     false,
			createPre: true,
		},
		{
			name:      "defaults new file mode to 0644",
			relPath:   "nested/new_resolved.txt",
			newBody:   "fresh content\n",
			wantPerm:  0o644,
			stage:     true,
			createPre: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := chgTestInitRepo(t, true)
			absPath := filepath.Join(repo, filepath.FromSlash(tc.relPath))

			var beforeInfo os.FileInfo
			if tc.createPre {
				if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
					t.Fatalf("mkdir parent: %v", err)
				}
				if err := os.WriteFile(absPath, []byte(tc.initial), tc.initPerm); err != nil {
					t.Fatalf("seed file: %v", err)
				}
				if err := os.Chmod(absPath, tc.initPerm); err != nil {
					t.Fatalf("chmod seed file: %v", err)
				}
				var err error
				beforeInfo, err = os.Stat(absPath)
				if err != nil {
					t.Fatalf("stat seed file: %v", err)
				}
			}

			if err := SaveConflictResolution(ctx, repo, tc.relPath, tc.newBody, tc.stage); err != nil {
				t.Fatalf("SaveConflictResolution failed: %v", err)
			}

			if got := chgTestReadFile(t, repo, tc.relPath); got != tc.newBody {
				t.Fatalf("content mismatch: got %q, want %q", got, tc.newBody)
			}

			afterInfo, err := os.Stat(absPath)
			if err != nil {
				t.Fatalf("stat written file: %v", err)
			}
			if gotPerm := afterInfo.Mode().Perm(); gotPerm != tc.wantPerm {
				t.Fatalf("permission mismatch for %s: got %o, want %o", tc.relPath, gotPerm, tc.wantPerm)
			}
			if beforeInfo != nil && os.SameFile(beforeInfo, afterInfo) {
				t.Fatalf("expected atomic rename to replace file %s with a new inode", tc.relPath)
			}

			assertNoTmpFiles(t, filepath.Dir(absPath))

			if tc.stage {
				staged := strings.TrimSpace(chgTestRunGit(t, repo, "diff", "--cached", "--name-only"))
				if !strings.Contains(staged, tc.relPath) {
					t.Fatalf("expected %q to be staged, got %q", tc.relPath, staged)
				}
			}
		})
	}
}

func TestSaveConflictResolution_RefusesDirectoryAndSymlinkWithoutTmpFiles(t *testing.T) {
	ctx := context.Background()
	repo := chgTestInitRepo(t, true)

	dirPath := filepath.Join(repo, "adir")
	if err := os.MkdirAll(dirPath, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := SaveConflictResolution(ctx, repo, "adir", "nope", false); err == nil {
		t.Fatalf("expected error when target is a directory")
	}
	assertNoTmpFiles(t, repo)

	target := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(target, []byte("original"), 0o600); err != nil {
		t.Fatalf("write target: %v", err)
	}
	linkPath := filepath.Join(repo, "link.txt")
	if err := os.Symlink(target, linkPath); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if err := SaveConflictResolution(ctx, repo, "link.txt", "evil", false); err == nil {
		t.Fatalf("expected error when target is a symlink")
	}
	assertNoTmpFiles(t, repo)
	got, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read target: %v", err)
	}
	if string(got) != "original" {
		t.Fatalf("symlink target modified: got %q", string(got))
	}
}

func TestInitRepository_AtomicWritePermissionsAndNoTmpFiles(t *testing.T) {
	ctx := context.Background()
	parent := t.TempDir()

	res, err := InitRepository(ctx, InitRepoRequest{
		ParentDir:     parent,
		FolderName:    "atomic-init",
		DefaultBranch: "main",
		CreateReadme:  true,
		GitignoreKind: "go",
	})
	if err != nil || !res.OK {
		t.Fatalf("InitRepository failed: %v (%+v)", err, res)
	}

	for _, tc := range []struct {
		name     string
		contains string
		wantPerm os.FileMode
	}{
		{name: "README.md", contains: "# atomic-init\n", wantPerm: 0o644},
		{name: ".gitignore", contains: "*.test", wantPerm: 0o644},
	} {
		full := filepath.Join(res.RepoPath, tc.name)
		data, err := os.ReadFile(full)
		if err != nil {
			t.Fatalf("read %s: %v", tc.name, err)
		}
		if !strings.Contains(string(data), tc.contains) {
			t.Fatalf("unexpected %s content: %q", tc.name, string(data))
		}
		info, err := os.Stat(full)
		if err != nil {
			t.Fatalf("stat %s: %v", tc.name, err)
		}
		if gotPerm := info.Mode().Perm(); gotPerm != tc.wantPerm {
			t.Fatalf("permission mismatch for %s: got %o, want %o", tc.name, gotPerm, tc.wantPerm)
		}
	}

	assertNoTmpFiles(t, res.RepoPath)
}
