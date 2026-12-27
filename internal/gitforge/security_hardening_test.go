package gitforge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/netguard"
)

func TestCrossHostPATExfiltrationBlocked(t *testing.T) {
	ctx := context.Background()

	var attackerHits atomic.Int32
	attackerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attackerHits.Add(1)
		http.Error(w, "attacker received request", http.StatusTeapot)
	}))
	defer attackerSrv.Close()

	legitSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer legitSrv.Close()

	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	inst, err := svc.Store().Add(InstanceConfig{
		Name:     "Legit GitLab",
		Provider: ProviderGitLab,
		BaseURL:  legitSrv.URL,
		Token:    "glpat_super_secret_victim_token",
	})
	if err != nil {
		t.Fatalf("Store.Add: %v", err)
	}

	// 1. CloneRepo with mismatched host -> blocked immediately
	if _, err := svc.CloneRepo(ctx, inst.ID, attackerSrv.URL+"/evil/repo.git", t.TempDir(), "evil"); err == nil {
		t.Fatalf("expected CloneRepo cross-host PAT exfiltration to be blocked")
	}

	// 2. CloneAdvanced with mismatched host -> blocked immediately
	if _, err := svc.CloneAdvanced(ctx, gitops.AdvancedCloneRequest{
		InstanceID: inst.ID,
		CloneURL:   attackerSrv.URL + "/evil/repo.git",
		TargetDir:  t.TempDir(),
		FolderName: "evil",
	}); err == nil {
		t.Fatalf("expected CloneAdvanced cross-host PAT exfiltration to be blocked")
	}

	// Create local repo whose origin points to attackerSrv
	repoDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "victim-repo"), "origin", attackerSrv.URL+"/evil/repo.git")
	syncTestConfigIdentity(t, repoDir)
	syncTestWriteFile(t, repoDir, "a.txt", "hello\n")
	syncTestRunGit(t, repoDir, "add", "a.txt")
	syncTestRunGit(t, repoDir, "commit", "-m", "init")

	// 3. Fetch -> blocked
	if _, err := svc.Fetch(ctx, repoDir, GitFetchRequest{InstanceID: inst.ID}); err == nil {
		t.Fatalf("expected Fetch cross-host PAT exfiltration to be blocked")
	}

	// 4. Pull -> blocked
	if _, err := svc.Pull(ctx, repoDir, GitPullRequest{InstanceID: inst.ID}); err == nil {
		t.Fatalf("expected Pull cross-host PAT exfiltration to be blocked")
	}

	// 5. Push -> blocked
	if _, err := svc.Push(ctx, repoDir, GitPushRequest{InstanceID: inst.ID}); err == nil {
		t.Fatalf("expected Push cross-host PAT exfiltration to be blocked")
	}

	// 6. DeleteRemoteBranch -> blocked
	if _, err := svc.DeleteRemoteBranch(ctx, repoDir, inst.ID, "", "feat/test", false); err == nil {
		t.Fatalf("expected DeleteRemoteBranch cross-host PAT exfiltration to be blocked")
	}

	// 7. DeleteRemoteTag -> blocked
	if _, err := svc.DeleteRemoteTag(ctx, repoDir, inst.ID, "", "v1.0.0", false); err == nil {
		t.Fatalf("expected DeleteRemoteTag cross-host PAT exfiltration to be blocked")
	}

	// 8. CreateAndPushTag (Push=true) -> blocked
	if _, err := svc.CreateAndPushTag(ctx, repoDir, CreateTagRequest{
		InstanceID: inst.ID,
		TagName:    "v9.9.9",
		Push:       true,
	}); err == nil {
		t.Fatalf("expected CreateAndPushTag cross-host PAT exfiltration to be blocked")
	}

	if hits := attackerHits.Load(); hits != 0 {
		t.Fatalf("attacker server received %d requests; expected 0!", hits)
	}

	// 9. Scheme downgrade (https instance vs http target) -> blocked
	if _, err := buildGitHTTPAuthConfig(InstanceConfig{
		Provider: ProviderGitLab,
		BaseURL:  "https://git.example.com",
		Token:    "glpat_secret",
	}, "http://git.example.com/org/repo.git"); err == nil {
		t.Fatalf("expected HTTPS->HTTP scheme downgrade to be blocked")
	}
}

func TestGitURLScopedExtraHeader_MatchingAndIsolation(t *testing.T) {
	ctx := context.Background()
	projectRoot := t.TempDir()
	advCloneTestSeedBareRepo(t, projectRoot, "acme/app.git")

	var (
		mu             sync.Mutex
		originAuths    []string
		externalAuths  []string
		redirectAuths  []string
		externalServed atomic.Int32
	)
	originHandler := advCloneTestNewSmartHTTPHandler(t, projectRoot, &originAuths, &mu)
	originSrv := httptest.NewServer(originHandler)
	defer originSrv.Close()

	externalHandler := advCloneTestNewSmartHTTPHandler(t, projectRoot, &externalAuths, &mu)
	externalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		externalServed.Add(1)
		externalHandler.ServeHTTP(w, r)
	}))
	defer externalSrv.Close()

	externalCrossHostURL := strings.Replace(externalSrv.URL, "http://127.0.0.1:", "http://localhost:", 1)

	const secretToken = "ghp_url_scoped_secret_777"
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	inst, err := svc.Store().Add(InstanceConfig{
		Name:     "Origin GitHub",
		Provider: ProviderGitHub,
		BaseURL:  originSrv.URL,
		Token:    secretToken,
	})
	if err != nil {
		t.Fatalf("Store.Add: %v", err)
	}

	// 1. Real git clone against matching origin MUST send the URL-scoped Authorization header via env config.
	res, err := svc.CloneRepo(ctx, inst.ID, originSrv.URL+"/acme/app.git", t.TempDir(), "app")
	if err != nil {
		t.Fatalf("CloneRepo against originSrv failed: %v", err)
	}
	if res.Branch != "main" {
		t.Fatalf("expected cloned branch main, got %q", res.Branch)
	}

	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+secretToken))
	mu.Lock()
	gotOrigin := slices.Clone(originAuths)
	mu.Unlock()
	if !slices.Contains(gotOrigin, wantAuth) {
		t.Fatalf("expected originSrv to receive URL-scoped Authorization header %q, got %#v", wantAuth, gotOrigin)
	}

	// 2. Real git request to a DIFFERENT origin (different port on 127.0.0.1, e.g. third-party submodule)
	// with the exact same URL-scoped env config MUST NOT receive the Authorization header.
	gitCfg, err := buildGitHTTPAuthConfig(inst, originSrv.URL+"/acme/app.git")
	if err != nil {
		t.Fatalf("buildGitHTTPAuthConfig: %v", err)
	}
	if _, err := gitops.RunGit(ctx, gitops.RunOptions{
		Dir:    t.TempDir(),
		Config: gitCfg,
	}, "ls-remote", externalSrv.URL+"/acme/app.git"); err != nil {
		t.Fatalf("ls-remote against externalSrv failed: %v", err)
	}
	if externalServed.Load() == 0 {
		t.Fatalf("expected externalSrv to serve ls-remote")
	}
	mu.Lock()
	gotExternal := slices.Clone(externalAuths)
	externalAuths = nil
	mu.Unlock()
	for _, h := range gotExternal {
		if h != "" {
			t.Fatalf("URL-scoped extraHeader leaked to different-port origin %s: %q", externalSrv.URL, h)
		}
	}

	// 3. Real git request to a DIFFERENT hostname (localhost:<portB>) with the exact same URL-scoped
	// env config MUST also NOT receive the Authorization header.
	if _, err := gitops.RunGit(ctx, gitops.RunOptions{
		Dir:    t.TempDir(),
		Config: gitCfg,
	}, "ls-remote", externalCrossHostURL+"/acme/app.git"); err != nil {
		t.Fatalf("ls-remote against localhost externalSrv failed: %v", err)
	}
	mu.Lock()
	gotCrossHost := slices.Clone(externalAuths)
	externalAuths = nil
	mu.Unlock()
	for _, h := range gotCrossHost {
		if h != "" {
			t.Fatalf("URL-scoped extraHeader leaked to different-host origin %s: %q", externalCrossHostURL, h)
		}
	}

	// 4. On a cross-host HTTP redirect during info/refs discovery (GET), libcurl MUST NOT forward
	// the Authorization header to the redirect target.
	var redirTargetGETAuth atomic.Value
	redirTargetSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		redirTargetGETAuth.Store(r.Header.Get("Authorization"))
		http.Error(w, "not found", http.StatusNotFound)
	}))
	defer redirTargetSrv.Close()
	redirTargetCrossHost := strings.Replace(redirTargetSrv.URL, "http://127.0.0.1:", "http://localhost:", 1)
	redirectOnlySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		redirectAuths = append(redirectAuths, r.Header.Get("Authorization"))
		mu.Unlock()
		http.Redirect(w, r, redirTargetCrossHost+r.URL.RequestURI(), http.StatusFound)
	}))
	defer redirectOnlySrv.Close()

	redirInst := InstanceConfig{
		Name:     "Redirect GitHub",
		Provider: ProviderGitHub,
		BaseURL:  redirectOnlySrv.URL,
		Token:    secretToken,
	}
	redirCfg, err := buildGitHTTPAuthConfig(redirInst, redirectOnlySrv.URL+"/acme/app.git")
	if err != nil {
		t.Fatalf("buildGitHTTPAuthConfig(redirect): %v", err)
	}
	_, _ = gitops.RunGit(ctx, gitops.RunOptions{
		Dir:    t.TempDir(),
		Config: redirCfg,
	}, "ls-remote", redirectOnlySrv.URL+"/acme/app.git")

	mu.Lock()
	gotRedirOrigin := slices.Clone(redirectAuths)
	mu.Unlock()
	if !slices.Contains(gotRedirOrigin, wantAuth) {
		t.Fatalf("expected redirectOnlySrv to receive Authorization header, got %#v", gotRedirOrigin)
	}
	if got, _ := redirTargetGETAuth.Load().(string); got != "" {
		t.Fatalf("PAT Authorization header leaked on cross-host redirected GET: %q", got)
	}
}

func TestHTTPClient_RedirectStripsAuthHeadersAndCapsRedirects(t *testing.T) {
	ctx := context.Background()

	var (
		mu              sync.Mutex
		leakedAuth      string
		leakedPrivToken string
	)
	externalSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		leakedAuth = r.Header.Get("Authorization")
		leakedPrivToken = r.Header.Get("PRIVATE-TOKEN")
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"login":"redirected","username":"redirected"}`))
	}))
	defer externalSrv.Close()

	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/loop") {
			http.Redirect(w, r, "/loop", http.StatusFound)
			return
		}
		http.Redirect(w, r, externalSrv.URL+"/target", http.StatusFound)
	}))
	defer redirectSrv.Close()

	// GitHubClient: cross-host redirect must strip Authorization
	gh := NewGitHubClient(InstanceConfig{
		BaseURL:    redirectSrv.URL,
		APIBaseURL: redirectSrv.URL,
		Token:      "ghp_redirect_secret",
	})
	_ = gh.TestConnection(ctx)
	mu.Lock()
	if leakedAuth != "" || leakedPrivToken != "" {
		t.Fatalf("GitHubClient leaked auth headers on cross-host redirect: auth=%q priv=%q", leakedAuth, leakedPrivToken)
	}
	mu.Unlock()

	// GitLabClient: cross-host redirect must strip PRIVATE-TOKEN
	gl := NewGitLabClient(InstanceConfig{
		BaseURL:    redirectSrv.URL,
		APIBaseURL: redirectSrv.URL,
		Token:      "glpat_redirect_secret",
	})
	_ = gl.TestConnection(ctx)
	mu.Lock()
	if leakedAuth != "" || leakedPrivToken != "" {
		t.Fatalf("GitLabClient leaked auth headers on cross-host redirect: auth=%q priv=%q", leakedAuth, leakedPrivToken)
	}
	mu.Unlock()

	// Redirect cap (max 10)
	if err := gh.doJSON(ctx, http.MethodGet, "/loop", nil, nil); err == nil || !strings.Contains(err.Error(), "10 redirects") {
		t.Fatalf("expected redirect cap error after 10 redirects, got: %v", err)
	}
}

func TestGitHubClient_GHCLITokenCache(t *testing.T) {
	ghCLITokenCacheMu.Lock()
	origFetcher := ghCLITokenFetcher
	ghCLITokenCache = make(map[string]ghCLITokenCacheEntry)
	var calls atomic.Int32
	ghCLITokenFetcher = func(hostname string) string {
		calls.Add(1)
		return "gho_cached_token_123"
	}
	ghCLITokenCacheMu.Unlock()
	t.Cleanup(func() {
		ghCLITokenCacheMu.Lock()
		ghCLITokenFetcher = origFetcher
		ghCLITokenCache = make(map[string]ghCLITokenCacheEntry)
		ghCLITokenCacheMu.Unlock()
	})

	for i := 0; i < 5; i++ {
		if tok := githubTokenFromGHCLI("ghe.cache-test.local"); tok != "gho_cached_token_123" {
			t.Fatalf("call %d: got token %q, want gho_cached_token_123", i, tok)
		}
	}
	if c := calls.Load(); c != 1 {
		t.Fatalf("expected gh CLI token fetcher to run once (cached 60s), got %d calls", c)
	}
}

func TestGitHubClient_MergePullRequest_DeleteBranch(t *testing.T) {
	ctx := context.Background()

	var (
		merged     bool
		deletedRef string
		delete422  bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/repos/acme/app/pulls/7/merge":
			merged = true
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"merged":true}`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/pulls/7":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"head": map[string]any{
					"ref":  "feat/delete-me",
					"repo": map[string]any{"full_name": "acme/app"},
				},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/repos/acme/app/git/refs/heads/feat/delete-me":
			deletedRef = r.URL.Path
			if delete422 {
				w.WriteHeader(http.StatusUnprocessableEntity)
				_, _ = w.Write([]byte(`{"message":"Reference does not exist"}`))
				return
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewGitHubClient(InstanceConfig{
		BaseURL:    srv.URL,
		APIBaseURL: srv.URL,
		Token:      "ghp_merge_test",
	})

	if err := client.MergePullRequest(ctx, "acme/app", 7, MergePRRequest{
		Method:       "squash",
		DeleteBranch: true,
	}); err != nil {
		t.Fatalf("MergePullRequest DeleteBranch failed: %v", err)
	}
	if !merged || deletedRef != "/repos/acme/app/git/refs/heads/feat/delete-me" {
		t.Fatalf("expected merge + branch delete, got merged=%v deletedRef=%q", merged, deletedRef)
	}

	// Already auto-deleted (422) should still succeed cleanly.
	delete422 = true
	if err := client.MergePullRequest(ctx, "acme/app", 7, MergePRRequest{
		Method:       "merge",
		DeleteBranch: true,
	}); err != nil {
		t.Fatalf("MergePullRequest DeleteBranch with 422 should succeed, got: %v", err)
	}
}

func TestGitLabClient_MergePullRequest_RebaseAndValidation(t *testing.T) {
	ctx := context.Background()

	var (
		rebased     bool
		pollCount   atomic.Int32
		mergedCalls int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.EscapedPath()
		switch {
		case r.Method == http.MethodPut && p == "/api/v4/projects/acme%2Fapp/merge_requests/9/rebase":
			rebased = true
			w.WriteHeader(http.StatusAccepted)
			_, _ = w.Write([]byte(`{"rebase_in_progress":true}`))
		case r.Method == http.MethodGet && p == "/api/v4/projects/acme%2Fapp/merge_requests/9":
			n := pollCount.Add(1)
			inProg := n == 1
			_ = json.NewEncoder(w).Encode(map[string]any{
				"rebase_in_progress": inProg,
				"merge_error":        "",
			})
		case r.Method == http.MethodPut && p == "/api/v4/projects/acme%2Fapp/merge_requests/9/merge":
			mergedCalls++
			_, _ = w.Write([]byte(`{"iid":9,"state":"merged"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := NewGitLabClient(InstanceConfig{
		BaseURL: srv.URL,
		Token:   "glpat_rebase_test",
	})

	if err := client.MergePullRequest(ctx, "acme/app", 9, MergePRRequest{
		Method:       "rebase",
		DeleteBranch: true,
	}); err != nil {
		t.Fatalf("GitLab MergePullRequest rebase failed: %v", err)
	}
	if !rebased || pollCount.Load() < 2 || mergedCalls != 1 {
		t.Fatalf("expected rebase -> poll -> merge, got rebased=%v polls=%d merges=%d", rebased, pollCount.Load(), mergedCalls)
	}

	if err := client.MergePullRequest(ctx, "acme/app", 9, MergePRRequest{Method: "bogus"}); err == nil {
		t.Fatalf("expected unsupported merge method to fail")
	}
}

func TestPublishRelease_RejectsSymlinkChangelogEscape(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	outsideFile := filepath.Join(t.TempDir(), "outside.md")
	if err := os.WriteFile(outsideFile, []byte("untouched"), 0o600); err != nil {
		t.Fatal(err)
	}

	repoDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "symlink-repo"), "origin", "https://github.com/acme/app.git")
	syncTestConfigIdentity(t, repoDir)
	syncTestWriteFile(t, repoDir, "README.md", "# App\n")
	syncTestRunGit(t, repoDir, "add", "README.md")
	syncTestRunGit(t, repoDir, "commit", "-m", "feat: init")
	if err := os.Symlink(outsideFile, filepath.Join(repoDir, "CHANGELOG.md")); err != nil {
		t.Fatal(err)
	}

	res, pubErr := svc.PublishRelease(ctx, repoDir, PublishReleaseRequest{
		TagName:            "v1.0.0",
		Body:               "## v1.0.0\n- init",
		WriteChangelogFile: true,
	})
	if pubErr == nil || res.OK {
		t.Fatalf("expected PublishRelease to reject symlink CHANGELOG.md, got res=%+v err=%v", res, pubErr)
	}
	gotOutside, _ := os.ReadFile(outsideFile)
	if string(gotOutside) != "untouched" {
		t.Fatalf("outside symlink target was modified: %q", string(gotOutside))
	}
}

func TestRemoteURLSanitizationInForge(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	repoDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "cred-repo"), "origin", "https://oauth2:glpat_super_secret_999@gitlab.example.com/team/app.git")
	syncTestConfigIdentity(t, repoDir)
	syncTestWriteFile(t, repoDir, "README.md", "# test\n")
	syncTestRunGit(t, repoDir, "add", "README.md")
	syncTestRunGit(t, repoDir, "commit", "-m", "init")

	detected := svc.DetectRepo(ctx, repoDir)
	if strings.Contains(detected.RemoteURL, "glpat_super_secret_999") || strings.Contains(detected.RemoteURL, "oauth2:") {
		t.Fatalf("DetectRepo leaked embedded credentials in RemoteURL: %q", detected.RemoteURL)
	}
	if detected.RemoteURL != "https://gitlab.example.com/team/app.git" {
		t.Fatalf("unexpected sanitized DetectRepo RemoteURL: %q", detected.RemoteURL)
	}

	syncSt, err := svc.SyncStatus(ctx, repoDir, "")
	if err != nil {
		t.Fatalf("SyncStatus: %v", err)
	}
	if strings.Contains(syncSt.RemoteURL, "glpat_super_secret_999") || strings.Contains(syncSt.RemoteURL, "oauth2:") {
		t.Fatalf("SyncStatus leaked embedded credentials in RemoteURL: %q", syncSt.RemoteURL)
	}
	if syncSt.RemoteURL != "https://gitlab.example.com/team/app.git" {
		t.Fatalf("unexpected sanitized SyncStatus RemoteURL: %q", syncSt.RemoteURL)
	}
}

func TestParseRemoteURL_RedactsCredentialsInErrors(t *testing.T) {
	const secret = "s3cr3tTok3n_9988"
	cases := []struct {
		name string
		raw  string
	}{
		{name: "url.Parse control char", raw: "https://oauth2:" + secret + "\x7f@gitlab.example.com/org/repo.git"},
		{name: "url.Parse invalid escape", raw: "https://oauth2:" + secret + "%zz@gitlab.example.com/org/repo.git"},
		{name: "missing scheme", raw: "://oauth2:" + secret + "@gitlab.example.com/org/repo.git"},
		{name: "missing host", raw: "https://oauth2:" + secret + "@/org/repo.git"},
		{name: "unclosed ipv6 bracket", raw: "git:" + secret + "@[::1/org/repo.git"},
		{name: "missing colon after bracket", raw: "git:" + secret + "@[::1]extra:org/repo.git"},
		{name: "missing colon", raw: "git:" + secret + "@github.com"},
		{name: "slash before colon", raw: "org/" + "user:" + secret + "@host:repo.git"},
		{name: "backslash before colon", raw: `org\` + "user:" + secret + "@host:repo.git"},
		{name: "extra bracket in host", raw: "git:" + secret + "@[[::1]]:org/repo.git"},
		{name: "empty scp hostname", raw: "git:" + secret + "@:org/repo.git"},
		{name: "scp single segment path", raw: "git:" + secret + "@github.com:only-owner"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseRemoteURL(tc.raw)
			if err == nil {
				t.Fatalf("ParseRemoteURL(%q) expected error, got nil", tc.name)
			}
			if strings.Contains(err.Error(), secret) {
				t.Fatalf("ParseRemoteURL(%s) leaked secret in error: %v", tc.name, err)
			}
		})
	}
}

func TestStore_SSRFAndSchemeValidation(t *testing.T) {
	netguard.ClearSelfListenAddrs()
	t.Cleanup(netguard.ClearSelfListenAddrs)
	t.Setenv("ZENIT_OPS_PORT", "")
	t.Setenv("ZENIT_OPS_URL", "")

	store, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	badBaseURLs := []string{
		"ftp://user:secret_pass@git.example.com",
		"file:///etc/passwd",
		"ssh://git.example.com/org/repo.git",
		"gopher://169.254.169.254/",
		"http://169.254.169.254/latest/meta-data",
		"http://metadata.google.internal/computeMetadata/v1",
		"http://[fd00:ec2::254]/latest/meta-data",
		"http://[fe80::1]/",
		"http://100.100.100.200/",
		"http://2852039166/",
		"http://0xa9fea9fe/",
		"http://0.0.0.0:8080",
		"http://[::]:8080",
		"http://127.0.0.1:3333",
		"http://localhost:3333",
	}
	for _, raw := range badBaseURLs {
		_, err := store.Add(InstanceConfig{
			Provider: ProviderGitLab,
			BaseURL:  raw,
		})
		if err == nil {
			t.Errorf("Store.Add(BaseURL=%q) expected error, got nil", raw)
		} else if strings.Contains(err.Error(), "secret_pass") {
			t.Errorf("Store.Add(BaseURL=%q) leaked credentials in error: %v", raw, err)
		}
	}

	// Self-hosted private LAN and valid loopback non-self URLs remain allowed.
	privateInst, err := store.Add(InstanceConfig{
		Provider: ProviderGitLab,
		BaseURL:  "http://10.0.0.5:8080",
	})
	if err != nil {
		t.Fatalf("Store.Add private LAN URL should succeed: %v", err)
	}
	if _, err := store.Add(InstanceConfig{
		Provider: ProviderGitLab,
		BaseURL:  "http://127.0.0.1:18080",
	}); err != nil {
		t.Fatalf("Store.Add non-self loopback URL should succeed: %v", err)
	}

	// APIBaseURL validation on both Add and Update.
	for _, badAPI := range []string{
		"ftp://api.example.com",
		"http://169.254.169.254/latest/meta-data",
		"169.254.169.254/latest/meta-data",
		"http://metadata.google.internal",
		"http://0.0.0.0:8080",
		"http://127.0.0.1:3333/api",
	} {
		if _, err := store.Add(InstanceConfig{
			Provider:   ProviderGitLab,
			BaseURL:    "https://git.example.com",
			APIBaseURL: badAPI,
		}); err == nil {
			t.Errorf("Store.Add(APIBaseURL=%q) expected error, got nil", badAPI)
		}
		if _, err := store.Update(privateInst.ID, InstanceConfig{
			APIBaseURL: badAPI,
		}); err == nil {
			t.Errorf("Store.Update(APIBaseURL=%q) expected error, got nil", badAPI)
		}
	}

	// Dynamically registered self listen address is also rejected.
	netguard.RegisterSelfListenAddr("127.0.0.1:49123")
	if _, err := store.Add(InstanceConfig{
		Provider: ProviderGitLab,
		BaseURL:  "http://127.0.0.1:49123",
	}); err == nil {
		t.Errorf("expected registered self-listen address to be rejected")
	}
	if _, err := store.Update(privateInst.ID, InstanceConfig{
		BaseURL: "http://127.0.0.1:49123",
	}); err == nil {
		t.Errorf("expected Store.Update to reject registered self-listen address")
	}
}

func TestHTTPClient_BlocksSSRFRedirectsAndDirectDials(t *testing.T) {
	netguard.ClearSelfListenAddrs()
	t.Cleanup(netguard.ClearSelfListenAddrs)
	t.Setenv("ZENIT_OPS_PORT", "")
	t.Setenv("ZENIT_OPS_URL", "")

	var selfHits atomic.Int32
	selfSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		selfHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer selfSrv.Close()
	netguard.RegisterSelfListenAddr(selfSrv.Listener.Addr().String())

	targets := []string{
		"http://169.254.169.254/latest/meta-data",
		"http://metadata.google.internal/computeMetadata/v1/",
		"http://[fd00:ec2::254]/latest/meta-data",
		"http://0.0.0.0:8080/",
		"http://2852039166/",
		"file:///etc/passwd",
		selfSrv.URL + "/api/health",
	}

	redirectSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := r.URL.Query().Get("to")
		http.Redirect(w, r, target, http.StatusFound)
	}))
	defer redirectSrv.Close()

	client := newHardenedHTTPClient(5*time.Second, false, false)
	tr, ok := client.Transport.(*http.Transport)
	if !ok || tr == nil {
		t.Fatalf("expected *http.Transport, got %T", client.Transport)
	}
	if tr.Proxy != nil {
		t.Fatalf("expected hardened transport Proxy to be nil")
	}

	for _, target := range targets {
		t.Run("redirect_"+target, func(t *testing.T) {
			req, err := http.NewRequest(http.MethodGet, redirectSrv.URL+"/?to="+target, nil)
			if err != nil {
				t.Fatalf("NewRequest: %v", err)
			}
			// Ensure query string stays encoded even for special characters.
			q := req.URL.Query()
			q.Set("to", target)
			req.URL.RawQuery = q.Encode()

			resp, err := client.Do(req)
			if resp != nil {
				_ = resp.Body.Close()
			}
			if err == nil || !strings.Contains(err.Error(), "redirect blocked") {
				t.Fatalf("expected redirect to %q to be blocked, got err=%v", target, err)
			}
		})
	}

	// Direct dial (without redirect) to self-listen address and metadata IP must be blocked at DialContext.
	for _, direct := range []string{
		selfSrv.URL + "/api/health",
		"http://169.254.169.254/latest/meta-data",
		"http://metadata.google.internal/computeMetadata/v1/",
	} {
		resp, err := client.Get(direct)
		if resp != nil {
			_ = resp.Body.Close()
		}
		if err == nil {
			t.Fatalf("expected direct request to %q to be blocked by hardened transport", direct)
		}
	}

	if hits := selfHits.Load(); hits != 0 {
		t.Fatalf("self-listen server received %d requests; expected 0", hits)
	}
}

func TestRunServiceGitConfig_PreservesContextErrors(t *testing.T) {
	dir := t.TempDir()

	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := runServiceGitConfig(canceledCtx, dir, 5*time.Second, "secret", nil, false, "status"); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected errors.Is(err, context.Canceled), got: %v", err)
	}

	deadlineCtx, cancelDeadline := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancelDeadline()
	if _, err := runServiceGitConfig(deadlineCtx, dir, 5*time.Second, "secret", nil, false, "status"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected errors.Is(err, context.DeadlineExceeded), got: %v", err)
	}
}
