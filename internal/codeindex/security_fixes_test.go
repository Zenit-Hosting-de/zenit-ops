package codeindex

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func TestProtectedRootRejected(t *testing.T) {
	base := t.TempDir()

	// Normal safe repo used as symlink target for protected-absRoot test.
	safeDir := filepath.Join(base, "safe-repo")
	writeTestFile(t, safeDir, "notes.txt", "safe needle\n")

	sshDir := filepath.Join(base, ".ssh")
	writeTestFile(t, sshDir, "notes.txt", "secret needle in ssh dir\n")
	writeTestFile(t, sshDir, "known_hosts", "secret needle host\n")

	gitDir := filepath.Join(base, ".git")
	writeTestFile(t, gitDir, "notes.txt", "secret needle in git dir\n")
	writeTestFile(t, gitDir, "HEAD", "ref: refs/heads/secret needle\n")

	zenitDir := filepath.Join(base, ".zenit-ops")
	writeTestFile(t, zenitDir, "notes.txt", "secret needle in zenit dir\n")

	// Symlinks whose EvalSymlinks target resolves into a protected directory.
	linkToSSH := filepath.Join(base, "link-to-ssh")
	if err := os.Symlink(sshDir, linkToSSH); err != nil {
		t.Fatalf("symlink to .ssh: %v", err)
	}
	linkToGit := filepath.Join(base, "link-to-git")
	if err := os.Symlink(gitDir, linkToGit); err != nil {
		t.Fatalf("symlink to .git: %v", err)
	}

	// Symlink placed under a protected directory pointing at a safe directory.
	linkUnderSSH := filepath.Join(sshDir, "link-to-safe")
	if err := os.Symlink(safeDir, linkUnderSSH); err != nil {
		t.Fatalf("symlink under .ssh: %v", err)
	}

	protectedRoots := []struct {
		name string
		path string
	}{
		{name: "ssh dir", path: sshDir},
		{name: "git dir", path: gitDir},
		{name: "zenit-ops dir", path: zenitDir},
		{name: "symlink to ssh", path: linkToSSH},
		{name: "symlink to git", path: linkToGit},
		{name: "symlink under ssh", path: linkUnderSSH},
	}

	for _, tc := range protectedRoots {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := PreviewFileWithOptions(tc.path, "l", "notes.txt", PreviewOptions{StartLine: 1, MaxLines: 50}); !errors.Is(err, config.ErrProtectedPath) {
				t.Errorf("PreviewFileWithOptions(%q) error = %v, want config.ErrProtectedPath", tc.path, err)
			}

			called := false
			err := walkRepoTextFiles(context.Background(), tc.path, nil, func(relSlash string, _ []byte) error {
				called = true
				t.Errorf("walkRepoTextFiles(%q) unexpectedly yielded %q", tc.path, relSlash)
				return nil
			})
			if !errors.Is(err, config.ErrProtectedPath) {
				t.Errorf("walkRepoTextFiles(%q) error = %v, want config.ErrProtectedPath", tc.path, err)
			}
			if called {
				t.Errorf("walkRepoTextFiles(%q) invoked callback for protected root", tc.path)
			}

			matches, err := SearchRepos(context.Background(), []RepoTarget{{LayerID: "p", RepoPath: tc.path}}, "needle", 50)
			if err != nil {
				t.Errorf("SearchRepos(%q) unexpected error: %v", tc.path, err)
			}
			if len(matches) != 0 {
				t.Errorf("SearchRepos(%q) leaked matches: %+v", tc.path, matches)
			}
		})
	}

	// Ensure multi-repo search skips protected root without dropping matches from safe repo.
	matches, err := SearchRepos(context.Background(), []RepoTarget{
		{LayerID: "ssh", RepoPath: sshDir},
		{LayerID: "safe", RepoPath: safeDir},
	}, "needle", 50)
	if err != nil {
		t.Fatalf("multi-repo SearchRepos error: %v", err)
	}
	if len(matches) != 1 || matches[0].LayerID != "safe" {
		t.Fatalf("expected only safe repo match, got %+v", matches)
	}
}

func TestPreviewFileSymlinkEscapeAndRootPinning(t *testing.T) {
	parent := t.TempDir()
	outside := filepath.Join(parent, "outside")
	repo := filepath.Join(parent, "repo")

	writeTestFile(t, outside, "secret.txt", "OUTSIDE SECRET\n")
	writeTestFile(t, repo, "src/ok.txt", "hello inside repo\n")
	writeTestFile(t, repo, ".env", "TOKEN=topsecret\n")

	// Direct file symlink escaping repo root.
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(repo, "escape-file.txt")); err != nil {
		t.Fatalf("symlink escape-file: %v", err)
	}
	// Directory symlink escaping repo root.
	if err := os.Symlink(outside, filepath.Join(repo, "escape-dir")); err != nil {
		t.Fatalf("symlink escape-dir: %v", err)
	}
	// Chained internal directory symlink leading to escaping file symlink.
	if err := os.MkdirAll(filepath.Join(repo, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(repo, "sub", "escape-leaf.txt")); err != nil {
		t.Fatalf("symlink escape-leaf: %v", err)
	}
	if err := os.Symlink(filepath.Join(repo, "sub"), filepath.Join(repo, "chain")); err != nil {
		t.Fatalf("symlink chain: %v", err)
	}
	// Internal symlink to protected file.
	if err := os.Symlink(filepath.Join(repo, ".env"), filepath.Join(repo, "alias-env.txt")); err != nil {
		t.Fatalf("symlink alias-env: %v", err)
	}
	// Internal symlink to allowed regular file inside repo.
	if err := os.Symlink(filepath.Join(repo, "src", "ok.txt"), filepath.Join(repo, "alias-ok.txt")); err != nil {
		t.Fatalf("symlink alias-ok: %v", err)
	}

	for _, escapeRel := range []string{
		"escape-file.txt",
		"escape-dir/secret.txt",
		"chain/escape-leaf.txt",
	} {
		if _, err := PreviewFileWithOptions(repo, "l", escapeRel, PreviewOptions{StartLine: 1, MaxLines: 20}); !errors.Is(err, ErrPathTraversal) {
			t.Errorf("PreviewFileWithOptions(%q) error = %v, want ErrPathTraversal", escapeRel, err)
		}
	}

	if _, err := PreviewFileWithOptions(repo, "l", "alias-env.txt", PreviewOptions{StartLine: 1, MaxLines: 20}); !errors.Is(err, config.ErrProtectedPath) {
		t.Errorf("PreviewFileWithOptions(alias-env.txt) error = %v, want config.ErrProtectedPath", err)
	}

	okPreview, err := PreviewFileWithOptions(repo, "l", "alias-ok.txt", PreviewOptions{StartLine: 1, MaxLines: 20})
	if err != nil {
		t.Fatalf("PreviewFileWithOptions(alias-ok.txt) unexpected error: %v", err)
	}
	if !strings.Contains(okPreview.Content, "hello inside repo") {
		t.Fatalf("unexpected alias-ok.txt content: %q", okPreview.Content)
	}
}

func TestIgnoreFilesAndRootReadsBoundedAndNoSymlinks(t *testing.T) {
	parent := t.TempDir()
	outsideIgnore := filepath.Join(parent, "outside.gitignore")
	if err := os.WriteFile(outsideIgnore, []byte("skipme.txt\n"), 0o644); err != nil {
		t.Fatalf("write outside.gitignore: %v", err)
	}

	repo := filepath.Join(parent, "repo")
	writeTestFile(t, repo, "skipme.txt", "needle in skipme\n")
	writeTestFile(t, repo, "sub/skipme.txt", "needle in sub skipme\n")
	writeTestFile(t, repo, "agent-skip.txt", "needle in agent-skip\n")

	// Symlinked root .gitignore pointing outside MUST NOT be followed.
	if err := os.Symlink(outsideIgnore, filepath.Join(repo, ".gitignore")); err != nil {
		t.Fatalf("symlink root .gitignore: %v", err)
	}
	// Symlinked nested sub/.gitignore pointing outside MUST NOT be followed.
	if err := os.Symlink(outsideIgnore, filepath.Join(repo, "sub", ".gitignore")); err != nil {
		t.Fatalf("symlink sub .gitignore: %v", err)
	}
	// Oversized .agentignore (> maxIgnoreFileSize) MUST be skipped safely.
	oversized := "agent-skip.txt\n" + strings.Repeat("# padding\n", (maxIgnoreFileSize/10)+100)
	if len(oversized) <= maxIgnoreFileSize {
		t.Fatalf("expected oversized .agentignore > %d bytes, got %d", maxIgnoreFileSize, len(oversized))
	}
	writeTestFile(t, repo, ".agentignore", oversized)

	matches, err := SearchRepos(context.Background(), []RepoTarget{{LayerID: "r", RepoPath: repo}}, "needle", 50)
	if err != nil {
		t.Fatalf("SearchRepos error: %v", err)
	}
	if len(matches) != 3 {
		t.Fatalf("expected all 3 files indexed when .gitignore is symlink and .agentignore is oversized, got %d: %+v", len(matches), matches)
	}

	// Direct readRegularFileFromRoot boundary checks.
	root, err := os.OpenRoot(repo)
	if err != nil {
		t.Fatalf("os.OpenRoot: %v", err)
	}
	defer root.Close()

	if _, err := readRegularFileFromRoot(nil, "skipme.txt", 64); err == nil {
		t.Error("expected error for nil root")
	}
	if _, err := readRegularFileFromRoot(root, "skipme.txt", 0); err == nil {
		t.Error("expected error for non-positive maxBytes")
	}
	if _, err := readRegularFileFromRoot(root, ".gitignore", maxIgnoreFileSize); err == nil {
		t.Error("expected error for symlink .gitignore")
	}
	got, err := readRegularFileFromRoot(root, ".agentignore", maxIgnoreFileSize)
	if err != nil || got != nil {
		t.Errorf("expected oversized file to return (nil, nil), got (len=%d, err=%v)", len(got), err)
	}

	fifoPath := filepath.Join(repo, "ignore.fifo")
	if err := syscall.Mkfifo(fifoPath, 0o644); err == nil {
		if _, err := readRegularFileFromRoot(root, "ignore.fifo", maxIgnoreFileSize); err == nil {
			t.Error("expected error for non-regular FIFO")
		}
	}

	// Exact maxBytes succeeds.
	exactData, err := readRegularFileFromRoot(root, "skipme.txt", int64(len("needle in skipme\n")))
	if err != nil || string(exactData) != "needle in skipme\n" {
		t.Errorf("exact maxBytes read got (%q, %v)", string(exactData), err)
	}
}
