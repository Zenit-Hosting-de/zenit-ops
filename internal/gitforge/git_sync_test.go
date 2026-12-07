package gitforge

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func syncTestRunGit(t *testing.T, dir string, args ...string) string {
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
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func syncTestConfigIdentity(t *testing.T, dir string) {
	t.Helper()
	syncTestRunGit(t, dir, "config", "user.name", "Zenit Sync Test")
	syncTestRunGit(t, dir, "config", "user.email", "sync-test@example.com")
}

func syncTestWriteFile(t *testing.T, dir, relPath, content string) {
	t.Helper()
	full := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func syncTestInitBareAndClones(t *testing.T) (bareDir, cloneA, cloneB string) {
	t.Helper()
	root := t.TempDir()
	bareDir = filepath.Join(root, "remote.git")
	if err := os.MkdirAll(bareDir, 0o755); err != nil {
		t.Fatalf("mkdir bareDir: %v", err)
	}
	syncTestRunGit(t, bareDir, "init", "--bare", "--initial-branch=main")

	cloneA = filepath.Join(root, "clone-a")
	syncTestRunGit(t, root, "clone", bareDir, cloneA)
	syncTestConfigIdentity(t, cloneA)
	syncTestRunGit(t, cloneA, "checkout", "-B", "main")
	syncTestWriteFile(t, cloneA, "README.md", "# Sync Test Repo\n")
	syncTestRunGit(t, cloneA, "add", "README.md")
	syncTestRunGit(t, cloneA, "commit", "-m", "chore: initial commit")
	syncTestRunGit(t, cloneA, "push", "-u", "origin", "main")
	syncTestRunGit(t, bareDir, "symbolic-ref", "HEAD", "refs/heads/main")

	cloneB = filepath.Join(root, "clone-b")
	syncTestRunGit(t, root, "clone", bareDir, cloneB)
	syncTestConfigIdentity(t, cloneB)
	return bareDir, cloneA, cloneB
}

func TestSyncBuildAuthArgsAndTransientHTTPSURL(t *testing.T) {
	ghToken := "ghp_unit_test_secret_12345"
	ghCfg, err := buildGitHTTPAuthConfig(InstanceConfig{
		Provider:           ProviderGitHub,
		BaseURL:            "https://github.com",
		Token:              ghToken,
		InsecureSkipVerify: true,
	}, "https://github.com/acme/ops.git")
	if err != nil {
		t.Fatalf("buildGitHTTPAuthConfig GitHub failed: %v", err)
	}

	wantGHHeader := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+ghToken))
	if len(ghCfg) != 3 ||
		ghCfg[0].Key != "credential.helper" || ghCfg[0].Value != "" ||
		ghCfg[1].Key != "http.https://github.com/.extraHeader" || ghCfg[1].Value != wantGHHeader ||
		ghCfg[2].Key != "http.https://github.com/.sslVerify" || ghCfg[2].Value != "false" {
		t.Fatalf("unexpected GitHub auth config: %#v", ghCfg)
	}

	glToken := "glpat_unit_test_secret_67890"
	glCfg, err := buildGitHTTPAuthConfig(InstanceConfig{
		Provider: ProviderGitLab,
		BaseURL:  "https://git.example.com",
		Token:    glToken,
	}, "https://git.example.com/zenit/core/api.git")
	if err != nil {
		t.Fatalf("buildGitHTTPAuthConfig GitLab failed: %v", err)
	}

	wantGLHeader := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("oauth2:"+glToken))
	if len(glCfg) != 2 ||
		glCfg[0].Key != "credential.helper" || glCfg[0].Value != "" ||
		glCfg[1].Key != "http.https://git.example.com/.extraHeader" || glCfg[1].Value != wantGLHeader {
		t.Fatalf("unexpected GitLab auth config: %#v", glCfg)
	}

	tlsOnlyCfg, err := buildGitHTTPAuthConfig(InstanceConfig{
		Provider:           ProviderGitLab,
		BaseURL:            "https://git.internal.local",
		InsecureSkipVerify: true,
	}, "https://git.internal.local/team/repo.git")
	if err != nil || len(tlsOnlyCfg) != 1 || tlsOnlyCfg[0].Key != "http.https://git.internal.local/.sslVerify" || tlsOnlyCfg[0].Value != "false" {
		t.Fatalf("unexpected TLS-only auth config: %#v (err=%v)", tlsOnlyCfg, err)
	}

	if sshCfg, err := buildGitHTTPAuthConfig(InstanceConfig{
		Provider: ProviderGitLab,
		BaseURL:  "https://git.example.com",
		Token:    glToken,
	}, "git@git.example.com:zenit/core/api.git"); err != nil || len(sshCfg) != 0 {
		t.Fatalf("expected nil auth config for SSH URL, got %#v (err=%v)", sshCfg, err)
	}

	// Transient HTTPS URL derivation
	if got := buildTransientHTTPSURL(InstanceConfig{
		Provider: ProviderGitLab,
		BaseURL:  "https://git.example.com/",
	}, "zenit/core/api"); got != "https://git.example.com/zenit/core/api.git" {
		t.Fatalf("unexpected transient GitLab HTTPS URL: %q", got)
	}
	if got := buildTransientHTTPSURL(InstanceConfig{
		Provider: ProviderGitHub,
		BaseURL:  "https://github.com",
	}, "Zenit-Hosting-de/zenit-ops.git"); got != "https://github.com/Zenit-Hosting-de/zenit-ops.git" {
		t.Fatalf("unexpected transient GitHub HTTPS URL: %q", got)
	}

	// AuthMode matrix
	if m := syncDetermineAuthMode("https://github.com/a/b.git", true); m != "pat-https" {
		t.Fatalf("expected pat-https, got %q", m)
	}
	if m := syncDetermineAuthMode("git@github.com:a/b.git", true); m != "pat-https-fallback" {
		t.Fatalf("expected pat-https-fallback, got %q", m)
	}
	if m := syncDetermineAuthMode("git@github.com:a/b.git", false); m != "ssh" {
		t.Fatalf("expected ssh, got %q", m)
	}
	if m := syncDetermineAuthMode("https://github.com/a/b.git", false); m != "anonymous" {
		t.Fatalf("expected anonymous, got %q", m)
	}

	// Ref/remote injection validation
	for _, bad := range []string{"", "-evil", "--upload-pack=sh", "feat bad", "a..b", "foo\nbar", "bad.lock"} {
		if err := syncValidateBranchName(bad); err == nil {
			t.Fatalf("expected syncValidateBranchName(%q) to fail", bad)
		}
	}
	for _, good := range []string{"main", "feature/git-sync", "release/v1.2.3"} {
		if err := syncValidateBranchName(good); err != nil {
			t.Fatalf("expected syncValidateBranchName(%q) to pass, got %v", good, err)
		}
	}
	if err := syncValidateRemoteName("-origin"); err == nil {
		t.Fatalf("expected leading '-' remote name to be rejected")
	}
	if err := syncValidateStartPoint("--orphan"); err == nil {
		t.Fatalf("expected leading '-' startPoint to be rejected")
	}
	if err := syncValidateStartPoint("HEAD~1"); err != nil {
		t.Fatalf("expected valid startPoint HEAD~1 to pass, got %v", err)
	}
}

func TestSyncLocalRepo_StatusSwitchPushPullFetch(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	bareDir, cloneA, cloneB := syncTestInitBareAndClones(t)

	// Create version tags and a dirty file to inspect SyncStatus
	syncTestRunGit(t, cloneA, "tag", "v1.2.0")
	syncTestRunGit(t, cloneA, "tag", "v1.10.0")
	syncTestWriteFile(t, cloneA, "notes.txt", "pending change\n")

	status, err := svc.SyncStatus(ctx, cloneA, "")
	if err != nil {
		t.Fatalf("SyncStatus: %v", err)
	}
	if !status.IsGitRepo || status.Branch != "main" {
		t.Fatalf("unexpected git status: isGitRepo=%v branch=%q", status.IsGitRepo, status.Branch)
	}
	if status.Upstream != "origin/main" {
		t.Fatalf("expected upstream origin/main, got %q", status.Upstream)
	}
	if status.Clean || status.DirtyCount != 1 {
		t.Fatalf("expected dirty worktree with 1 change, got clean=%v dirtyCount=%d", status.Clean, status.DirtyCount)
	}
	if status.RemoteName != "origin" || status.RemoteURL != bareDir {
		t.Fatalf("unexpected remote: name=%q url=%q", status.RemoteName, status.RemoteURL)
	}
	if status.AuthMode != "anonymous" {
		t.Fatalf("expected anonymous authMode for local bare remote, got %q", status.AuthMode)
	}
	if !slices.Contains(status.LocalBranches, "main") {
		t.Fatalf("expected main in LocalBranches, got %#v", status.LocalBranches)
	}
	if status.LatestTag != "v1.10.0" {
		t.Fatalf("expected LatestTag v1.10.0 (sorted by -v:refname), got %q (tags=%#v)", status.LatestTag, status.LocalTags)
	}

	// Clean up untracked file before branch switching
	_ = os.Remove(filepath.Join(cloneA, "notes.txt"))

	// SwitchBranch: create new branch from HEAD
	swCreate, err := svc.SwitchBranch(ctx, cloneA, SwitchBranchRequest{
		Branch:     "feat/sync-engine",
		Create:     true,
		StartPoint: "main",
	})
	if err != nil || !swCreate.OK {
		t.Fatalf("SwitchBranch create failed: res=%+v err=%v", swCreate, err)
	}
	if swCreate.Operation != "switch_branch" || swCreate.Branch != "feat/sync-engine" || swCreate.CommitSHA == "" {
		t.Fatalf("unexpected SwitchBranch create result: %+v", swCreate)
	}

	// Push with CommitMessage + state/done_*.md exclusion + SetUpstream + PushTags
	syncTestWriteFile(t, cloneA, "feature.txt", "feature content\n")
	syncTestWriteFile(t, cloneA, "state/done_task1.md", "ephemeral marker\n")
	syncTestRunGit(t, cloneA, "tag", "v1.11.0")

	pushRes, err := svc.Push(ctx, cloneA, GitPushRequest{
		CommitMessage: "feat: add feature file",
		SetUpstream:   true,
		PushTags:      true,
	})
	if err != nil || !pushRes.OK {
		t.Fatalf("Push failed: res=%+v err=%v", pushRes, err)
	}
	if pushRes.Operation != "push" || pushRes.Branch != "feat/sync-engine" || pushRes.Remote != "origin" || pushRes.CommitSHA == "" {
		t.Fatalf("unexpected Push result: %+v", pushRes)
	}

	// Verify state/done_task1.md was NOT committed
	committedFiles := syncTestRunGit(t, cloneA, "show", "--pretty=", "--name-only", "HEAD")
	if !strings.Contains(committedFiles, "feature.txt") {
		t.Fatalf("expected feature.txt in commit, got:\n%s", committedFiles)
	}
	if strings.Contains(committedFiles, "state/done_task1.md") {
		t.Fatalf("expected state/done_task1.md to be unstaged and excluded from commit, got:\n%s", committedFiles)
	}

	// Verify tag v1.11.0 and branch feat/sync-engine arrived on bare remote
	remoteTags := syncTestRunGit(t, bareDir, "tag")
	if !strings.Contains(remoteTags, "v1.11.0") {
		t.Fatalf("expected tag v1.11.0 on bare remote, got:\n%s", remoteTags)
	}
	remoteBranches := syncTestRunGit(t, bareDir, "branch")
	if !strings.Contains(remoteBranches, "feat/sync-engine") {
		t.Fatalf("expected branch feat/sync-engine on bare remote, got:\n%s", remoteBranches)
	}

	// Verify upstream was set by SetUpstream=true
	featStatus, err := svc.SyncStatus(ctx, cloneA, "")
	if err != nil {
		t.Fatalf("SyncStatus on feature branch: %v", err)
	}
	if featStatus.Upstream != "origin/feat/sync-engine" {
		t.Fatalf("expected upstream origin/feat/sync-engine, got %q", featStatus.Upstream)
	}

	// Remove untracked marker and switch back to main
	_ = os.RemoveAll(filepath.Join(cloneA, "state"))
	swMain, err := svc.SwitchBranch(ctx, cloneA, SwitchBranchRequest{Branch: "main"})
	if err != nil || !swMain.OK || swMain.Branch != "main" {
		t.Fatalf("SwitchBranch back to main failed: res=%+v err=%v", swMain, err)
	}

	// Push a commit + temporary branch + new tag from cloneB
	syncTestWriteFile(t, cloneB, "from_b.txt", "commit from cloneB\n")
	syncTestRunGit(t, cloneB, "add", "from_b.txt")
	syncTestRunGit(t, cloneB, "commit", "-m", "feat: commit from cloneB")
	syncTestRunGit(t, cloneB, "push", "origin", "main")
	syncTestRunGit(t, cloneB, "checkout", "-b", "remote-only-branch")
	syncTestRunGit(t, cloneB, "push", "origin", "remote-only-branch")
	syncTestRunGit(t, cloneB, "tag", "v2.0.0")
	syncTestRunGit(t, cloneB, "push", "origin", "v2.0.0")

	// Fetch with Tags + Prune on cloneA
	fetchRes, err := svc.Fetch(ctx, cloneA, GitFetchRequest{Tags: true, Prune: true})
	if err != nil || !fetchRes.OK {
		t.Fatalf("Fetch failed: res=%+v err=%v", fetchRes, err)
	}
	if fetchRes.Operation != "fetch" || fetchRes.Remote != "origin" {
		t.Fatalf("unexpected Fetch result: %+v", fetchRes)
	}

	// Verify Behind count == 1 and v2.0.0 tag was fetched
	behindStatus, err := svc.SyncStatus(ctx, cloneA, "")
	if err != nil {
		t.Fatalf("SyncStatus after fetch: %v", err)
	}
	if behindStatus.Behind != 1 || behindStatus.Ahead != 0 {
		t.Fatalf("expected behind=1 ahead=0, got behind=%d ahead=%d", behindStatus.Behind, behindStatus.Ahead)
	}
	if !slices.Contains(behindStatus.LocalTags, "v2.0.0") {
		t.Fatalf("expected fetched tag v2.0.0 in LocalTags, got %#v", behindStatus.LocalTags)
	}

	// SwitchBranch to a remote-only branch (disable checkout.guess to explicitly test -t origin/<branch> fallback)
	syncTestRunGit(t, cloneA, "config", "checkout.guess", "false")
	swRemote, err := svc.SwitchBranch(ctx, cloneA, SwitchBranchRequest{Branch: "remote-only-branch"})
	if err != nil || !swRemote.OK || swRemote.Branch != "remote-only-branch" {
		t.Fatalf("SwitchBranch remote-only failed: res=%+v err=%v", swRemote, err)
	}
	if up := syncTestRunGit(t, cloneA, "rev-parse", "--abbrev-ref", "--symbolic-full-name", "@{u}"); up != "origin/remote-only-branch" {
		t.Fatalf("expected tracking upstream origin/remote-only-branch, got %q", up)
	}
	if _, err := svc.SwitchBranch(ctx, cloneA, SwitchBranchRequest{Branch: "main"}); err != nil {
		t.Fatalf("SwitchBranch back to main: %v", err)
	}

	// Delete remote-only-branch on remote and verify Fetch --prune removes refs/remotes/origin/remote-only-branch
	syncTestRunGit(t, cloneB, "push", "origin", "--delete", "remote-only-branch")
	if _, err := svc.Fetch(ctx, cloneA, GitFetchRequest{Prune: true}); err != nil {
		t.Fatalf("Fetch --prune failed: %v", err)
	}
	remoteRefsAfterPrune := syncTestRunGit(t, cloneA, "branch", "-r")
	if strings.Contains(remoteRefsAfterPrune, "origin/remote-only-branch") {
		t.Fatalf("expected origin/remote-only-branch to be pruned, got:\n%s", remoteRefsAfterPrune)
	}

	// Make a local commit on cloneA main so Pull --rebase must actually rebase
	syncTestWriteFile(t, cloneA, "from_a.txt", "commit from cloneA\n")
	syncTestRunGit(t, cloneA, "add", "from_a.txt")
	syncTestRunGit(t, cloneA, "commit", "-m", "feat: local commit on cloneA")

	aheadBehind, err := svc.SyncStatus(ctx, cloneA, "")
	if err != nil {
		t.Fatalf("SyncStatus diverged: %v", err)
	}
	if aheadBehind.Ahead != 1 || aheadBehind.Behind != 1 {
		t.Fatalf("expected ahead=1 behind=1, got ahead=%d behind=%d", aheadBehind.Ahead, aheadBehind.Behind)
	}

	pullRes, err := svc.Pull(ctx, cloneA, GitPullRequest{Rebase: true})
	if err != nil || !pullRes.OK {
		t.Fatalf("Pull --rebase failed: res=%+v err=%v", pullRes, err)
	}
	if pullRes.Operation != "pull" || pullRes.Branch != "main" || pullRes.CommitSHA == "" {
		t.Fatalf("unexpected Pull result: %+v", pullRes)
	}
	// Both files from cloneA and cloneB must exist after rebase with linear history
	if _, err := os.Stat(filepath.Join(cloneA, "from_a.txt")); err != nil {
		t.Fatalf("expected from_a.txt after rebase: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cloneA, "from_b.txt")); err != nil {
		t.Fatalf("expected from_b.txt after rebase: %v", err)
	}
	parents := syncTestRunGit(t, cloneA, "rev-list", "--parents", "-n", "1", "HEAD")
	if len(strings.Fields(parents)) != 2 {
		t.Fatalf("expected linear single-parent rebased commit, got parents line: %q", parents)
	}

	// Reject flag-injection inputs cleanly
	if _, err := svc.Pull(ctx, cloneA, GitPullRequest{Branch: "--rebase-merges"}); err == nil {
		t.Fatalf("expected Pull to reject branch starting with '-'")
	}
	if _, err := svc.Push(ctx, cloneA, GitPushRequest{Remote: "--delete"}); err == nil {
		t.Fatalf("expected Push to reject remote starting with '-'")
	}
	if _, err := svc.SwitchBranch(ctx, cloneA, SwitchBranchRequest{Branch: "-b"}); err == nil {
		t.Fatalf("expected SwitchBranch to reject branch starting with '-'")
	}
}

func TestSyncMockHTTPServer_AuthHeadersTLSFallbackAndSecretRedaction(t *testing.T) {
	ctx := context.Background()

	// Prepare a real bare repo served over dumb HTTP (git update-server-info) so real git fetch succeeds!
	bareRoot := t.TempDir()
	bareDir := filepath.Join(bareRoot, "served.git")
	if err := os.MkdirAll(bareDir, 0o755); err != nil {
		t.Fatalf("mkdir bareDir: %v", err)
	}
	syncTestRunGit(t, bareDir, "init", "--bare", "--initial-branch=main")

	seedDir := filepath.Join(bareRoot, "seed")
	syncTestRunGit(t, bareRoot, "clone", bareDir, seedDir)
	syncTestConfigIdentity(t, seedDir)
	syncTestRunGit(t, seedDir, "checkout", "-B", "main")
	syncTestWriteFile(t, seedDir, "hello.txt", "hello from mock http server\n")
	syncTestRunGit(t, seedDir, "add", "hello.txt")
	syncTestRunGit(t, seedDir, "commit", "-m", "feat: seed commit")
	syncTestRunGit(t, seedDir, "tag", "v0.1.0")
	syncTestRunGit(t, seedDir, "push", "-u", "origin", "main")
	syncTestRunGit(t, seedDir, "push", "origin", "--tags")
	syncTestRunGit(t, bareDir, "symbolic-ref", "HEAD", "refs/heads/main")
	syncTestRunGit(t, bareDir, "update-server-info")

	newServingHandler := func(repoPrefix string, authRecorder *[]string, mu *sync.Mutex) http.Handler {
		fs := http.StripPrefix(repoPrefix, http.FileServer(http.Dir(bareDir)))
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			*authRecorder = append(*authRecorder, r.Header.Get("Authorization"))
			mu.Unlock()
			fs.ServeHTTP(w, r)
		})
	}

	t.Run("GitHub_DirectHTTP_PAT", func(t *testing.T) {
		const token = "ghp_mock_http_secret_token_111"
		var (
			mu   sync.Mutex
			auth []string
		)
		srv := httptest.NewServer(newServingHandler("/acme/app.git", &auth, &mu))
		defer srv.Close()

		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		inst, err := svc.Store().Add(InstanceConfig{
			Name:     "Mock GitHub",
			Provider: ProviderGitHub,
			BaseURL:  srv.URL,
			Token:    token,
		})
		if err != nil {
			t.Fatalf("Store.Add: %v", err)
		}

		repoDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "gh-work"), "origin", srv.URL+"/acme/app.git")
		st, err := svc.SyncStatus(ctx, repoDir, "")
		if err != nil {
			t.Fatalf("SyncStatus: %v", err)
		}
		if st.AuthMode != "pat-https" || !st.HasToken || st.InstanceID != inst.ID {
			t.Fatalf("unexpected SyncStatus: authMode=%q hasToken=%v instanceId=%q", st.AuthMode, st.HasToken, st.InstanceID)
		}

		res, err := svc.Fetch(ctx, repoDir, GitFetchRequest{Tags: true})
		if err != nil || !res.OK {
			t.Fatalf("Fetch over HTTP failed: res=%+v err=%v", res, err)
		}
		if res.AuthUsed != "pat-https" {
			t.Fatalf("expected AuthUsed=pat-https, got %q", res.AuthUsed)
		}

		wantHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
		mu.Lock()
		gotAuth := slices.Clone(auth)
		mu.Unlock()
		if len(gotAuth) == 0 || !slices.Contains(gotAuth, wantHeader) {
			t.Fatalf("expected Authorization header %q, got %#v", wantHeader, gotAuth)
		}
	})

	t.Run("GitLab_SelfSignedTLS_InsecureSkipVerify", func(t *testing.T) {
		const token = "glpat_mock_tls_secret_token_222"
		var (
			mu   sync.Mutex
			auth []string
		)
		tlsSrv := httptest.NewTLSServer(newServingHandler("/zenit/core/ops.git", &auth, &mu))
		defer tlsSrv.Close()

		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		_, err = svc.Store().Add(InstanceConfig{
			Name:               "Self-Signed GitLab",
			Provider:           ProviderGitLab,
			BaseURL:            tlsSrv.URL,
			Token:              token,
			InsecureSkipVerify: true,
		})
		if err != nil {
			t.Fatalf("Store.Add: %v", err)
		}

		repoDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "gl-tls"), "origin", tlsSrv.URL+"/zenit/core/ops.git")
		res, err := svc.Fetch(ctx, repoDir, GitFetchRequest{Tags: true})
		if err != nil || !res.OK {
			t.Fatalf("Fetch over self-signed TLS failed: res=%+v err=%v", res, err)
		}
		if res.AuthUsed != "pat-https" {
			t.Fatalf("expected AuthUsed=pat-https, got %q", res.AuthUsed)
		}

		wantHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("oauth2:"+token))
		mu.Lock()
		gotAuth := slices.Clone(auth)
		mu.Unlock()
		if len(gotAuth) == 0 || !slices.Contains(gotAuth, wantHeader) {
			t.Fatalf("expected GitLab Authorization header %q, got %#v", wantHeader, gotAuth)
		}
	})

	t.Run("SSHRemote_ExplicitUseTokenHTTPS_DoesNotMutateGitConfig", func(t *testing.T) {
		const token = "glpat_ssh_override_secret_333"
		var (
			mu   sync.Mutex
			auth []string
		)
		srv := httptest.NewServer(newServingHandler("/acme/app.git", &auth, &mu))
		defer srv.Close()

		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		inst, err := svc.Store().Add(InstanceConfig{
			Name:     "Local Mock GitLab",
			Provider: ProviderGitLab,
			BaseURL:  srv.URL,
			Token:    token,
		})
		if err != nil {
			t.Fatalf("Store.Add: %v", err)
		}

		const originalSSHRemote = "git@127.0.0.1:acme/app.git"
		repoDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "ssh-override"), "origin", originalSSHRemote)

		st, err := svc.SyncStatus(ctx, repoDir, inst.ID)
		if err != nil {
			t.Fatalf("SyncStatus: %v", err)
		}
		if st.AuthMode != "pat-https-fallback" || !st.HasToken {
			t.Fatalf("expected authMode=pat-https-fallback hasToken=true, got %+v", st)
		}

		res, err := svc.Fetch(ctx, repoDir, GitFetchRequest{
			InstanceID:    inst.ID,
			Tags:          true,
			UseTokenHTTPS: true,
		})
		if err != nil || !res.OK {
			t.Fatalf("Fetch with UseTokenHTTPS failed: res=%+v err=%v", res, err)
		}
		if res.AuthUsed != "pat-https-override" {
			t.Fatalf("expected AuthUsed=pat-https-override, got %q", res.AuthUsed)
		}

		// Verify .git/config remote URL was NEVER modified
		afterURL := syncTestRunGit(t, repoDir, "remote", "get-url", "origin")
		if afterURL != originalSSHRemote {
			t.Fatalf("expected .git/config remote URL to stay %q, got %q", originalSSHRemote, afterURL)
		}

		wantHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("oauth2:"+token))
		mu.Lock()
		gotAuth := slices.Clone(auth)
		mu.Unlock()
		if len(gotAuth) == 0 || !slices.Contains(gotAuth, wantHeader) {
			t.Fatalf("expected Authorization header %q on transient HTTPS fetch, got %#v", wantHeader, gotAuth)
		}
	})

	t.Run("SSHRemote_AutoFallbackOnSSHAuthFailure", func(t *testing.T) {
		const token = "ghp_auto_fallback_secret_444"
		var (
			mu   sync.Mutex
			auth []string
		)
		srv := httptest.NewServer(newServingHandler("/acme/app.git", &auth, &mu))
		defer srv.Close()

		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		inst, err := svc.Store().Add(InstanceConfig{
			Name:     "Fallback GitHub",
			Provider: ProviderGitHub,
			BaseURL:  srv.URL,
			Token:    token,
		})
		if err != nil {
			t.Fatalf("Store.Add: %v", err)
		}

		// Port 1 refuses SSH immediately -> git outputs "Could not read from remote repository."
		const failingSSHRemote = "ssh://git@127.0.0.1:1/acme/app.git"
		repoDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "ssh-autofallback"), "origin", failingSSHRemote)

		res, err := svc.Fetch(ctx, repoDir, GitFetchRequest{
			InstanceID:    inst.ID,
			Tags:          true,
			UseTokenHTTPS: false,
		})
		if err != nil || !res.OK {
			t.Fatalf("expected automatic SSH->PAT-HTTPS fallback to succeed, got res=%+v err=%v", res, err)
		}
		if res.AuthUsed != "pat-https-override" {
			t.Fatalf("expected AuthUsed=pat-https-override after SSH fallback, got %q", res.AuthUsed)
		}

		// Verify remote ref was actually fetched into refs/remotes/origin/main
		if sha := syncTestRunGit(t, repoDir, "rev-parse", "refs/remotes/origin/main"); sha == "" {
			t.Fatalf("expected refs/remotes/origin/main to be populated after fallback fetch")
		}

		// Verify .git/config remote URL remained untouched
		if afterURL := syncTestRunGit(t, repoDir, "remote", "get-url", "origin"); afterURL != failingSSHRemote {
			t.Fatalf("expected .git/config remote URL untouched (%q), got %q", failingSSHRemote, afterURL)
		}

		wantHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
		mu.Lock()
		gotAuth := slices.Clone(auth)
		mu.Unlock()
		if len(gotAuth) == 0 || !slices.Contains(gotAuth, wantHeader) {
			t.Fatalf("expected Authorization header %q during automatic fallback, got %#v", wantHeader, gotAuth)
		}
	})

	t.Run("ZeroSecretLeakageInErrors", func(t *testing.T) {
		const token = "glpat_never_leak_this_secret_555"
		encodedCred := base64.StdEncoding.EncodeToString([]byte("oauth2:" + token))

		// Server intentionally echoes raw token and base64 credential in an HTTP 500 error body
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, fmt.Sprintf("auth failure for token=%s basic=%s", token, encodedCred), http.StatusInternalServerError)
		}))
		defer srv.Close()

		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		_, err = svc.Store().Add(InstanceConfig{
			Name:     "Leaky Error Server",
			Provider: ProviderGitLab,
			BaseURL:  srv.URL,
			Token:    token,
		})
		if err != nil {
			t.Fatalf("Store.Add: %v", err)
		}

		repoDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "leak-check"), "origin", srv.URL+"/acme/app.git")
		res, fetchErr := svc.Fetch(ctx, repoDir, GitFetchRequest{})
		if fetchErr == nil || res.OK {
			t.Fatalf("expected Fetch against HTTP 500 server to fail, got res=%+v err=%v", res, fetchErr)
		}

		for label, text := range map[string]string{
			"res.Error":  res.Error,
			"res.Output": res.Output,
			"err":        fetchErr.Error(),
		} {
			if strings.Contains(text, token) {
				t.Fatalf("raw PAT token leaked in %s: %q", label, text)
			}
			if strings.Contains(text, encodedCred) {
				t.Fatalf("base64 PAT credentials leaked in %s: %q", label, text)
			}
		}

		// Verify sanitizeGitSecret redacts both raw PAT and Basic base64 credentials (GitLab & GitHub)
		ghEncoded := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))
		rawErr := fmt.Sprintf("fatal: Authorization: Basic %s / Basic %s token=%s", encodedCred, ghEncoded, token)
		redacted := sanitizeGitSecret(rawErr, token)
		if strings.Contains(redacted, token) || strings.Contains(redacted, encodedCred) || strings.Contains(redacted, ghEncoded) {
			t.Fatalf("sanitizeGitSecret failed to redact secret: %q", redacted)
		}
	})
}

func TestSyncSwitchBranch_ExistingLocalBranchKeepsRealError(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	_, cloneA, cloneB := syncTestInitBareAndClones(t)

	// Remote-only branch is checked out as a tracking branch.
	syncTestRunGit(t, cloneA, "checkout", "-b", "feat/remote-only")
	syncTestWriteFile(t, cloneA, "remote.txt", "remote\n")
	syncTestRunGit(t, cloneA, "add", "remote.txt")
	syncTestRunGit(t, cloneA, "commit", "-m", "remote branch")
	syncTestRunGit(t, cloneA, "push", "-u", "origin", "feat/remote-only")
	syncTestRunGit(t, cloneB, "fetch", "origin")
	res, err := svc.SwitchBranch(ctx, cloneB, SwitchBranchRequest{Branch: "feat/remote-only"})
	if err != nil || !res.OK || res.Branch != "feat/remote-only" {
		t.Fatalf("remote-only switch failed: res=%+v err=%v", res, err)
	}

	// Existing local branch + conflicting dirty tree surfaces git's own error.
	syncTestRunGit(t, cloneB, "checkout", "main")
	syncTestRunGit(t, cloneA, "checkout", "feat/remote-only")
	syncTestWriteFile(t, cloneA, "README.md", "# changed on branch\n")
	syncTestRunGit(t, cloneA, "commit", "-am", "edit readme")
	syncTestRunGit(t, cloneA, "push")
	syncTestRunGit(t, cloneB, "checkout", "feat/remote-only")
	syncTestRunGit(t, cloneB, "pull")
	syncTestRunGit(t, cloneB, "checkout", "main")
	syncTestWriteFile(t, cloneB, "README.md", "# local edit conflicting with feat/remote-only\n")

	res, err = svc.SwitchBranch(ctx, cloneB, SwitchBranchRequest{Branch: "feat/remote-only"})
	if err == nil || res.OK {
		t.Fatalf("expected switch to fail with dirty conflicting tree, got %+v", res)
	}
	if !strings.Contains(res.Error+res.Output, "would be overwritten") || strings.Contains(res.Error+res.Output, "already exists") {
		t.Fatalf("expected git's 'would be overwritten' error, got error=%q output=%q", res.Error, res.Output)
	}
}
