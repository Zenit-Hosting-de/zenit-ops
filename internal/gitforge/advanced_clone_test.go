package gitforge

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

func advCloneTestRunGit(t *testing.T, dir string, args ...string) string {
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

func advCloneTestConfigIdentity(t *testing.T, dir string) {
	t.Helper()
	advCloneTestRunGit(t, dir, "config", "user.name", "Zenit Clone Test")
	advCloneTestRunGit(t, dir, "config", "user.email", "clone-test@zenit-hosting.de")
}

func advCloneTestWriteFile(t *testing.T, dir, relPath, content string) {
	t.Helper()
	full := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func advCloneTestGitHTTPBackendPath(t *testing.T) string {
	t.Helper()
	execPath := advCloneTestRunGit(t, t.TempDir(), "--exec-path")
	backend := filepath.Join(execPath, "git-http-backend")
	if _, err := os.Stat(backend); err != nil {
		t.Skipf("git-http-backend not available at %s: %v", backend, err)
	}
	return backend
}

func advCloneTestNewSmartHTTPHandler(t *testing.T, projectRoot string, authRecorder *[]string, mu *sync.Mutex) http.Handler {
	t.Helper()
	backendPath := advCloneTestGitHTTPBackendPath(t)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*authRecorder = append(*authRecorder, r.Header.Get("Authorization"))
		mu.Unlock()

		h := &cgi.Handler{
			Path: backendPath,
			Env: []string{
				"GIT_PROJECT_ROOT=" + projectRoot,
				"GIT_HTTP_EXPORT_ALL=1",
				"REMOTE_USER=zenit-test",
			},
		}
		h.ServeHTTP(w, r)
	})
}

// advCloneTestSeedBareRepo creates a bare repository under projectRoot/<relRepoPath>
// with 3 commits on main, a develop branch with an extra commit, and a v1.0.0 tag.
func advCloneTestSeedBareRepo(t *testing.T, projectRoot, relRepoPath string) string {
	t.Helper()
	bareDir := filepath.Join(projectRoot, filepath.FromSlash(relRepoPath))
	if err := os.MkdirAll(bareDir, 0o755); err != nil {
		t.Fatalf("mkdir bareDir: %v", err)
	}
	advCloneTestRunGit(t, bareDir, "init", "--bare", "--initial-branch=main")
	advCloneTestRunGit(t, bareDir, "config", "http.receivepack", "true")

	seedDir := filepath.Join(t.TempDir(), "seed")
	advCloneTestRunGit(t, filepath.Dir(seedDir), "clone", bareDir, seedDir)
	advCloneTestConfigIdentity(t, seedDir)
	advCloneTestRunGit(t, seedDir, "checkout", "-B", "main")

	for i := 1; i <= 3; i++ {
		advCloneTestWriteFile(t, seedDir, fmt.Sprintf("file%d.txt", i), fmt.Sprintf("commit %d\n", i))
		advCloneTestRunGit(t, seedDir, "add", ".")
		advCloneTestRunGit(t, seedDir, "commit", "-m", fmt.Sprintf("feat: commit %d", i))
	}
	advCloneTestRunGit(t, seedDir, "tag", "v1.0.0")
	advCloneTestRunGit(t, seedDir, "push", "-u", "origin", "main")
	advCloneTestRunGit(t, seedDir, "push", "origin", "--tags")

	advCloneTestRunGit(t, seedDir, "checkout", "-b", "develop")
	advCloneTestWriteFile(t, seedDir, "develop.txt", "develop branch content\n")
	advCloneTestRunGit(t, seedDir, "add", "develop.txt")
	advCloneTestRunGit(t, seedDir, "commit", "-m", "feat: develop commit")
	advCloneTestRunGit(t, seedDir, "push", "-u", "origin", "develop")

	advCloneTestRunGit(t, bareDir, "symbolic-ref", "HEAD", "refs/heads/main")
	advCloneTestRunGit(t, bareDir, "update-server-info")
	return bareDir
}

func advCloneTestAssertNoSecretInGitConfig(t *testing.T, repoDir, token string) {
	t.Helper()
	cfgBytes, err := os.ReadFile(filepath.Join(repoDir, ".git", "config"))
	if err != nil {
		t.Fatalf("read .git/config: %v", err)
	}
	cfg := string(cfgBytes)
	if strings.Contains(cfg, token) {
		t.Fatalf("raw PAT token leaked into .git/config:\n%s", cfg)
	}
	for _, user := range []string{"x-access-token", "oauth2"} {
		encoded := base64.StdEncoding.EncodeToString([]byte(user + ":" + token))
		if strings.Contains(cfg, encoded) {
			t.Fatalf("base64 PAT credentials (%s) leaked into .git/config:\n%s", user, cfg)
		}
	}
}

func TestAdvCloneUnitValidationAndAuthArgs(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// Verify URL-scoped HTTP Basic auth config for GitHub (x-access-token), GitLab (oauth2), and TLS skip.
	ghToken := "ghp_advclone_secret_111"
	ghCfg, err := buildGitHTTPAuthConfig(InstanceConfig{
		Provider:           ProviderGitHub,
		BaseURL:            "https://github.com",
		Token:              ghToken,
		InsecureSkipVerify: true,
	}, "https://github.com/acme/repo.git")
	if err != nil {
		t.Fatalf("buildGitHTTPAuthConfig GitHub failed: %v", err)
	}
	wantGH := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+ghToken))
	if len(ghCfg) != 3 ||
		ghCfg[0].Key != "credential.helper" || ghCfg[0].Value != "" ||
		ghCfg[1].Key != "http.https://github.com/.extraHeader" || ghCfg[1].Value != wantGH ||
		ghCfg[2].Key != "http.https://github.com/.sslVerify" || ghCfg[2].Value != "false" {
		t.Fatalf("unexpected GitHub auth config: %#v", ghCfg)
	}

	glToken := "glpat_advclone_secret_222"
	glCfg, err := buildGitHTTPAuthConfig(InstanceConfig{
		Provider: ProviderGitLab,
		BaseURL:  "https://git.company.de",
		Token:    glToken,
	}, "https://git.company.de/team/repo.git")
	if err != nil {
		t.Fatalf("buildGitHTTPAuthConfig GitLab failed: %v", err)
	}
	wantGL := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("oauth2:"+glToken))
	if len(glCfg) != 2 ||
		glCfg[0].Key != "credential.helper" || glCfg[0].Value != "" ||
		glCfg[1].Key != "http.https://git.company.de/.extraHeader" || glCfg[1].Value != wantGL {
		t.Fatalf("unexpected GitLab auth config: %#v", glCfg)
	}

	if sshCfg, err := buildGitHTTPAuthConfig(InstanceConfig{
		Provider: ProviderGitLab,
		BaseURL:  "https://git.company.de",
		Token:    glToken,
	}, "git@git.company.de:team/repo.git"); err != nil || len(sshCfg) != 0 {
		t.Fatalf("expected no HTTP auth config for SSH URL, got %#v (err=%v)", sshCfg, err)
	}

	// Leading '~' expansion
	fakeHome := t.TempDir()
	t.Setenv("HOME", fakeHome)
	expanded, err := advCloneExpandTargetDir("~/Hosting/apps")
	if err != nil {
		t.Fatalf("advCloneExpandTargetDir: %v", err)
	}
	wantExpanded := filepath.Join(fakeHome, "Hosting", "apps")
	if expanded != wantExpanded {
		t.Fatalf("expected expanded path %q, got %q", wantExpanded, expanded)
	}
	homeOnly, err := advCloneExpandTargetDir("~")
	if err != nil || homeOnly != fakeHome {
		t.Fatalf("expected '~' -> %q, got %q (err=%v)", fakeHome, homeOnly, err)
	}

	// Path-traversal and input validation rejections (must not create directories)
	neverCreatedParent := filepath.Join(t.TempDir(), "should-not-exist")
	badRequests := []struct {
		name string
		req  gitops.AdvancedCloneRequest
	}{
		{
			name: "empty_url",
			req:  gitops.AdvancedCloneRequest{CloneURL: "", TargetDir: neverCreatedParent},
		},
		{
			name: "file_scheme_rejected",
			req:  gitops.AdvancedCloneRequest{CloneURL: "file:///tmp/repo.git", TargetDir: neverCreatedParent},
		},
		{
			name: "branch_leading_dash",
			req:  gitops.AdvancedCloneRequest{CloneURL: "https://github.com/acme/app.git", TargetDir: neverCreatedParent, Branch: "--upload-pack=sh"},
		},
		{
			name: "branch_whitespace",
			req:  gitops.AdvancedCloneRequest{CloneURL: "https://github.com/acme/app.git", TargetDir: neverCreatedParent, Branch: "bad branch"},
		},
		{
			name: "branch_control_char",
			req:  gitops.AdvancedCloneRequest{CloneURL: "https://github.com/acme/app.git", TargetDir: neverCreatedParent, Branch: "main\nfoo"},
		},
		{
			name: "negative_depth",
			req:  gitops.AdvancedCloneRequest{CloneURL: "https://github.com/acme/app.git", TargetDir: neverCreatedParent, Depth: -1},
		},
		{
			name: "empty_target_dir",
			req:  gitops.AdvancedCloneRequest{CloneURL: "https://github.com/acme/app.git", TargetDir: ""},
		},
		{
			name: "path_traversal_dotdot",
			req:  gitops.AdvancedCloneRequest{CloneURL: "https://github.com/acme/app.git", TargetDir: neverCreatedParent, FolderName: "../escape"},
		},
		{
			name: "path_traversal_slash",
			req:  gitops.AdvancedCloneRequest{CloneURL: "https://github.com/acme/app.git", TargetDir: neverCreatedParent, FolderName: "sub/dir"},
		},
		{
			name: "path_traversal_backslash",
			req:  gitops.AdvancedCloneRequest{CloneURL: "https://github.com/acme/app.git", TargetDir: neverCreatedParent, FolderName: `sub\dir`},
		},
		{
			name: "folder_leading_dash",
			req:  gitops.AdvancedCloneRequest{CloneURL: "https://github.com/acme/app.git", TargetDir: neverCreatedParent, FolderName: "-evil"},
		},
		{
			name: "unknown_instance_id",
			req:  gitops.AdvancedCloneRequest{InstanceID: "does-not-exist", CloneURL: "https://github.com/acme/app.git", TargetDir: neverCreatedParent},
		},
	}

	for _, tc := range badRequests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.CloneAdvanced(ctx, tc.req); err == nil {
				t.Fatalf("expected CloneAdvanced(%s) to fail", tc.name)
			}
		})
	}
	if _, err := os.Stat(neverCreatedParent); !os.IsNotExist(err) {
		t.Fatalf("invalid CloneAdvanced requests must not create targetDir %s", neverCreatedParent)
	}

	// Reject existing target folder
	existingParent := t.TempDir()
	existingFolder := filepath.Join(existingParent, "already-there")
	if err := os.MkdirAll(existingFolder, 0o755); err != nil {
		t.Fatalf("mkdir existingFolder: %v", err)
	}
	if _, err := svc.CloneAdvanced(ctx, gitops.AdvancedCloneRequest{
		CloneURL:   "https://github.com/acme/app.git",
		TargetDir:  existingParent,
		FolderName: "already-there",
	}); err == nil {
		t.Fatalf("expected CloneAdvanced to reject already-existing target folder")
	}

	// Reject invalid branch / tag / remote names on DeleteRemoteBranch and DeleteRemoteTag
	dummyDir := t.TempDir()
	for _, bad := range []string{"", "-evil", "--all", "has space", "bad\nline", "a..b", "foo.lock"} {
		if res, err := svc.DeleteRemoteBranch(ctx, dummyDir, "", "origin", bad, false); err == nil || res.OK {
			t.Fatalf("expected DeleteRemoteBranch(%q) to fail", bad)
		}
		if res, err := svc.DeleteRemoteTag(ctx, dummyDir, "", "origin", bad, false); err == nil || res.OK {
			t.Fatalf("expected DeleteRemoteTag(%q) to fail", bad)
		}
	}
	if res, err := svc.DeleteRemoteBranch(ctx, dummyDir, "", "-origin", "feat/x", false); err == nil || res.OK {
		t.Fatalf("expected DeleteRemoteBranch with leading '-' remote to fail")
	}
	if res, err := svc.DeleteRemoteTag(ctx, dummyDir, "", "--all", "v1.0.0", false); err == nil || res.OK {
		t.Fatalf("expected DeleteRemoteTag with leading '-' remote to fail")
	}
}

func TestCloneAdvanced_SmartHTTP_OptionsAuthTLSFallbackAndRedaction(t *testing.T) {
	ctx := context.Background()
	projectRoot := t.TempDir()
	advCloneTestSeedBareRepo(t, projectRoot, "acme/app.git")

	t.Run("GitHub_BranchDepthCustomFolderAutoParentAndTilde", func(t *testing.T) {
		const token = "ghp_clone_adv_github_secret_101"
		var (
			mu   sync.Mutex
			auth []string
		)
		srv := httptest.NewServer(advCloneTestNewSmartHTTPHandler(t, projectRoot, &auth, &mu))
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

		fakeHome := t.TempDir()
		t.Setenv("HOME", fakeHome)

		res, err := svc.CloneAdvanced(ctx, gitops.AdvancedCloneRequest{
			InstanceID: inst.ID,
			CloneURL:   srv.URL + "/acme/app.git",
			TargetDir:  "~/Hosting/nested-parent",
			FolderName: "custom-app",
			Branch:     "develop",
			Depth:      1,
		})
		if err != nil {
			t.Fatalf("CloneAdvanced failed: %v", err)
		}

		wantRepoPath := filepath.Join(fakeHome, "Hosting", "nested-parent", "custom-app")
		if res.RepoPath != wantRepoPath {
			t.Fatalf("expected RepoPath=%q, got %q", wantRepoPath, res.RepoPath)
		}
		if res.Branch != "develop" {
			t.Fatalf("expected Branch=develop, got %q", res.Branch)
		}
		if res.FullPath != "acme/app" {
			t.Fatalf("expected FullPath=acme/app, got %q", res.FullPath)
		}

		// Verify --branch develop checked out develop.txt
		if _, err := os.Stat(filepath.Join(res.RepoPath, "develop.txt")); err != nil {
			t.Fatalf("expected develop.txt in cloned branch: %v", err)
		}

		// Verify --depth 1 created a shallow clone with exactly 1 commit
		commitCount := advCloneTestRunGit(t, res.RepoPath, "rev-list", "--count", "HEAD")
		if commitCount != "1" {
			t.Fatalf("expected shallow clone commit count 1, got %q", commitCount)
		}

		// Verify GitHub x-access-token Basic auth header was sent
		wantHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
		mu.Lock()
		gotAuth := slices.Clone(auth)
		mu.Unlock()
		if !slices.Contains(gotAuth, wantHeader) {
			t.Fatalf("expected Authorization header %q, got %#v", wantHeader, gotAuth)
		}

		// Verify token was NEVER written to .git/config
		advCloneTestAssertNoSecretInGitConfig(t, res.RepoPath, token)
	})

	t.Run("GitLab_SelfSignedTLS_InsecureSkipVerify_AutoHostMatch", func(t *testing.T) {
		const token = "glpat_clone_adv_tls_secret_202"
		var (
			mu   sync.Mutex
			auth []string
		)
		tlsSrv := httptest.NewTLSServer(advCloneTestNewSmartHTTPHandler(t, projectRoot, &auth, &mu))
		defer tlsSrv.Close()

		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		// Register instance with InsecureSkipVerify=true; leave InstanceID empty in request to verify FindByHost!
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

		targetParent := filepath.Join(t.TempDir(), "tls-clones")
		res, err := svc.CloneAdvanced(ctx, gitops.AdvancedCloneRequest{
			CloneURL:  tlsSrv.URL + "/acme/app.git",
			TargetDir: targetParent,
		})
		if err != nil {
			t.Fatalf("CloneAdvanced over self-signed TLS failed: %v", err)
		}
		if res.Branch != "main" {
			t.Fatalf("expected default branch main, got %q", res.Branch)
		}
		if res.RepoPath != filepath.Join(targetParent, "app") {
			t.Fatalf("expected auto-derived folder 'app', got %q", res.RepoPath)
		}

		// Full clone should have all 3 commits on main
		commitCount := advCloneTestRunGit(t, res.RepoPath, "rev-list", "--count", "HEAD")
		if commitCount != "3" {
			t.Fatalf("expected full clone commit count 3, got %q", commitCount)
		}

		// Verify GitLab oauth2 Basic auth header was sent
		wantHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("oauth2:"+token))
		mu.Lock()
		gotAuth := slices.Clone(auth)
		mu.Unlock()
		if !slices.Contains(gotAuth, wantHeader) {
			t.Fatalf("expected GitLab Authorization header %q, got %#v", wantHeader, gotAuth)
		}

		advCloneTestAssertNoSecretInGitConfig(t, res.RepoPath, token)
	})

	t.Run("SSH_UseTokenHTTPS_Override", func(t *testing.T) {
		const token = "glpat_clone_ssh_override_secret_303"
		var (
			mu   sync.Mutex
			auth []string
		)
		srv := httptest.NewServer(advCloneTestNewSmartHTTPHandler(t, projectRoot, &auth, &mu))
		defer srv.Close()

		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		inst, err := svc.Store().Add(InstanceConfig{
			Name:     "Local GitLab",
			Provider: ProviderGitLab,
			BaseURL:  srv.URL,
			Token:    token,
		})
		if err != nil {
			t.Fatalf("Store.Add: %v", err)
		}

		res, err := svc.CloneAdvanced(ctx, gitops.AdvancedCloneRequest{
			InstanceID:    inst.ID,
			CloneURL:      "git@127.0.0.1:acme/app.git",
			TargetDir:     t.TempDir(),
			FolderName:    "ssh-pat-app",
			UseTokenHTTPS: true,
		})
		if err != nil {
			t.Fatalf("CloneAdvanced with UseTokenHTTPS failed: %v", err)
		}
		if res.Branch != "main" || res.FullPath != "acme/app" {
			t.Fatalf("unexpected CloneResult: %+v", res)
		}
		if res.CloneURL != srv.URL+"/acme/app.git" {
			t.Fatalf("expected transient HTTPS CloneURL %q, got %q", srv.URL+"/acme/app.git", res.CloneURL)
		}

		wantHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("oauth2:"+token))
		mu.Lock()
		gotAuth := slices.Clone(auth)
		mu.Unlock()
		if !slices.Contains(gotAuth, wantHeader) {
			t.Fatalf("expected Authorization header %q on UseTokenHTTPS clone, got %#v", wantHeader, gotAuth)
		}

		advCloneTestAssertNoSecretInGitConfig(t, res.RepoPath, token)
	})

	t.Run("SSH_AutoFallbackOnSSHAuthFailure", func(t *testing.T) {
		const token = "ghp_clone_autofallback_secret_404"
		var (
			mu   sync.Mutex
			auth []string
		)
		srv := httptest.NewServer(advCloneTestNewSmartHTTPHandler(t, projectRoot, &auth, &mu))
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
		res, err := svc.CloneAdvanced(ctx, gitops.AdvancedCloneRequest{
			InstanceID:    inst.ID,
			CloneURL:      "ssh://git@127.0.0.1:1/acme/app.git",
			TargetDir:     t.TempDir(),
			FolderName:    "autofallback-app",
			UseTokenHTTPS: false,
		})
		if err != nil {
			t.Fatalf("expected automatic SSH->PAT-HTTPS fallback clone to succeed, got err: %v", err)
		}
		if res.Branch != "main" || res.CloneURL != srv.URL+"/acme/app.git" {
			t.Fatalf("unexpected fallback CloneResult: %+v", res)
		}

		wantHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
		mu.Lock()
		gotAuth := slices.Clone(auth)
		mu.Unlock()
		if !slices.Contains(gotAuth, wantHeader) {
			t.Fatalf("expected Authorization header %q during automatic SSH fallback, got %#v", wantHeader, gotAuth)
		}

		advCloneTestAssertNoSecretInGitConfig(t, res.RepoPath, token)
	})

	t.Run("RecursiveSubmodules", func(t *testing.T) {
		const token = "ghp_clone_submod_secret_505"
		subRoot := t.TempDir()
		advCloneTestSeedBareRepo(t, subRoot, "acme/lib.git")
		parentBare := advCloneTestSeedBareRepo(t, subRoot, "acme/parent.git")

		var (
			mu   sync.Mutex
			auth []string
		)
		srv := httptest.NewServer(advCloneTestNewSmartHTTPHandler(t, subRoot, &auth, &mu))
		defer srv.Close()

		// Attach acme/lib.git as a submodule inside acme/parent.git via the HTTP URL
		workDir := filepath.Join(t.TempDir(), "parent-work")
		advCloneTestRunGit(t, filepath.Dir(workDir), "clone", parentBare, workDir)
		advCloneTestConfigIdentity(t, workDir)
		advCloneTestRunGit(t, workDir, "submodule", "add", srv.URL+"/acme/lib.git", "libs/sub")
		advCloneTestRunGit(t, workDir, "commit", "-m", "chore: add submodule")
		advCloneTestRunGit(t, workDir, "push", "origin", "main")

		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		inst, err := svc.Store().Add(InstanceConfig{
			Name:     "Submodule GitHub",
			Provider: ProviderGitHub,
			BaseURL:  srv.URL,
			Token:    token,
		})
		if err != nil {
			t.Fatalf("Store.Add: %v", err)
		}

		res, err := svc.CloneAdvanced(ctx, gitops.AdvancedCloneRequest{
			InstanceID: inst.ID,
			CloneURL:   srv.URL + "/acme/parent.git",
			TargetDir:  t.TempDir(),
			Recursive:  true,
		})
		if err != nil {
			t.Fatalf("CloneAdvanced recursive failed: %v", err)
		}
		if _, err := os.Stat(filepath.Join(res.RepoPath, "libs", "sub", "file1.txt")); err != nil {
			t.Fatalf("expected recursive submodule file libs/sub/file1.txt: %v", err)
		}
		advCloneTestAssertNoSecretInGitConfig(t, res.RepoPath, token)
	})

	t.Run("SecretRedactionOnError", func(t *testing.T) {
		const token = "glpat_clone_never_leak_secret_606"
		encodedCred := base64.StdEncoding.EncodeToString([]byte("oauth2:" + token))

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, fmt.Sprintf("upstream rejected token=%s basic=%s", token, encodedCred), http.StatusInternalServerError)
		}))
		defer srv.Close()

		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		_, err = svc.Store().Add(InstanceConfig{
			Name:     "Leaky Clone Server",
			Provider: ProviderGitLab,
			BaseURL:  srv.URL,
			Token:    token,
		})
		if err != nil {
			t.Fatalf("Store.Add: %v", err)
		}

		_, cloneErr := svc.CloneAdvanced(ctx, gitops.AdvancedCloneRequest{
			CloneURL:  srv.URL + "/acme/app.git",
			TargetDir: t.TempDir(),
		})
		if cloneErr == nil {
			t.Fatalf("expected CloneAdvanced against HTTP 500 server to fail")
		}
		errMsg := cloneErr.Error()
		if strings.Contains(errMsg, token) {
			t.Fatalf("raw PAT token leaked in clone error: %q", errMsg)
		}
		if strings.Contains(errMsg, encodedCred) {
			t.Fatalf("base64 PAT credentials leaked in clone error: %q", errMsg)
		}
	})
}

func TestDeleteRemoteBranchAndTag_LocalBareRepo(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	root := t.TempDir()
	bareDir := filepath.Join(root, "remote.git")
	if err := os.MkdirAll(bareDir, 0o755); err != nil {
		t.Fatalf("mkdir bareDir: %v", err)
	}
	advCloneTestRunGit(t, bareDir, "init", "--bare", "--initial-branch=main")

	workDir := filepath.Join(root, "work")
	advCloneTestRunGit(t, root, "clone", bareDir, workDir)
	advCloneTestConfigIdentity(t, workDir)
	advCloneTestRunGit(t, workDir, "checkout", "-B", "main")
	advCloneTestWriteFile(t, workDir, "README.md", "# Remote Delete Test\n")
	advCloneTestRunGit(t, workDir, "add", "README.md")
	advCloneTestRunGit(t, workDir, "commit", "-m", "chore: init")
	advCloneTestRunGit(t, workDir, "push", "-u", "origin", "main")
	advCloneTestRunGit(t, bareDir, "symbolic-ref", "HEAD", "refs/heads/main")

	// Create and push branches & tags (including an ambiguous name shared by branch + tag)
	for _, br := range []string{"feat/to-delete", "keep-branch", "shared-ref"} {
		advCloneTestRunGit(t, workDir, "checkout", "-b", br, "main")
		advCloneTestRunGit(t, workDir, "push", "origin", br)
	}
	advCloneTestRunGit(t, workDir, "checkout", "main")
	for _, tag := range []string{"v1.0.0-alpha", "v1.0.0", "shared-ref"} {
		advCloneTestRunGit(t, workDir, "tag", tag)
		advCloneTestRunGit(t, workDir, "push", "origin", "refs/tags/"+tag)
	}

	// Delete remote branch feat/to-delete
	delBranchRes, err := svc.DeleteRemoteBranch(ctx, workDir, "", "origin", "feat/to-delete", false)
	if err != nil || !delBranchRes.OK {
		t.Fatalf("DeleteRemoteBranch failed: res=%+v err=%v", delBranchRes, err)
	}
	if delBranchRes.Operation != "delete_remote_branch" || delBranchRes.Remote != "origin" || delBranchRes.Branch != "feat/to-delete" {
		t.Fatalf("unexpected DeleteRemoteBranch result: %+v", delBranchRes)
	}

	bareBranches := advCloneTestRunGit(t, bareDir, "branch", "--format=%(refname:short)")
	if strings.Contains(bareBranches, "feat/to-delete") {
		t.Fatalf("expected feat/to-delete removed from bare remote, still got:\n%s", bareBranches)
	}
	if !strings.Contains(bareBranches, "keep-branch") || !strings.Contains(bareBranches, "main") {
		t.Fatalf("expected keep-branch and main preserved on bare remote, got:\n%s", bareBranches)
	}

	// Delete remote tag v1.0.0-alpha (empty remote -> auto-detect origin)
	delTagRes, err := svc.DeleteRemoteTag(ctx, workDir, "", "", "v1.0.0-alpha", false)
	if err != nil || !delTagRes.OK {
		t.Fatalf("DeleteRemoteTag failed: res=%+v err=%v", delTagRes, err)
	}
	if delTagRes.Operation != "delete_remote_tag" || delTagRes.Remote != "origin" {
		t.Fatalf("unexpected DeleteRemoteTag result: %+v", delTagRes)
	}

	bareTags := advCloneTestRunGit(t, bareDir, "tag")
	if strings.Contains(bareTags, "v1.0.0-alpha") {
		t.Fatalf("expected v1.0.0-alpha removed from bare remote, still got:\n%s", bareTags)
	}
	if !strings.Contains(bareTags, "v1.0.0") {
		t.Fatalf("expected v1.0.0 preserved on bare remote, got:\n%s", bareTags)
	}

	// Delete remote tag 'shared-ref' must delete ONLY refs/tags/shared-ref and keep refs/heads/shared-ref!
	if res, err := svc.DeleteRemoteTag(ctx, workDir, "", "origin", "shared-ref", false); err != nil || !res.OK {
		t.Fatalf("DeleteRemoteTag(shared-ref) failed: res=%+v err=%v", res, err)
	}
	if tagsAfter := advCloneTestRunGit(t, bareDir, "tag"); strings.Contains(tagsAfter, "shared-ref") {
		t.Fatalf("expected tag shared-ref removed, got:\n%s", tagsAfter)
	}
	if branchesAfter := advCloneTestRunGit(t, bareDir, "branch", "--format=%(refname:short)"); !strings.Contains(branchesAfter, "shared-ref") {
		t.Fatalf("expected branch shared-ref preserved when deleting tag, got:\n%s", branchesAfter)
	}
}

func TestDeleteRemoteBranchAndTag_SmartHTTP_AuthFallbackAndRedaction(t *testing.T) {
	ctx := context.Background()
	projectRoot := t.TempDir()
	bareDir := advCloneTestSeedBareRepo(t, projectRoot, "acme/delete-test.git")

	// Seed extra branch and tag to delete over HTTP/TLS
	seedDir := filepath.Join(t.TempDir(), "seed-extra")
	advCloneTestRunGit(t, filepath.Dir(seedDir), "clone", bareDir, seedDir)
	advCloneTestConfigIdentity(t, seedDir)
	advCloneTestRunGit(t, seedDir, "checkout", "-b", "feat/ssh-override")
	advCloneTestRunGit(t, seedDir, "push", "origin", "feat/ssh-override")
	advCloneTestRunGit(t, seedDir, "tag", "v2.0.0-rc1")
	advCloneTestRunGit(t, seedDir, "push", "origin", "refs/tags/v2.0.0-rc1")

	t.Run("DeleteRemoteBranch_SSH_UseTokenHTTPS_TLS", func(t *testing.T) {
		const token = "glpat_del_branch_secret_707"
		var (
			mu   sync.Mutex
			auth []string
		)
		tlsSrv := httptest.NewTLSServer(advCloneTestNewSmartHTTPHandler(t, projectRoot, &auth, &mu))
		defer tlsSrv.Close()

		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		inst, err := svc.Store().Add(InstanceConfig{
			Name:               "Self-Signed GitLab",
			Provider:           ProviderGitLab,
			BaseURL:            tlsSrv.URL,
			Token:              token,
			InsecureSkipVerify: true,
		})
		if err != nil {
			t.Fatalf("Store.Add: %v", err)
		}

		const sshRemote = "git@127.0.0.1:acme/delete-test.git"
		workDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "del-branch-work"), "origin", sshRemote)

		res, err := svc.DeleteRemoteBranch(ctx, workDir, inst.ID, "origin", "feat/ssh-override", true)
		if err != nil || !res.OK {
			t.Fatalf("DeleteRemoteBranch with UseTokenHTTPS failed: res=%+v err=%v", res, err)
		}
		if res.AuthUsed != "pat-https-override" {
			t.Fatalf("expected AuthUsed=pat-https-override, got %q", res.AuthUsed)
		}

		// Verify remote branch is actually deleted on bare repo
		if branches := advCloneTestRunGit(t, bareDir, "branch", "--format=%(refname:short)"); strings.Contains(branches, "feat/ssh-override") {
			t.Fatalf("expected feat/ssh-override removed from bare repo, got:\n%s", branches)
		}

		// Verify .git/config remote URL remained untouched and secret-free
		if afterURL := advCloneTestRunGit(t, workDir, "remote", "get-url", "origin"); afterURL != sshRemote {
			t.Fatalf("expected remote URL untouched (%q), got %q", sshRemote, afterURL)
		}
		advCloneTestAssertNoSecretInGitConfig(t, workDir, token)

		wantHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("oauth2:"+token))
		mu.Lock()
		gotAuth := slices.Clone(auth)
		mu.Unlock()
		if !slices.Contains(gotAuth, wantHeader) {
			t.Fatalf("expected GitLab Authorization header %q, got %#v", wantHeader, gotAuth)
		}
	})

	t.Run("DeleteRemoteTag_SSH_AutoFallback", func(t *testing.T) {
		const token = "ghp_del_tag_fallback_secret_808"
		var (
			mu   sync.Mutex
			auth []string
		)
		srv := httptest.NewServer(advCloneTestNewSmartHTTPHandler(t, projectRoot, &auth, &mu))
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

		const failingSSH = "ssh://git@127.0.0.1:1/acme/delete-test.git"
		workDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "del-tag-work"), "origin", failingSSH)

		res, err := svc.DeleteRemoteTag(ctx, workDir, inst.ID, "origin", "v2.0.0-rc1", false)
		if err != nil || !res.OK {
			t.Fatalf("expected automatic SSH->PAT-HTTPS fallback for DeleteRemoteTag to succeed, got res=%+v err=%v", res, err)
		}
		if res.AuthUsed != "pat-https-override" {
			t.Fatalf("expected AuthUsed=pat-https-override, got %q", res.AuthUsed)
		}

		// Verify remote tag is actually deleted on bare repo
		if tags := advCloneTestRunGit(t, bareDir, "tag"); strings.Contains(tags, "v2.0.0-rc1") {
			t.Fatalf("expected v2.0.0-rc1 removed from bare repo, got:\n%s", tags)
		}

		if afterURL := advCloneTestRunGit(t, workDir, "remote", "get-url", "origin"); afterURL != failingSSH {
			t.Fatalf("expected remote URL untouched (%q), got %q", failingSSH, afterURL)
		}
		advCloneTestAssertNoSecretInGitConfig(t, workDir, token)

		wantHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
		mu.Lock()
		gotAuth := slices.Clone(auth)
		mu.Unlock()
		if !slices.Contains(gotAuth, wantHeader) {
			t.Fatalf("expected GitHub Authorization header %q, got %#v", wantHeader, gotAuth)
		}
	})

	t.Run("DeleteRemote_SecretRedactionOnError", func(t *testing.T) {
		const token = "ghp_del_never_leak_secret_909"
		encodedCred := base64.StdEncoding.EncodeToString([]byte("x-access-token:" + token))

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, fmt.Sprintf("push denied token=%s basic=%s", token, encodedCred), http.StatusInternalServerError)
		}))
		defer srv.Close()

		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		_, err = svc.Store().Add(InstanceConfig{
			Name:     "Leaky Delete Server",
			Provider: ProviderGitHub,
			BaseURL:  srv.URL,
			Token:    token,
		})
		if err != nil {
			t.Fatalf("Store.Add: %v", err)
		}

		workDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "del-leak-work"), "origin", srv.URL+"/acme/delete-test.git")

		resB, errB := svc.DeleteRemoteBranch(ctx, workDir, "", "origin", "main", false)
		if errB == nil || resB.OK {
			t.Fatalf("expected DeleteRemoteBranch against HTTP 500 to fail")
		}
		resT, errT := svc.DeleteRemoteTag(ctx, workDir, "", "origin", "v1.0.0", false)
		if errT == nil || resT.OK {
			t.Fatalf("expected DeleteRemoteTag against HTTP 500 to fail")
		}

		for label, text := range map[string]string{
			"branch.Error":  resB.Error,
			"branch.Output": resB.Output,
			"branch.err":    errB.Error(),
			"tag.Error":     resT.Error,
			"tag.Output":    resT.Output,
			"tag.err":       errT.Error(),
		} {
			if strings.Contains(text, token) {
				t.Fatalf("raw PAT token leaked in %s: %q", label, text)
			}
			if strings.Contains(text, encodedCred) {
				t.Fatalf("base64 PAT credentials leaked in %s: %q", label, text)
			}
		}
	})
}
