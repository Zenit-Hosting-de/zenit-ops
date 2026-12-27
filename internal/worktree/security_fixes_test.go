package worktree

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestCreateAndListRelativeDataDir(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	cwd := t.TempDir()
	t.Chdir(cwd)

	relDataDir := "rel-data"
	wt, err := Create(ctx, relDataDir, "ws-rel", repo, CreateRequest{Name: "rel-wt"})
	if err != nil {
		t.Fatalf("Create with relative dataDir failed: %v", err)
	}

	expectedBase := canonicalPath(filepath.Join(cwd, relDataDir, "worktrees", "ws-rel"))
	expectedWT := filepath.Join(expectedBase, "rel-wt")
	if canonicalPath(wt.Path) != expectedWT {
		t.Fatalf("expected worktree at %q, got %q", expectedWT, wt.Path)
	}
	if !wt.IsManaged {
		t.Errorf("expected IsManaged=true for worktree created with relative dataDir")
	}
	if _, err := os.Stat(expectedWT); err != nil {
		t.Fatalf("expected worktree directory to exist at %q: %v", expectedWT, err)
	}
	if _, err := os.Stat(filepath.Join(repo, relDataDir)); !os.IsNotExist(err) {
		t.Errorf("expected relative dataDir not to be created inside repoRoot, stat err=%v", err)
	}

	listed, err := List(ctx, relDataDir, "ws-rel", repo)
	if err != nil {
		t.Fatalf("List with relative dataDir failed: %v", err)
	}
	if listed.Managed != 1 {
		t.Errorf("expected Managed=1 from List with relative dataDir, got %d", listed.Managed)
	}
}

func TestResolveDataDirRejectsProtectedTargets(t *testing.T) {
	base := t.TempDir()
	sshDir := filepath.Join(base, ".ssh")
	if err := os.MkdirAll(sshDir, 0o700); err != nil {
		t.Fatalf("mkdir .ssh: %v", err)
	}
	linkToSSH := filepath.Join(base, "safe-link")
	if err := os.Symlink(sshDir, linkToSSH); err != nil {
		t.Fatalf("symlink to .ssh: %v", err)
	}
	if _, err := resolveDataDir(linkToSSH); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for symlink to .ssh, got %v", err)
	}

	t.Chdir(sshDir)
	if _, err := resolveDataDir(".zenit-ops"); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("expected ErrProtectedPath for relative .zenit-ops inside .ssh, got %v", err)
	}
}

func TestCreateManagedBasePermissions0700(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX directory permission bits are not enforced on Windows")
	}
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := filepath.Join(t.TempDir(), "zenit-data")

	wt, err := Create(ctx, dataDir, "ws-perm", repo, CreateRequest{Name: "perm-wt"})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if _, err := os.Stat(wt.Path); err != nil {
		t.Fatalf("stat worktree: %v", err)
	}

	managedBase := filepath.Join(dataDir, "worktrees", "ws-perm")
	info, err := os.Stat(managedBase)
	if err != nil {
		t.Fatalf("stat managedBase: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("expected managedBase perm 0700, got %04o", perm)
	}
}

func TestRemoveUsesCanonicalPath(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)
	dataDir := t.TempDir()

	// 1. Remove using a relative path from a working directory different than repoRoot.
	wtRel, err := Create(ctx, dataDir, "ws-rm", repo, CreateRequest{Name: "rm-rel"})
	if err != nil {
		t.Fatalf("Create rm-rel failed: %v", err)
	}
	parentDir := filepath.Dir(wtRel.Path)
	t.Chdir(parentDir)

	if err := Remove(ctx, repo, filepath.Base(wtRel.Path), false); err != nil {
		t.Fatalf("Remove with relative wtPath failed: %v", err)
	}
	if _, err := os.Stat(wtRel.Path); !os.IsNotExist(err) {
		t.Errorf("expected worktree %q to be removed, stat err=%v", wtRel.Path, err)
	}

	// 2. Remove using a symlink pointing to the linked worktree.
	wtLinkTarget, err := Create(ctx, dataDir, "ws-rm", repo, CreateRequest{Name: "rm-link"})
	if err != nil {
		t.Fatalf("Create rm-link failed: %v", err)
	}
	symlinkPath := filepath.Join(t.TempDir(), "wt-symlink")
	if err := os.Symlink(wtLinkTarget.Path, symlinkPath); err != nil {
		t.Fatalf("symlink worktree: %v", err)
	}

	if err := Remove(ctx, repo, symlinkPath, false); err != nil {
		t.Fatalf("Remove via symlink failed: %v", err)
	}
	if _, err := os.Stat(wtLinkTarget.Path); !os.IsNotExist(err) {
		t.Errorf("expected target worktree %q to be removed, stat err=%v", wtLinkTarget.Path, err)
	}
}

func TestCleanupSquashMsgGuards(t *testing.T) {
	ctx := context.Background()
	repo := initTestRepo(t)

	// 1. Symlinked SQUASH_MSG pointing outside .git must not be removed or touch its target.
	outside := t.TempDir()
	canary := filepath.Join(outside, "canary.txt")
	if err := os.WriteFile(canary, []byte("keep-me"), 0o600); err != nil {
		t.Fatalf("write canary: %v", err)
	}
	squashMsg := filepath.Join(repo, ".git", "SQUASH_MSG")
	if err := os.Symlink(canary, squashMsg); err != nil {
		t.Fatalf("symlink SQUASH_MSG: %v", err)
	}
	cleanupSquashMsg(ctx, repo)
	if _, err := os.Lstat(squashMsg); err != nil {
		t.Errorf("expected symlinked SQUASH_MSG to be left untouched, lstat err=%v", err)
	}
	if data, err := os.ReadFile(canary); err != nil || string(data) != "keep-me" {
		t.Errorf("expected canary to remain intact, data=%q err=%v", string(data), err)
	}
	if err := os.Remove(squashMsg); err != nil {
		t.Fatalf("cleanup test symlink: %v", err)
	}

	// 2. Regular SQUASH_MSG in main repo is removed.
	if err := os.WriteFile(squashMsg, []byte("squash message"), 0o600); err != nil {
		t.Fatalf("write SQUASH_MSG: %v", err)
	}
	cleanupSquashMsg(ctx, repo)
	if _, err := os.Lstat(squashMsg); !os.IsNotExist(err) {
		t.Errorf("expected regular SQUASH_MSG to be removed, lstat err=%v", err)
	}

	// 3. Regular SQUASH_MSG in a linked worktree gitdir is removed.
	dataDir := t.TempDir()
	wt, err := Create(ctx, dataDir, "ws-squash", repo, CreateRequest{Name: "squash-wt"})
	if err != nil {
		t.Fatalf("Create squash-wt failed: %v", err)
	}
	wtGitDirOut := filepath.Clean(filepath.Join(repo, ".git", "worktrees", "squash-wt"))
	wtSquashMsg := filepath.Join(wtGitDirOut, "SQUASH_MSG")
	if err := os.WriteFile(wtSquashMsg, []byte("wt squash"), 0o600); err != nil {
		t.Fatalf("write worktree SQUASH_MSG: %v", err)
	}
	cleanupSquashMsg(ctx, wt.Path)
	if _, err := os.Lstat(wtSquashMsg); !os.IsNotExist(err) {
		t.Errorf("expected linked worktree SQUASH_MSG to be removed, lstat err=%v", err)
	}

	// 4. Direct path-guard matrix on squashMsgRemovalPath.
	rootSquash := filepath.Join(repo, "SQUASH_MSG")
	if err := os.WriteFile(rootSquash, []byte("not git dir"), 0o600); err != nil {
		t.Fatalf("write root SQUASH_MSG: %v", err)
	}
	envFile := filepath.Join(repo, ".env")
	if err := os.WriteFile(envFile, []byte("SECRET=1"), 0o600); err != nil {
		t.Fatalf("write .env: %v", err)
	}
	subDir := filepath.Join(repo, ".git", "subdir")
	if err := os.MkdirAll(subDir, 0o700); err != nil {
		t.Fatalf("mkdir .git/subdir: %v", err)
	}
	subSquash := filepath.Join(subDir, "SQUASH_MSG")
	if err := os.WriteFile(subSquash, []byte("nested"), 0o600); err != nil {
		t.Fatalf("write .git/subdir/SQUASH_MSG: %v", err)
	}
	outsideSquash := filepath.Join(outside, "SQUASH_MSG")
	if err := os.WriteFile(outsideSquash, []byte("outside"), 0o600); err != nil {
		t.Fatalf("write outside SQUASH_MSG: %v", err)
	}
	if err := os.WriteFile(squashMsg, []byte("valid"), 0o600); err != nil {
		t.Fatalf("write valid SQUASH_MSG: %v", err)
	}
	sshGitDir := filepath.Join(outside, ".ssh", ".git")
	if err := os.MkdirAll(sshGitDir, 0o700); err != nil {
		t.Fatalf("mkdir .ssh/.git: %v", err)
	}
	sshSquash := filepath.Join(sshGitDir, "SQUASH_MSG")
	if err := os.WriteFile(sshSquash, []byte("ssh"), 0o600); err != nil {
		t.Fatalf("write .ssh/.git/SQUASH_MSG: %v", err)
	}

	cases := []struct {
		name      string
		repoRoot  string
		gitDir    string
		rawPath   string
		wantAllow bool
	}{
		{"valid main .git/SQUASH_MSG", repo, ".git", ".git/SQUASH_MSG", true},
		{"outside gitdir", repo, ".git", outsideSquash, false},
		{"working tree root SQUASH_MSG", repo, ".git", rootSquash, false},
		{"gitDir equals repoRoot", repo, repo, rootSquash, false},
		{"non-SQUASH_MSG git file", repo, ".git", ".git/config", false},
		{"protected .env file", repo, ".git", envFile, false},
		{"nested subdir SQUASH_MSG", repo, ".git", subSquash, false},
		{"protected gitDir under .ssh", repo, sshGitDir, sshSquash, false},
		{"protected repoRoot .git", filepath.Join(repo, ".git"), ".git", squashMsg, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, ok := squashMsgRemovalPath(tc.repoRoot, tc.gitDir, tc.rawPath)
			if ok != tc.wantAllow {
				t.Errorf("squashMsgRemovalPath(%q, %q, %q) = %v, want %v",
					tc.repoRoot, tc.gitDir, tc.rawPath, ok, tc.wantAllow)
			}
		})
	}
}
