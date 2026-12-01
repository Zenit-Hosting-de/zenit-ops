package gitops

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestContractDiffDetectsAPIChanges(t *testing.T) {
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@zenit.local",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@zenit.local",
		)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v (%s)", args, err, string(out))
		}
	}

	run("init")
	if err := os.MkdirAll(filepath.Join(dir, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "internal"), 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(dir, "api", "servers.go"), []byte("package api\ntype ServerDTO struct { ID string }\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "internal", "helper.go"), []byte("package internal\nfunc A() {}\n"), 0o644)
	run("add", "-A")
	run("commit", "-m", "init")

	// 1. Modify only internal file -> no contract change
	_ = os.WriteFile(filepath.Join(dir, "internal", "helper.go"), []byte("package internal\nfunc A() { _ = 1 }\n"), 0o644)
	resNoAPI := ContractDiff(context.Background(), dir, "CONTRACTS.md", []string{"api/"})
	if resNoAPI.HasContractChange {
		t.Fatalf("expected no contract change for internal helper edit, got %+v", resNoAPI)
	}

	// 2. Modify API DTO file -> contract change detected with unified diff!
	_ = os.WriteFile(filepath.Join(dir, "api", "servers.go"), []byte("package api\ntype ServerDTO struct { ID string; Status string }\n"), 0o644)
	resAPI := ContractDiff(context.Background(), dir, "CONTRACTS.md", []string{"api/"})
	if !resAPI.HasContractChange || len(resAPI.ChangedFiles) != 1 || resAPI.ChangedFiles[0] != "api/servers.go" {
		t.Fatalf("expected api/servers.go contract change, got %+v", resAPI)
	}
	if !strings.Contains(resAPI.DiffExcerpt, "Status string") {
		t.Fatalf("expected unified diff excerpt to contain new field, got:\n%s", resAPI.DiffExcerpt)
	}
}
