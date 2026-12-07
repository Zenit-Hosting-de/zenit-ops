package codegraph

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func hookCheckOf(t *testing.T, root string) RepoReadinessCheck {
	t.Helper()
	for _, c := range AuditRepo("ws", "", root).Checks {
		if c.ID == "graph_git_hook" {
			return c
		}
	}
	t.Fatal("graph_git_hook check missing")
	return RepoReadinessCheck{}
}

func setHooksPath(t *testing.T, root, path string) {
	t.Helper()
	if out, err := exec.Command("git", "-C", root, "config", "core.hooksPath", path).CombinedOutput(); err != nil {
		t.Fatalf("git config: %v %s", err, out)
	}
}

// With core.hooksPath set, .git/hooks never runs: install and detect in the effective directory.
func TestOptimizeRepoHonoursCoreHooksPath(t *testing.T) {
	root := initGitRepoForHook(t)
	if err := os.MkdirAll(filepath.Join(root, ".githooks"), 0o755); err != nil {
		t.Fatal(err)
	}
	setHooksPath(t, root, ".githooks")
	res, err := OptimizeRepo("ws", "", root, OptimizeOptions{InstallGitHook: true})
	if err != nil {
		t.Fatal(err)
	}
	assertContains(t, res.Created, ".githooks/post-commit")
	if _, err := os.Stat(filepath.Join(root, ".git", "hooks", "post-commit")); !os.IsNotExist(err) {
		t.Fatalf(".git/hooks/post-commit written although core.hooksPath is set: %v", err)
	}
	if c := hookCheckOf(t, root); !c.Passed || c.FilePath != ".githooks/post-commit" {
		t.Fatalf("audit: %+v", c)
	}
}

func TestOptimizeRepoSkipsManagedAndForeignHooks(t *testing.T) {
	t.Run("husky", func(t *testing.T) {
		root := initGitRepoForHook(t)
		if err := os.MkdirAll(filepath.Join(root, ".husky", "_"), 0o755); err != nil {
			t.Fatal(err)
		}
		setHooksPath(t, root, ".husky/_")
		// A stale marker in .git/hooks must not count: git does not run it.
		if err := os.WriteFile(filepath.Join(root, ".git", "hooks", "post-commit"), []byte("#!/bin/sh\n# zenit-ops\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		if c := hookCheckOf(t, root); c.Passed || !strings.Contains(c.Detail, "husky") {
			t.Fatalf("audit: %+v", c)
		}
		res, err := OptimizeRepo("ws", "", root, OptimizeOptions{InstallGitHook: true})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(root, ".husky", "_", "post-commit")); !os.IsNotExist(err) {
			t.Fatal("hook written into husky-managed directory")
		}
		if !strings.Contains(res.Message, "husky") {
			t.Fatalf("message lacks reason: %s", res.Message)
		}
	})
	t.Run("python hook", func(t *testing.T) {
		root := initGitRepoForHook(t)
		hook := filepath.Join(root, ".git", "hooks", "post-commit")
		py := "#!/usr/bin/env python3\nprint('x')\n"
		if err := os.WriteFile(hook, []byte(py), 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := OptimizeRepo("ws", "", root, OptimizeOptions{InstallGitHook: true}); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(hook); string(got) != py {
			t.Fatalf("python hook modified:\n%s", got)
		}
		if c := hookCheckOf(t, root); !strings.Contains(c.Detail, "kein sh/bash-Skript") {
			t.Fatalf("audit: %+v", c)
		}
	})
	t.Run("outside repo", func(t *testing.T) {
		root := initGitRepoForHook(t)
		outside := t.TempDir()
		setHooksPath(t, root, outside)
		if _, err := OptimizeRepo("ws", "", root, OptimizeOptions{InstallGitHook: true}); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(outside, "post-commit")); !os.IsNotExist(err) {
			t.Fatal("hook written outside the repository")
		}
	})
}

func TestIsShellHook(t *testing.T) {
	for in, want := range map[string]bool{
		"#!/bin/sh\n":                 true,
		"#!/usr/bin/env bash\n":       true,
		"#!/usr/bin/env -S bash -e\n": true,
		"#!/usr/bin/env python3\n":    false,
		"#!/usr/bin/node\n":           false,
		"echo hi\n":                   false,
	} {
		if got := isShellHook(in); got != want {
			t.Errorf("isShellHook(%q) = %v", in, got)
		}
	}
}
