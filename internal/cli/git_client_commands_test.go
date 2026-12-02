package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

func gitClientTestRunGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
		"LC_ALL=C",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s in %s failed: %v\n%s", strings.Join(args, " "), dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func gitClientTestWriteFile(t *testing.T, dir, relPath, content string) {
	t.Helper()
	full := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(full), err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func TestGitClientCommands_HelpAndValidation(t *testing.T) {
	dataDir := t.TempDir()

	// Empty args, help, --help, -h all exit 0 and print German reference for all subcommands.
	for _, helpArgs := range [][]string{nil, {"help"}, {"--help"}, {"-h"}} {
		var stdout, stderr bytes.Buffer
		code := runGitCommand(helpArgs, &stdout, &stderr, dataDir)
		if code != 0 {
			t.Fatalf("runGitCommand(%v) returned %d, want 0 (stderr=%q)", helpArgs, code, stderr.String())
		}
		out := stdout.String()
		for _, want := range []string{
			"zenit-ops git clone",
			"zenit-ops git init",
			"zenit-ops git status",
			"zenit-ops git stage",
			"zenit-ops git unstage",
			"zenit-ops git commit",
			"zenit-ops git log",
			"zenit-ops git show",
			"zenit-ops git branches",
			"zenit-ops git merge",
			"zenit-ops git rebase",
			"zenit-ops git cherry-pick",
			"zenit-ops git revert",
			"zenit-ops git stash",
			"zenit-ops git remotes",
		} {
			if !strings.Contains(out, want) {
				t.Fatalf("help output for %v missing %q:\n%s", helpArgs, want, out)
			}
		}
	}

	// Subcommand --help exits 0 for every subcommand.
	for _, sub := range []string{
		"clone", "init", "status", "stage", "unstage", "commit",
		"log", "show", "branches", "merge", "rebase", "cherry-pick",
		"revert", "stash", "remotes",
	} {
		var stdout, stderr bytes.Buffer
		code := runGitCommand([]string{sub, "--help"}, &stdout, &stderr, dataDir)
		if code != 0 {
			t.Fatalf("git %s --help returned %d, want 0 (stderr=%q)", sub, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "zenit-ops git "+sub) {
			t.Fatalf("git %s --help output missing usage:\n%s", sub, stdout.String())
		}
	}

	// Prepare a tiny git repo for testing stage/unstage validation when only a repo path is passed.
	sampleRepo := t.TempDir()
	gitClientTestRunGit(t, sampleRepo, "init")

	// Validation & usage errors -> exit code 2.
	invalidCases := [][]string{
		{"--unknown-flag"},
		{"nonexistent-subcmd"},
		{"clone"},
		{"clone", "https://example.com/a/b.git", "/a", "/b"},
		{"clone", "https://example.com/a/b.git", "--depth", "0"},
		{"clone", "https://example.com/a/b.git", "--depth", "abc"},
		{"clone", "https://example.com/a/b.git", "--folder"},
		{"clone", "https://example.com/a/b.git", "--branch"},
		{"clone", "https://example.com/a/b.git", "--instance"},
		{"clone", "https://example.com/a/b.git", "--recursive=nope"},
		{"clone", "https://example.com/a/b.git", "--https-token=nope"},
		{"clone", "https://example.com/a/b.git", "--bogus"},
		{"init"},
		{"init", t.TempDir()},
		{"init", t.TempDir(), "myrepo", "extra"},
		{"init", t.TempDir(), "myrepo", "--gitignore", "rust"},
		{"init", t.TempDir(), "myrepo", "--branch"},
		{"init", t.TempDir(), "myrepo", "--remote"},
		{"init", t.TempDir(), "myrepo", "--readme=nope"},
		{"init", t.TempDir(), "myrepo", "--commit=nope"},
		{"init", t.TempDir(), "myrepo", "--bogus"},
		{"status", "--bogus"},
		{"status", "--json=nope"},
		{"status", "/a", "/b"},
		{"stage"},
		{"stage", sampleRepo},
		{"stage", "--all", sampleRepo, "extra.txt"},
		{"stage", "--all=nope"},
		{"stage", "--bogus"},
		{"unstage"},
		{"unstage", sampleRepo},
		{"unstage", "--all", sampleRepo, "extra.txt"},
		{"unstage", "--bogus"},
		{"commit"},
		{"commit", "-m"},
		{"commit", "--body"},
		{"commit", "-m", "msg", "--amend=nope"},
		{"commit", "-m", "msg", "--all=nope"},
		{"commit", "-m", "msg", "/a", "/b"},
		{"commit", "-m", "msg", "--bogus"},
		{"log", "--limit", "0"},
		{"log", "--limit", "abc"},
		{"log", "--skip", "-1"},
		{"log", "--query"},
		{"log", "--branch"},
		{"log", "--author"},
		{"log", "/a", "/b"},
		{"log", "--bogus"},
		{"show"},
		{"show", "HEAD", "/a", "/b"},
		{"show", "HEAD", "--bogus"},
		{"branches", "--bogus"},
		{"branches", "/a", "/b"},
		{"merge"},
		{"merge", "feat", "--no-ff", "--squash"},
		{"merge", "feat", "--no-ff=nope"},
		{"merge", "feat", "--squash=nope"},
		{"merge", "feat", "/a", "/b"},
		{"merge", "feat", "--bogus"},
		{"rebase"},
		{"rebase", "main", "/a", "/b"},
		{"rebase", "main", "--bogus"},
		{"cherry-pick"},
		{"cherry-pick", "abc1234", "/a", "/b"},
		{"cherry-pick", "abc1234", "--bogus"},
		{"revert"},
		{"revert", "abc1234", "/a", "/b"},
		{"revert", "abc1234", "--bogus"},
		{"stash", "unknown-action"},
		{"stash", "list", "/a", "/b"},
		{"stash", "list", "--untracked"},
		{"stash", "save", "--untracked=nope"},
		{"stash", "save", "a", "b", "c"},
		{"stash", "apply", "a", "b", "c"},
		{"stash", "pop", "--bogus"},
		{"stash", "drop", "--untracked"},
		{"remotes", "--bogus"},
		{"remotes", "/a", "/b"},
	}

	for _, tc := range invalidCases {
		var stdout, stderr bytes.Buffer
		code := runGitCommand(tc, &stdout, &stderr, dataDir)
		if code != 2 {
			t.Fatalf("runGitCommand(%v) returned %d, want 2 (stdout=%q stderr=%q)", tc, code, stdout.String(), stderr.String())
		}
		if strings.TrimSpace(stderr.String()) == "" {
			t.Fatalf("runGitCommand(%v) returned 2 without stderr error message", tc)
		}
	}

	// Runtime errors -> exit code 1.
	nonGitDir := t.TempDir()
	var stdout, stderr bytes.Buffer
	if code := runGitCommand([]string{"status", nonGitDir}, &stdout, &stderr, dataDir); code != 1 {
		t.Fatalf("status on non-git dir returned %d, want 1", code)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"status", nonGitDir, "--json"}, &stdout, &stderr, dataDir); code != 1 {
		t.Fatalf("status --json on non-git dir returned %d, want 1", code)
	}
	var nonGitStatus gitops.WorkingTreeStatus
	if err := json.Unmarshal(stdout.Bytes(), &nonGitStatus); err != nil {
		t.Fatalf("unmarshal non-git status json: %v\nraw:\n%s", err, stdout.String())
	}
	if nonGitStatus.IsGitRepo {
		t.Fatalf("expected isGitRepo=false for non-git dir, got %+v", nonGitStatus)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"status", filepath.Join(nonGitDir, "does-not-exist")}, &stdout, &stderr, dataDir); code != 1 {
		t.Fatalf("status on missing dir returned %d, want 1", code)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"clone", "ftp://example.com/repo.git", nonGitDir}, &stdout, &stderr, dataDir); code != 1 {
		t.Fatalf("clone with invalid scheme returned %d, want 1", code)
	}
}

func TestGitClientCommands_SanitizeURLAndText(t *testing.T) {
	const secret = "glpat-super-secret-998877"

	gotURL := sanitizeGitClientURL("https://oauth2:" + secret + "@git.example.de/org/repo.git")
	if strings.Contains(gotURL, secret) {
		t.Fatalf("sanitizeGitClientURL leaked secret: %q", gotURL)
	}
	if !strings.Contains(gotURL, "git.example.de/org/repo.git") {
		t.Fatalf("sanitizeGitClientURL lost repo host/path: %q", gotURL)
	}

	sshURL := "git@github.com:Zenit-Hosting-de/zenit-ops.git"
	if got := sanitizeGitClientURL(sshURL); got != sshURL {
		t.Fatalf("sanitizeGitClientURL altered SCP SSH URL: got %q, want %q", got, sshURL)
	}

	errText := "fatal: unable to access 'https://x-access-token:" + secret + "@github.com/org/private.git/' (contact dev@zenit.local)"
	cleanText := sanitizeGitClientText(errText)
	if strings.Contains(cleanText, secret) {
		t.Fatalf("sanitizeGitClientText leaked secret: %q", cleanText)
	}
	if !strings.Contains(cleanText, "dev@zenit.local") {
		t.Fatalf("sanitizeGitClientText altered email address: %q", cleanText)
	}
}

func TestGitClientCommands_EndToEndLocalWorkflow(t *testing.T) {
	const embeddedSecret = "glpat-remote-secret-token-xyz123"
	dataDir := t.TempDir()
	parentDir := t.TempDir()

	assertNoSecretLeak := func(step, stdout, stderr string) {
		t.Helper()
		if strings.Contains(stdout, embeddedSecret) || strings.Contains(stderr, embeddedSecret) {
			t.Fatalf("%s leaked embedded secret!\nstdout:\n%s\nstderr:\n%s", step, stdout, stderr)
		}
	}

	// 1. init with --branch, --readme, --gitignore, --commit, --remote, --json
	var stdout, stderr bytes.Buffer
	remoteWithSecret := "https://oauth2:" + embeddedSecret + "@git.example.local/team/demo-app.git"
	code := runGitCommand([]string{
		"init", parentDir, "demo-app",
		"--branch", "main",
		"--readme",
		"--gitignore", "go",
		"--commit",
		"--remote", remoteWithSecret,
		"--json",
	}, &stdout, &stderr, dataDir)
	assertNoSecretLeak("init --json", stdout.String(), stderr.String())
	if code != 0 {
		t.Fatalf("git init failed (code=%d): stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}

	var initRes gitops.InitRepoResult
	if err := json.Unmarshal(stdout.Bytes(), &initRes); err != nil {
		t.Fatalf("unmarshal init result: %v\nraw:\n%s", err, stdout.String())
	}
	if !initRes.OK || initRes.Branch != "main" {
		t.Fatalf("unexpected init result: %+v", initRes)
	}
	repoDir := initRes.RepoPath
	if _, err := os.Stat(filepath.Join(repoDir, "README.md")); err != nil {
		t.Fatalf("expected README.md to be created: %v", err)
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".gitignore")); err != nil {
		t.Fatalf("expected .gitignore to be created: %v", err)
	}

	// Configure deterministic git identity for subsequent test commits.
	gitClientTestRunGit(t, repoDir, "config", "user.name", "Zenit CLI Test")
	gitClientTestRunGit(t, repoDir, "config", "user.email", "cli-test@zenit.local")

	// 2. remotes (--json and human-readable) — must redact embedded token!
	stdout.Reset()
	stderr.Reset()
	code = runGitCommand([]string{"remotes", repoDir, "--json"}, &stdout, &stderr, dataDir)
	assertNoSecretLeak("remotes --json", stdout.String(), stderr.String())
	if code != 0 {
		t.Fatalf("git remotes --json failed (code=%d): %q", code, stderr.String())
	}
	var remotesOut gitRemotesOutput
	if err := json.Unmarshal(stdout.Bytes(), &remotesOut); err != nil {
		t.Fatalf("unmarshal remotes output: %v\nraw:\n%s", err, stdout.String())
	}
	if remotesOut.Count != 1 || remotesOut.Remotes[0].Name != "origin" {
		t.Fatalf("unexpected remotes: %+v", remotesOut)
	}
	if strings.Contains(remotesOut.Remotes[0].FetchURL, embeddedSecret) {
		t.Fatalf("remotes FetchURL leaked secret: %q", remotesOut.Remotes[0].FetchURL)
	}

	stdout.Reset()
	stderr.Reset()
	code = runGitCommand([]string{"remotes", repoDir}, &stdout, &stderr, dataDir)
	assertNoSecretLeak("remotes text", stdout.String(), stderr.String())
	if code != 0 || !strings.Contains(stdout.String(), "origin") {
		t.Fatalf("git remotes text failed (code=%d): stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	// 3. status on clean repo
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"status", repoDir, "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git status clean failed (code=%d): %q", code, stderr.String())
	}
	var cleanStatus gitops.WorkingTreeStatus
	if err := json.Unmarshal(stdout.Bytes(), &cleanStatus); err != nil {
		t.Fatalf("unmarshal clean status: %v", err)
	}
	if !cleanStatus.IsGitRepo || cleanStatus.Branch != "main" || !cleanStatus.Clean {
		t.Fatalf("unexpected clean status: %+v", cleanStatus)
	}

	// 4. Create untracked files -> status -> stage single -> unstage single -> stage --all -> commit
	gitClientTestWriteFile(t, repoDir, "alpha.txt", "alpha line 1\n")
	gitClientTestWriteFile(t, repoDir, "beta.txt", "beta line 1\n")

	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"status", repoDir}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git status text failed (code=%d): %q", code, stderr.String())
	}
	for _, want := range []string{"main", "alpha.txt", "beta.txt", "Untracked"} {
		if !strings.Contains(stdout.String(), want) {
			t.Fatalf("git status text missing %q:\n%s", want, stdout.String())
		}
	}

	// Stage single file
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"stage", repoDir, "alpha.txt", "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git stage alpha.txt failed (code=%d): stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	var stageRes gitops.ActionResult
	if err := json.Unmarshal(stdout.Bytes(), &stageRes); err != nil || !stageRes.Success {
		t.Fatalf("unexpected stage result: err=%v res=%+v", err, stageRes)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"status", repoDir, "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("status after stage failed: %q", stderr.String())
	}
	var afterStage gitops.WorkingTreeStatus
	if err := json.Unmarshal(stdout.Bytes(), &afterStage); err != nil {
		t.Fatalf("unmarshal status after stage: %v", err)
	}
	if len(afterStage.Staged) != 1 || afterStage.Staged[0].Path != "alpha.txt" {
		t.Fatalf("expected alpha.txt staged, got staged=%+v untracked=%+v", afterStage.Staged, afterStage.Untracked)
	}

	// Unstage single file
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"unstage", repoDir, "alpha.txt", "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git unstage alpha.txt failed (code=%d): %q", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"status", repoDir, "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("status after unstage failed: %q", stderr.String())
	}
	var afterUnstage gitops.WorkingTreeStatus
	if err := json.Unmarshal(stdout.Bytes(), &afterUnstage); err != nil {
		t.Fatalf("unmarshal status after unstage: %v", err)
	}
	if len(afterUnstage.Staged) != 0 {
		t.Fatalf("expected 0 staged files after unstage, got %+v", afterUnstage.Staged)
	}

	// Stage --all
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"stage", repoDir, "--all"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git stage --all failed (code=%d): %q", code, stderr.String())
	}

	// Commit
	stdout.Reset()
	stderr.Reset()
	code = runGitCommand([]string{
		"commit", repoDir,
		"-m", "feat: add alpha and beta",
		"--body", "Added two sample files for CLI test",
		"--json",
	}, &stdout, &stderr, dataDir)
	if code != 0 {
		t.Fatalf("git commit failed (code=%d): stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	var commitRes gitops.CommitResult
	if err := json.Unmarshal(stdout.Bytes(), &commitRes); err != nil {
		t.Fatalf("unmarshal commit result: %v\nraw:\n%s", err, stdout.String())
	}
	if !commitRes.OK || commitRes.SHA == "" || commitRes.Subject != "feat: add alpha and beta" {
		t.Fatalf("unexpected commit result: %+v", commitRes)
	}

	// 5. log (--json, filtered --query / --author, and human-readable)
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"log", repoDir, "--limit", "10", "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git log --json failed (code=%d): %q", code, stderr.String())
	}
	var logOut gitLogOutput
	if err := json.Unmarshal(stdout.Bytes(), &logOut); err != nil {
		t.Fatalf("unmarshal log output: %v", err)
	}
	if logOut.Count < 2 || logOut.Commits[0].Subject != "feat: add alpha and beta" {
		t.Fatalf("unexpected log output: %+v", logOut)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"log", repoDir, "--query", "alpha", "--author", "Zenit CLI Test", "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("filtered git log failed (code=%d): %q", code, stderr.String())
	}
	var filteredLog gitLogOutput
	if err := json.Unmarshal(stdout.Bytes(), &filteredLog); err != nil {
		t.Fatalf("unmarshal filtered log: %v", err)
	}
	if filteredLog.Count != 1 || filteredLog.Commits[0].Hash != commitRes.SHA {
		t.Fatalf("unexpected filtered log: %+v", filteredLog)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"log", repoDir, "--limit", "5"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git log text failed (code=%d): %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "feat: add alpha and beta") {
		t.Fatalf("git log text missing commit subject:\n%s", stdout.String())
	}

	// 6. show (--json and human-readable)
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"show", commitRes.SHA, repoDir, "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git show --json failed (code=%d): %q", code, stderr.String())
	}
	var detail gitops.CommitDetail
	if err := json.Unmarshal(stdout.Bytes(), &detail); err != nil {
		t.Fatalf("unmarshal show detail: %v\nraw:\n%s", err, stdout.String())
	}
	if detail.Commit.Hash != commitRes.SHA || len(detail.Files) != 2 || !strings.Contains(detail.Diff, "alpha line 1") {
		t.Fatalf("unexpected show detail: hash=%s files=%+v", detail.Commit.Hash, detail.Files)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"show", commitRes.SHA, repoDir}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git show text failed (code=%d): %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "alpha.txt") || !strings.Contains(stdout.String(), "feat: add alpha and beta") {
		t.Fatalf("git show text missing expected details:\n%s", stdout.String())
	}

	// 7. branches + merge + cherry-pick + revert + rebase
	gitClientTestRunGit(t, repoDir, "checkout", "-b", "feature/cli")
	gitClientTestWriteFile(t, repoDir, "feature.txt", "feature branch line\n")
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"commit", repoDir, "-m", "feat: feature branch work", "--all"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git commit --all on feature branch failed (code=%d): %q", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"branches", repoDir, "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git branches --json failed (code=%d): %q", code, stderr.String())
	}
	var branchesOut gitBranchesOutput
	if err := json.Unmarshal(stdout.Bytes(), &branchesOut); err != nil {
		t.Fatalf("unmarshal branches: %v", err)
	}
	foundMain, foundFeatureCurrent := false, false
	for _, b := range branchesOut.Branches {
		if !b.Remote && b.Name == "main" {
			foundMain = true
		}
		if !b.Remote && b.Name == "feature/cli" && b.Current {
			foundFeatureCurrent = true
		}
	}
	if !foundMain || !foundFeatureCurrent {
		t.Fatalf("expected main and current feature/cli in branches, got %+v", branchesOut.Branches)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"branches", repoDir}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git branches text failed (code=%d): %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "* feature/cli") {
		t.Fatalf("git branches text missing current marker:\n%s", stdout.String())
	}

	// Merge feature/cli into main with --no-ff
	gitClientTestRunGit(t, repoDir, "checkout", "main")
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"merge", "feature/cli", repoDir, "--no-ff", "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git merge --no-ff failed (code=%d): stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	var mergeRes gitops.ActionResult
	if err := json.Unmarshal(stdout.Bytes(), &mergeRes); err != nil || !mergeRes.Success {
		t.Fatalf("unexpected merge result: err=%v res=%+v", err, mergeRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "feature.txt")); err != nil {
		t.Fatalf("expected feature.txt after merge: %v", err)
	}

	// Cherry-pick & revert
	gitClientTestRunGit(t, repoDir, "checkout", "-b", "hotfix/pick")
	gitClientTestWriteFile(t, repoDir, "hotfix.txt", "urgent fix\n")
	gitClientTestRunGit(t, repoDir, "add", "hotfix.txt")
	gitClientTestRunGit(t, repoDir, "commit", "-m", "fix: hotfix commit")
	hotfixSHA := gitClientTestRunGit(t, repoDir, "rev-parse", "HEAD")

	gitClientTestRunGit(t, repoDir, "checkout", "main")
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"cherry-pick", hotfixSHA, repoDir, "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git cherry-pick failed (code=%d): stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	if _, err := os.Stat(filepath.Join(repoDir, "hotfix.txt")); err != nil {
		t.Fatalf("expected hotfix.txt after cherry-pick: %v", err)
	}

	pickedSHA := gitClientTestRunGit(t, repoDir, "rev-parse", "HEAD")
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"revert", pickedSHA, repoDir, "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git revert failed (code=%d): stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	if _, err := os.Stat(filepath.Join(repoDir, "hotfix.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected hotfix.txt to be removed after revert, stat err=%v", err)
	}

	// Rebase a topic branch onto main
	gitClientTestRunGit(t, repoDir, "checkout", "-b", "topic/rebase", "HEAD~1")
	gitClientTestWriteFile(t, repoDir, "topic.txt", "topic line\n")
	gitClientTestRunGit(t, repoDir, "add", "topic.txt")
	gitClientTestRunGit(t, repoDir, "commit", "-m", "feat: topic branch work")
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"rebase", "main", repoDir, "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git rebase failed (code=%d): stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	gitClientTestRunGit(t, repoDir, "checkout", "main")

	// 8. stash save (--untracked), list, apply, drop, pop
	gitClientTestWriteFile(t, repoDir, "alpha.txt", "alpha line 1\nalpha stashed edit\n")
	gitClientTestWriteFile(t, repoDir, "untracked_stash.txt", "untracked stash content\n")

	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"stash", "save", "wip cli stash", repoDir, "--untracked", "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git stash save failed (code=%d): stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	if _, err := os.Stat(filepath.Join(repoDir, "untracked_stash.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected untracked_stash.txt to be stashed away, stat err=%v", err)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"stash", "list", repoDir, "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git stash list --json failed (code=%d): %q", code, stderr.String())
	}
	var stashList gitStashListOutput
	if err := json.Unmarshal(stdout.Bytes(), &stashList); err != nil {
		t.Fatalf("unmarshal stash list: %v", err)
	}
	if stashList.Count != 1 || !strings.Contains(stashList.Stashes[0].Message, "wip cli stash") {
		t.Fatalf("unexpected stash list: %+v", stashList)
	}

	// Human-readable stash list (default action when given repo path)
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"stash", repoDir}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git stash [path] failed (code=%d): %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "wip cli stash") {
		t.Fatalf("git stash text missing message:\n%s", stdout.String())
	}

	// Apply stash@{0}
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"stash", "apply", "stash@{0}", repoDir, "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git stash apply failed (code=%d): stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	if _, err := os.Stat(filepath.Join(repoDir, "untracked_stash.txt")); err != nil {
		t.Fatalf("expected untracked_stash.txt to be restored after apply: %v", err)
	}

	// Clean working tree and drop stash@{0}
	gitClientTestRunGit(t, repoDir, "checkout", "--", "alpha.txt")
	_ = os.Remove(filepath.Join(repoDir, "untracked_stash.txt"))
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"stash", "drop", "stash@{0}", repoDir, "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git stash drop failed (code=%d): stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}

	// Save and pop
	gitClientTestWriteFile(t, repoDir, "alpha.txt", "alpha line 1\npop me back\n")
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"stash", "save", "wip pop", repoDir}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git stash save for pop failed (code=%d): %q", code, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runGitCommand([]string{"stash", "pop", repoDir, "--json"}, &stdout, &stderr, dataDir); code != 0 {
		t.Fatalf("git stash pop failed (code=%d): stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	rawAlpha, err := os.ReadFile(filepath.Join(repoDir, "alpha.txt"))
	if err != nil || !strings.Contains(string(rawAlpha), "pop me back") {
		t.Fatalf("expected alpha.txt to contain popped edit, got %q (err=%v)", string(rawAlpha), err)
	}
}

func TestGitClientCommands_EndToEndClone(t *testing.T) {
	execPath := gitClientTestRunGit(t, t.TempDir(), "--exec-path")
	backendPath := filepath.Join(execPath, "git-http-backend")
	if _, err := os.Stat(backendPath); err != nil {
		t.Skipf("git-http-backend not available at %s: %v", backendPath, err)
	}

	const rawToken = "glpat-cli-clone-secret-987654321"

	// Seed a bare repository with main + develop branches under projectRoot/org/demo.git
	projectRoot := t.TempDir()
	bareDir := filepath.Join(projectRoot, "org", "demo.git")
	if err := os.MkdirAll(bareDir, 0o755); err != nil {
		t.Fatalf("mkdir bareDir: %v", err)
	}
	gitClientTestRunGit(t, bareDir, "init", "--bare", "--initial-branch=main")
	gitClientTestRunGit(t, bareDir, "config", "http.receivepack", "true")

	seedDir := filepath.Join(t.TempDir(), "seed")
	gitClientTestRunGit(t, filepath.Dir(seedDir), "clone", bareDir, seedDir)
	gitClientTestRunGit(t, seedDir, "config", "user.name", "Zenit Seed")
	gitClientTestRunGit(t, seedDir, "config", "user.email", "seed@zenit.local")
	gitClientTestRunGit(t, seedDir, "checkout", "-B", "main")
	gitClientTestWriteFile(t, seedDir, "README.md", "# Demo\n")
	gitClientTestRunGit(t, seedDir, "add", ".")
	gitClientTestRunGit(t, seedDir, "commit", "-m", "chore: init")
	gitClientTestWriteFile(t, seedDir, "second.txt", "second\n")
	gitClientTestRunGit(t, seedDir, "add", ".")
	gitClientTestRunGit(t, seedDir, "commit", "-m", "feat: second")
	gitClientTestRunGit(t, seedDir, "push", "-u", "origin", "main")

	gitClientTestRunGit(t, seedDir, "checkout", "-b", "develop")
	gitClientTestWriteFile(t, seedDir, "develop.txt", "develop branch\n")
	gitClientTestRunGit(t, seedDir, "add", ".")
	gitClientTestRunGit(t, seedDir, "commit", "-m", "feat: develop")
	gitClientTestRunGit(t, seedDir, "push", "-u", "origin", "develop")

	gitClientTestRunGit(t, bareDir, "symbolic-ref", "HEAD", "refs/heads/main")
	gitClientTestRunGit(t, bareDir, "update-server-info")

	var (
		mu          sync.Mutex
		authHeaders []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		authHeaders = append(authHeaders, r.Header.Get("Authorization"))
		mu.Unlock()

		h := &cgi.Handler{
			Path: backendPath,
			Env: []string{
				"GIT_PROJECT_ROOT=" + projectRoot,
				"GIT_HTTP_EXPORT_ALL=1",
				"REMOTE_USER=zenit-cli-test",
			},
		}
		h.ServeHTTP(w, r)
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	svc, err := gitforge.NewService(dataDir)
	if err != nil {
		t.Fatalf("gitforge.NewService: %v", err)
	}
	inst, err := svc.Store().Add(gitforge.InstanceConfig{
		Name:      "Local Mock GitLab",
		Provider:  gitforge.ProviderGitLab,
		BaseURL:   srv.URL,
		Token:     rawToken,
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("add forge instance: %v", err)
	}

	targetParent := t.TempDir()
	cloneURL := srv.URL + "/org/demo.git"

	// 1. Clone with --folder, --branch, --depth, --instance, --json
	var stdout, stderr bytes.Buffer
	code := runGitCommand([]string{
		"clone", cloneURL, targetParent,
		"--folder", "custom-demo",
		"--branch", "develop",
		"--depth", "1",
		"--instance", inst.ID,
		"--json",
	}, &stdout, &stderr, dataDir)
	if strings.Contains(stdout.String(), rawToken) || strings.Contains(stderr.String(), rawToken) {
		t.Fatalf("git clone --json leaked raw token!\nstdout:\n%s\nstderr:\n%s", stdout.String(), stderr.String())
	}
	if code != 0 {
		t.Fatalf("git clone --json failed (code=%d): stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}

	var cloneRes gitforge.CloneResult
	if err := json.Unmarshal(stdout.Bytes(), &cloneRes); err != nil {
		t.Fatalf("unmarshal clone result: %v\nraw:\n%s", err, stdout.String())
	}
	wantPath := filepath.Join(targetParent, "custom-demo")
	if cloneRes.RepoPath != wantPath || cloneRes.Branch != "develop" {
		t.Fatalf("unexpected clone result: %+v (want repoPath=%s branch=develop)", cloneRes, wantPath)
	}
	if _, err := os.Stat(filepath.Join(wantPath, "develop.txt")); err != nil {
		t.Fatalf("expected develop.txt in cloned repo: %v", err)
	}

	// Verify no token persisted in .git/config
	gitCfg, err := os.ReadFile(filepath.Join(wantPath, ".git", "config"))
	if err != nil {
		t.Fatalf("read .git/config: %v", err)
	}
	if strings.Contains(string(gitCfg), rawToken) {
		t.Fatalf(".git/config persisted raw token!")
	}

	// Verify Authorization header was transmitted to Smart HTTP server
	mu.Lock()
	sawAuth := false
	for _, h := range authHeaders {
		if strings.HasPrefix(h, "Basic ") {
			sawAuth = true
			break
		}
	}
	mu.Unlock()
	if !sawAuth {
		t.Fatalf("expected Basic Authorization header to be sent during authenticated clone")
	}

	// 2. Human-readable clone into another folder
	stdout.Reset()
	stderr.Reset()
	code = runGitCommand([]string{
		"clone", cloneURL, targetParent,
		"--folder", "human-demo",
		"--instance", inst.ID,
	}, &stdout, &stderr, dataDir)
	if strings.Contains(stdout.String(), rawToken) || strings.Contains(stderr.String(), rawToken) {
		t.Fatalf("git clone text leaked raw token!")
	}
	if code != 0 {
		t.Fatalf("git clone text failed (code=%d): stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "human-demo") || !strings.Contains(stdout.String(), "Zenit Ops Git Clone") {
		t.Fatalf("unexpected human-readable clone output:\n%s", stdout.String())
	}
}
