package gitops

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func TestPorcelainV2Z_UnicodeSpacesRenamesConflictsDetached(t *testing.T) {
	ctx := context.Background()
	repo := chgTestInitRepo(t, true)

	// Seed tracked files including German Umlauts, spaces, and rename source.
	chgTestWriteFile(t, repo, "üäöß_Änderung.txt", "initial\n")
	chgTestWriteFile(t, repo, "alt ümlaut.txt", "rename payload\n")
	chgTestWriteFile(t, repo, "both file.txt", "v1\n")
	chgTestRunGit(t, repo, "add", "-A")
	chgTestRunGit(t, repo, "commit", "-m", "seed unicode files")

	// 1. Staged rename with Umlauts & spaces
	chgTestRunGit(t, repo, "mv", "alt ümlaut.txt", "neu ümlaut.txt")
	// 2. Unstaged modification of Umlaut file
	chgTestWriteFile(t, repo, "üäöß_Änderung.txt", "geändert\n")
	// 3. Simultaneous staged + unstaged edit on file with space
	chgTestWriteFile(t, repo, "both file.txt", "v2 staged\n")
	chgTestRunGit(t, repo, "add", "both file.txt")
	chgTestWriteFile(t, repo, "both file.txt", "v3 unstaged\n")
	// 4. Untracked file in subdir with spaces and Umlauts
	chgTestWriteFile(t, repo, "ordner mit leerzeichen/straße äöü.txt", "hallo welt\n")

	// Verify WorkingStatus (porcelain v2 -z)
	ws := WorkingStatus(ctx, repo)
	if !ws.IsGitRepo || ws.Clean || ws.Branch != "main" {
		t.Fatalf("unexpected WorkingStatus header: %+v", ws)
	}

	findByPath := func(list []FileChange, p string) (FileChange, bool) {
		for _, fc := range list {
			if fc.Path == p {
				return fc, true
			}
		}
		return FileChange{}, false
	}

	if fc, ok := findByPath(ws.Staged, "neu ümlaut.txt"); !ok || fc.OldPath != "alt ümlaut.txt" || fc.IndexStatus != "R" {
		t.Fatalf("expected staged rename alt ümlaut.txt -> neu ümlaut.txt, got %+v (all staged=%+v)", fc, ws.Staged)
	}
	if fc, ok := findByPath(ws.Unstaged, "üäöß_Änderung.txt"); !ok || fc.WorktreeStatus != "M" {
		t.Fatalf("expected unstaged Umlaut file, got %+v (all unstaged=%+v)", fc, ws.Unstaged)
	}
	if fc, ok := findByPath(ws.Files, "both file.txt"); !ok || !fc.Staged || !fc.Unstaged || fc.IndexStatus != "M" || fc.WorktreeStatus != "M" {
		t.Fatalf("expected simultaneous staged+unstaged both file.txt, got %+v", fc)
	}
	if fc, ok := findByPath(ws.Untracked, "ordner mit leerzeichen/straße äöü.txt"); !ok || !fc.Untracked {
		t.Fatalf("expected untracked Unicode+space file, got %+v (all untracked=%+v)", fc, ws.Untracked)
	}

	// Verify Status() uses the exact same porcelain v2 -z parser
	st := Status(ctx, repo)
	if !st.IsGitRepo || st.Clean || st.Branch != "main" {
		t.Fatalf("unexpected Status(): %+v", st)
	}
	if _, ok := findByPath(st.ChangedFiles, "ordner mit leerzeichen/straße äöü.txt"); !ok {
		t.Fatalf("Status() missing Unicode untracked file: %+v", st.ChangedFiles)
	}
	if fc, ok := findByPath(st.ChangedFiles, "neu ümlaut.txt"); !ok || fc.OldPath != "alt ümlaut.txt" {
		t.Fatalf("Status() missing rename OldPath: %+v", st.ChangedFiles)
	}

	// Detached HEAD test
	chgTestRunGit(t, repo, "reset", "--hard", "HEAD")
	chgTestRunGit(t, repo, "clean", "-fd")
	chgTestRunGit(t, repo, "checkout", "--detach", "HEAD")

	detWS := WorkingStatus(ctx, repo)
	if detWS.Branch != "HEAD" {
		t.Fatalf("expected WorkingStatus detached Branch='HEAD', got %q", detWS.Branch)
	}
	detSt := Status(ctx, repo)
	if detSt.Branch != "HEAD" {
		t.Fatalf("expected Status detached Branch='HEAD', got %q", detSt.Branch)
	}

	// Merge conflict test (real UU conflict)
	chgTestRunGit(t, repo, "checkout", "main")
	chgTestRunGit(t, repo, "checkout", "-b", "branch-conflict")
	chgTestWriteFile(t, repo, "üäöß_Änderung.txt", "branch version\n")
	chgTestRunGit(t, repo, "add", "üäöß_Änderung.txt")
	chgTestRunGit(t, repo, "commit", "-m", "branch edit")

	chgTestRunGit(t, repo, "checkout", "main")
	chgTestWriteFile(t, repo, "üäöß_Änderung.txt", "main version\n")
	chgTestRunGit(t, repo, "add", "üäöß_Änderung.txt")
	chgTestRunGit(t, repo, "commit", "-m", "main edit")

	_, _ = runGit(ctx, repo, "merge", "branch-conflict") // expected conflict
	confWS := WorkingStatus(ctx, repo)
	if confWS.InProgressOp != "merge" {
		t.Fatalf("expected InProgressOp='merge', got %q", confWS.InProgressOp)
	}
	if len(confWS.Conflicted) != 1 || confWS.Conflicted[0].Path != "üäöß_Änderung.txt" || !confWS.Conflicted[0].Conflicted {
		t.Fatalf("expected 1 conflicted Umlaut file, got %+v", confWS.Conflicted)
	}
}

func TestWIPCommit_ExcludesPipelineDoneFiles(t *testing.T) {
	ctx := context.Background()
	repo := chgTestInitRepo(t, true)

	chgTestWriteFile(t, repo, "feature.go", "package app\n")
	chgTestWriteFile(t, repo, "state/done_layer1.md", "done marker\n")

	res, err := WIPCommit(ctx, repo, "wip: checkpoint")
	if err != nil || !res.Success {
		t.Fatalf("WIPCommit failed: res=%+v err=%v", res, err)
	}

	committed := chgTestRunGit(t, repo, "show", "--pretty=", "--name-only", "HEAD")
	if !strings.Contains(committed, "feature.go") {
		t.Fatalf("expected feature.go in WIPCommit, got:\n%s", committed)
	}
	if strings.Contains(committed, "done_layer1.md") {
		t.Fatalf("state/done_layer1.md must NOT be committed by WIPCommit, got:\n%s", committed)
	}
}

func TestSanitizeURL_StripsCredentialsInStatusAndListRemotes(t *testing.T) {
	ctx := context.Background()
	repo := chgTestInitRepo(t, true)

	const secretURL = "https://oauth2:glpat_super_secret_token@git.example.com/org/app.git"
	chgTestRunGit(t, repo, "remote", "add", "origin", secretURL)
	chgTestRunGit(t, repo, "remote", "add", "backup", "ssh://deploy:mysshpass@git.example.com:2222/org/app.git")

	st := Status(ctx, repo)
	if strings.Contains(st.RemoteURL, "glpat_super_secret_token") || strings.Contains(st.RemoteURL, "oauth2") {
		t.Fatalf("Status().RemoteURL leaked credentials: %q", st.RemoteURL)
	}
	if st.RemoteURL != "https://git.example.com/org/app.git" {
		t.Fatalf("unexpected sanitized Status().RemoteURL: %q", st.RemoteURL)
	}

	remotes, err := ListRemotes(ctx, repo)
	if err != nil {
		t.Fatalf("ListRemotes: %v", err)
	}
	for _, r := range remotes {
		if strings.Contains(r.FetchURL, "glpat_super_secret_token") || strings.Contains(r.PushURL, "glpat_super_secret_token") ||
			strings.Contains(r.FetchURL, "mysshpass") || strings.Contains(r.PushURL, "mysshpass") {
			t.Fatalf("ListRemotes leaked credentials: %+v", r)
		}
	}
}

func TestRemoveWorktree_BlocksArbitraryPathOutsideManagedBase(t *testing.T) {
	ctx := context.Background()
	repo := chgTestInitRepo(t, true)

	// 1. Arbitrary directory completely outside any managed worktree base must NEVER be deleted.
	outsideDir := t.TempDir()
	precious := filepath.Join(outsideDir, "precious.txt")
	if err := os.WriteFile(precious, []byte("do not delete"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := RemoveWorktree(ctx, repo, outsideDir); err == nil {
		t.Fatalf("expected RemoveWorktree to refuse deleting arbitrary outside directory %q", outsideDir)
	}
	if _, err := os.Stat(precious); err != nil {
		t.Fatalf("precious file inside outsideDir was deleted: %v", err)
	}

	// 2. Main repository itself must NEVER be deleted.
	if err := RemoveWorktree(ctx, repo, repo); err == nil {
		t.Fatalf("expected RemoveWorktree to refuse deleting main repository")
	}
	if _, err := os.Stat(filepath.Join(repo, "README.md")); err != nil {
		t.Fatalf("main repo README.md was harmed: %v", err)
	}

	// 3. Managed worktree inside <repo>/.zenit-worktrees/stale-wt CAN be removed via fallback even if git metadata is missing.
	managedStale := filepath.Join(repo, ".zenit-worktrees", "stale-wt")
	if err := os.MkdirAll(managedStale, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(managedStale, "temp.txt"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := RemoveWorktree(ctx, repo, managedStale); err != nil {
		t.Fatalf("expected fallback cleanup inside .zenit-worktrees to succeed, got: %v", err)
	}
	if _, err := os.Stat(managedStale); !os.IsNotExist(err) {
		t.Fatalf("expected managedStale dir to be removed")
	}
}

func TestFlagInjectionRejected(t *testing.T) {
	ctx := context.Background()
	repo := chgTestInitRepo(t, true)

	if _, err := CommitsSince(ctx, repo, "--exec=sh", 10); err == nil {
		t.Fatalf("expected CommitsSince to reject leading '-' sinceTag")
	}
	if _, err := EnsureFeatureBranch(ctx, repo, "--orphan", "demo"); err == nil {
		t.Fatalf("expected EnsureFeatureBranch to reject leading '-' prefix")
	}
	if _, err := EnsureWorktree(ctx, repo, t.TempDir(), "--track", "demo"); err == nil {
		t.Fatalf("expected EnsureWorktree to reject leading '-' branchPrefix")
	}
	if _, err := EnsureWorktree(ctx, repo, "-evil-dir", "feat/", "demo"); err == nil {
		t.Fatalf("expected EnsureWorktree to reject leading '-' worktreeBaseDir")
	}
	review := InspectReviewDiff(ctx, repo, "--output=/tmp/pwn")
	if review.Error == "" {
		t.Fatalf("expected InspectReviewDiff to reject leading '-' baseBranch")
	}
}

func TestPerRepoWriteLock_ConcurrentMutations(t *testing.T) {
	ctx := context.Background()
	repo := chgTestInitRepo(t, true)

	const workers = 6
	var wg sync.WaitGroup
	errs := make(chan error, workers)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			fname := fmt.Sprintf("worker_%d.txt", idx)
			if err := os.WriteFile(filepath.Join(repo, fname), []byte(fmt.Sprintf("data %d\n", idx)), 0o644); err != nil {
				errs <- err
				return
			}
			if _, err := StageFiles(ctx, repo, []string{fname}, false); err != nil {
				errs <- fmt.Errorf("stage %s: %w", fname, err)
				return
			}
			if _, err := Commit(ctx, repo, CommitRequest{Message: fmt.Sprintf("commit %d", idx)}); err != nil {
				// Another goroutine may have already committed staged files if it ran Commit in between;
				// what must NEVER happen is a .git/index.lock collision.
				if strings.Contains(strings.ToLower(err.Error()), "index.lock") {
					errs <- fmt.Errorf("index.lock collision on worker %d: %w", idx, err)
				}
			}
		}(i)
	}
	wg.Wait()
	close(errs)

	for err := range errs {
		t.Fatal(err)
	}
}

func TestLimitedBuffer_TruncateUTF8_And_BuildGitEnv(t *testing.T) {
	lb := NewLimitedBuffer(10)
	n, err := lb.Write([]byte("0123456789abcdef"))
	if err != nil || n != 16 {
		t.Fatalf("unexpected LimitedBuffer.Write: n=%d err=%v", n, err)
	}
	if !lb.Truncated() || lb.String() != "0123456789" {
		t.Fatalf("unexpected LimitedBuffer state: truncated=%v val=%q", lb.Truncated(), lb.String())
	}

	// UTF-8 safe truncation on Umlauts and 4-byte emoji
	sample := "Änderung 🚀 für Übersicht"
	for max := 1; max <= len(sample)+2; max++ {
		got := TruncateUTF8(sample, max)
		if len(got) > max || !utf8.ValidString(got) {
			t.Fatalf("TruncateUTF8(%d) invalid: %q", max, got)
		}
		gotTail := TruncateUTF8Tail(sample, max)
		if len(gotTail) > max || !utf8.ValidString(gotTail) {
			t.Fatalf("TruncateUTF8Tail(%d) invalid: %q", max, gotTail)
		}
	}

	// buildGitEnv strips inherited GIT_CONFIG_* cleanly and adds BatchMode=yes
	base := []string{
		"PATH=/usr/bin",
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=http.extraHeader",
		"GIT_CONFIG_VALUE_0=stale",
		"GIT_SSH_COMMAND=ssh -i /tmp/id_ed25519",
	}
	env := buildGitEnv(base, nil, []GitConfigKV{
		{Key: "credential.helper", Value: ""},
		{Key: "http.https://example.com/.extraHeader", Value: "Authorization: Basic abc"},
	})

	envMap := make(map[string]string)
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		envMap[k] = v
	}
	if envMap["GIT_TERMINAL_PROMPT"] != "0" || envMap["GCM_INTERACTIVE"] != "never" || envMap["LC_ALL"] != "C" || envMap["LANGUAGE"] != "C" {
		t.Fatalf("missing mandatory git env vars: %+v", envMap)
	}
	if envMap["GIT_SSH_COMMAND"] != "ssh -i /tmp/id_ed25519 -o BatchMode=yes" {
		t.Fatalf("unexpected GIT_SSH_COMMAND: %q", envMap["GIT_SSH_COMMAND"])
	}
	if envMap["GIT_CONFIG_COUNT"] != "2" || envMap["GIT_CONFIG_KEY_0"] != "credential.helper" || envMap["GIT_CONFIG_VALUE_0"] != "" {
		t.Fatalf("unexpected GIT_CONFIG injection: %+v", envMap)
	}
	if envMap["GIT_CONFIG_KEY_1"] != "http.https://example.com/.extraHeader" {
		t.Fatalf("unexpected GIT_CONFIG_KEY_1: %q", envMap["GIT_CONFIG_KEY_1"])
	}
}
