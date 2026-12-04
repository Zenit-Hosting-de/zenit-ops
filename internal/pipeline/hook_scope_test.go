package pipeline

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initTestGoGitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()

	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	runGit(t, dir, "init")
	runGit(t, dir, "config", "user.email", "test@zenit.local")
	runGit(t, dir, "config", "user.name", "Zenit Test")
	runGit(t, dir, "add", ".")
	runGit(t, dir, "commit", "-m", "initial")
	return dir
}

func runGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
}

func writeRepoFile(t *testing.T, repoDir, rel, content string) {
	t.Helper()
	full := filepath.Join(repoDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestResolveAutoHealedHook_GoTestDiffScoping(t *testing.T) {
	repo := initTestGoGitRepo(t, map[string]string{
		"go.mod":                       "module example.com/nodedaemon\n\ngo 1.22\n",
		"go.sum":                       "",
		"cmd/main.go":                  "package cmd\n",
		"config/config.go":             "package config\n",
		"sftp/server.go":               "package sftp\n",
		"internal/grpc/command/run.go": "package command\n",
	})

	// Clean repo -> keeps ./...
	res := resolveAutoHealedHook(repo, "go test ./...")
	if res.Healed || res.Command != "go test ./..." {
		t.Fatalf("expected unscoped command on clean repo, got %+v", res)
	}

	// Modify tracked .go files and add an untracked .go file in a brand-new directory
	writeRepoFile(t, repo, "config/config.go", "package config\n// updated\n")
	writeRepoFile(t, repo, "internal/grpc/command/run.go", "package command\n// updated\n")
	writeRepoFile(t, repo, "internal/newpkg/helper.go", "package newpkg\n")
	writeRepoFile(t, repo, "README.md", "# docs\n")

	res = resolveAutoHealedHook(repo, "go test ./...")
	wantCmd := "go test ./config ./internal/grpc/command ./internal/newpkg"
	if !res.Healed || res.Skip || res.Command != wantCmd {
		t.Fatalf("expected %q (healed), got %+v", wantCmd, res)
	}
	if !strings.Contains(res.Reason, "./config") || !strings.Contains(res.Reason, "./internal/grpc/command") || !strings.Contains(res.Reason, "./internal/newpkg") {
		t.Fatalf("expected Reason to list scoped packages, got %q", res.Reason)
	}

	// Also works with -race and additional flags
	resRace := resolveAutoHealedHook(repo, "go test -race -v ./...")
	wantRace := "go test -race -v ./config ./internal/grpc/command ./internal/newpkg"
	if !resRace.Healed || resRace.Command != wantRace {
		t.Fatalf("expected %q, got %+v", wantRace, resRace)
	}

	// Compound command only replaces ./...'s go test segment
	resCompound := resolveAutoHealedHook(repo, "go test -race ./... && go vet ./...")
	wantCompound := "go test -race ./config ./internal/grpc/command ./internal/newpkg && go vet ./..."
	if !resCompound.Healed || resCompound.Command != wantCompound {
		t.Fatalf("expected %q, got %+v", wantCompound, resCompound)
	}

	// Explicit package command without ./... is untouched
	resExplicit := resolveAutoHealedHook(repo, "go test ./sftp")
	if resExplicit.Healed || resExplicit.Command != "go test ./sftp" {
		t.Fatalf("expected explicit go test target untouched, got %+v", resExplicit)
	}

	// Non-test go command is untouched
	resVet := resolveAutoHealedHook(repo, "go vet ./...")
	if resVet.Healed || resVet.Command != "go vet ./..." {
		t.Fatalf("expected go vet untouched, got %+v", resVet)
	}
}

func TestResolveAutoHealedHook_GoTestScoping_RootPackage(t *testing.T) {
	repo := initTestGoGitRepo(t, map[string]string{
		"go.mod":      "module example.com/app\n\ngo 1.22\n",
		"main.go":     "package main\n",
		"pkg/a/a.go":  "package a\n",
		"pkg/b/b.go":  "package b\n",
	})

	writeRepoFile(t, repo, "main.go", "package main\n// changed\n")
	writeRepoFile(t, repo, "pkg/a/a.go", "package a\n// changed\n")

	res := resolveAutoHealedHook(repo, "go test -race ./...")
	want := "go test -race . ./pkg/a"
	if !res.Healed || res.Command != want {
		t.Fatalf("expected %q, got %+v", want, res)
	}
}

func TestResolveAutoHealedHook_GoTestScoping_GoModOrGoSumFallback(t *testing.T) {
	for _, manifest := range []string{"go.mod", "go.sum"} {
		t.Run(manifest, func(t *testing.T) {
			repo := initTestGoGitRepo(t, map[string]string{
				"go.mod":     "module example.com/app\n\ngo 1.22\n",
				"go.sum":     "initial\n",
				"pkg/a/a.go": "package a\n",
			})

			writeRepoFile(t, repo, "pkg/a/a.go", "package a\n// changed\n")
			writeRepoFile(t, repo, manifest, "modified\n")

			res := resolveAutoHealedHook(repo, "go test -race ./...")
			if res.Healed || res.Command != "go test -race ./..." {
				t.Fatalf("expected fallback to ./... when %s changed, got %+v", manifest, res)
			}
		})
	}
}

func TestResolveAutoHealedHook_GoTestScoping_OnlyNonGoOrDeletedDir(t *testing.T) {
	repo := initTestGoGitRepo(t, map[string]string{
		"go.mod":          "module example.com/app\n\ngo 1.22\n",
		"pkg/keep/a.go":   "package keep\n",
		"pkg/remove/b.go": "package remove\n",
		"README.md":       "hello\n",
	})

	// Only non-.go changed -> keep ./...
	writeRepoFile(t, repo, "README.md", "updated\n")
	res := resolveAutoHealedHook(repo, "go test ./...")
	if res.Healed || res.Command != "go test ./..." {
		t.Fatalf("expected ./... when only non-go files changed, got %+v", res)
	}

	// Delete the only .go file in pkg/remove -> 0 remaining valid packages -> keep ./...
	if err := os.Remove(filepath.Join(repo, "pkg", "remove", "b.go")); err != nil {
		t.Fatalf("remove b.go: %v", err)
	}
	res = resolveAutoHealedHook(repo, "go test ./...")
	if res.Healed || res.Command != "go test ./..." {
		t.Fatalf("expected ./... when only deleted empty package changed, got %+v", res)
	}

	// Also modify pkg/keep/a.go -> only ./pkg/keep is scoped, deleted ./pkg/remove is excluded
	writeRepoFile(t, repo, "pkg/keep/a.go", "package keep\n// changed\n")
	res = resolveAutoHealedHook(repo, "go test ./...")
	if !res.Healed || res.Command != "go test ./pkg/keep" {
		t.Fatalf("expected 'go test ./pkg/keep', got %+v", res)
	}
}

func TestResolveAutoHealedHook_GoTestScoping_SubdirModule(t *testing.T) {
	repo := initTestGoGitRepo(t, map[string]string{
		"backend/go.mod":           "module example.com/backend\n\ngo 1.22\n",
		"backend/internal/a/a.go":  "package a\n",
		"backend/internal/b/b.go":  "package b\n",
		"frontend/package.json":    `{"name":"fe"}`,
	})

	writeRepoFile(t, repo, "backend/internal/a/a.go", "package a\n// changed\n")

	res := resolveAutoHealedHook(repo, "go test -race ./...")
	wantDir := filepath.Join(repo, "backend")
	if !res.Healed || res.Dir != wantDir || res.Command != "go test -race ./internal/a" {
		t.Fatalf("expected subdir %q with scoped command 'go test -race ./internal/a', got %+v", wantDir, res)
	}
	if !strings.Contains(res.Reason, "./internal/a") {
		t.Fatalf("expected Reason to mention ./internal/a, got %q", res.Reason)
	}
}
