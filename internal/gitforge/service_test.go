package gitforge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
)

func initTempGitRepo(t *testing.T, dir, remoteName, remoteURL string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}

	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
		}
	}

	run("init")
	if remoteName != "" && remoteURL != "" {
		run("remote", "add", remoteName, remoteURL)
	}
	return dir
}

func TestDetectRepo_GitHubAndGitLabImplicit(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	ghRepo := initTempGitRepo(t, filepath.Join(t.TempDir(), "gh-app"), "origin", "git@github.com:Zenit-Hosting-de/zenit-ops.git")
	gotGH := svc.DetectRepo(ctx, ghRepo)
	if !gotGH.Detected {
		t.Fatalf("expected github.com repo to be detected, got error: %q", gotGH.Error)
	}
	if gotGH.Provider != ProviderGitHub {
		t.Fatalf("expected provider %q, got %q", ProviderGitHub, gotGH.Provider)
	}
	if gotGH.InstanceID != "" {
		t.Fatalf("expected empty InstanceID for implicit github.com, got %q", gotGH.InstanceID)
	}
	if gotGH.Owner != "Zenit-Hosting-de" || gotGH.Repo != "zenit-ops" || gotGH.FullPath != "Zenit-Hosting-de/zenit-ops" {
		t.Fatalf("unexpected parsed path: owner=%q repo=%q fullPath=%q", gotGH.Owner, gotGH.Repo, gotGH.FullPath)
	}
	if gotGH.WebURL != "https://github.com/Zenit-Hosting-de/zenit-ops" {
		t.Fatalf("unexpected WebURL: %q", gotGH.WebURL)
	}

	glRepo := initTempGitRepo(t, filepath.Join(t.TempDir(), "gl-app"), "origin", "https://gitlab.com/acme/platform/billing.git")
	gotGL := svc.DetectRepo(ctx, glRepo)
	if !gotGL.Detected {
		t.Fatalf("expected gitlab.com repo to be detected, got error: %q", gotGL.Error)
	}
	if gotGL.Provider != ProviderGitLab {
		t.Fatalf("expected provider %q, got %q", ProviderGitLab, gotGL.Provider)
	}
	if gotGL.Owner != "acme/platform" || gotGL.Repo != "billing" || gotGL.FullPath != "acme/platform/billing" {
		t.Fatalf("unexpected parsed gitlab path: owner=%q repo=%q fullPath=%q", gotGL.Owner, gotGL.Repo, gotGL.FullPath)
	}
	if gotGL.WebURL != "https://gitlab.com/acme/platform/billing" {
		t.Fatalf("unexpected gitlab WebURL: %q", gotGL.WebURL)
	}
}

func TestDetectRepo_CustomSelfHostedGitLabAndNestedSubgroup(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	added, err := svc.Store().Add(InstanceConfig{
		Name:     "Zenit GitLab",
		Provider: ProviderGitLab,
		BaseURL:  "https://git.zenit-hosting.de",
		Token:    "glpat-test-secret-123456",
	})
	if err != nil {
		t.Fatalf("Store.Add: %v", err)
	}

	repoDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "api"), "origin", "git@git.zenit-hosting.de:zenit/core/api.git")
	got := svc.DetectRepo(ctx, repoDir)
	if !got.Detected {
		t.Fatalf("expected self-hosted GitLab repo to be detected, got error: %q", got.Error)
	}
	if got.Provider != ProviderGitLab {
		t.Fatalf("expected provider %q, got %q", ProviderGitLab, got.Provider)
	}
	if got.InstanceID != added.ID {
		t.Fatalf("expected InstanceID %q, got %q", added.ID, got.InstanceID)
	}
	if got.InstanceName != "Zenit GitLab" {
		t.Fatalf("expected InstanceName %q, got %q", "Zenit GitLab", got.InstanceName)
	}
	if !got.HasAuth {
		t.Fatalf("expected HasAuth=true for instance with PAT")
	}
	if got.Owner != "zenit/core" || got.Repo != "api" || got.FullPath != "zenit/core/api" {
		t.Fatalf("unexpected subgroup parsing: owner=%q repo=%q fullPath=%q", got.Owner, got.Repo, got.FullPath)
	}
	if got.WebURL != "https://git.zenit-hosting.de/zenit/core/api" {
		t.Fatalf("unexpected WebURL: %q", got.WebURL)
	}
}

func TestDetectRepo_UnknownCustomHostReturnsHelpfulMessage(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	repoDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "unknown"), "origin", "git@git.company.internal:infra/core.git")
	got := svc.DetectRepo(ctx, repoDir)
	if got.Detected {
		t.Fatalf("expected Detected=false for unregistered custom host, got true")
	}
	if !strings.Contains(got.Error, "Unbekannter Git-Host 'git.company.internal'") {
		t.Fatalf("expected helpful German error naming host, got: %q", got.Error)
	}
	if !strings.Contains(got.Error, "/git-forge") {
		t.Fatalf("expected error to direct user to /git-forge, got: %q", got.Error)
	}
	if got.FullPath != "infra/core" {
		t.Fatalf("expected parsed FullPath even when host is unknown, got %q", got.FullPath)
	}
}

func TestDetectRepo_FallbackToFirstNonOriginRemote(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	repoDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "upstream-only"), "upstream", "https://github.com/org/service.git")
	got := svc.DetectRepo(ctx, repoDir)
	if !got.Detected {
		t.Fatalf("expected fallback to first remote to succeed, got error: %q", got.Error)
	}
	if got.FullPath != "org/service" {
		t.Fatalf("expected FullPath org/service, got %q", got.FullPath)
	}
}

func TestDetectWorkspace_MultiLayerAndSingleRepo(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	_, err = svc.Store().Add(InstanceConfig{
		Name:     "Zenit GitLab",
		Provider: ProviderGitLab,
		BaseURL:  "https://git.zenit-hosting.de",
		Token:    "glpat-workspace-token-9999",
	})
	if err != nil {
		t.Fatalf("Store.Add: %v", err)
	}

	rootDir := t.TempDir()
	backendDir := initTempGitRepo(t, filepath.Join(rootDir, "backend"), "origin", "git@git.zenit-hosting.de:zenit/core/backend.git")
	frontendDir := initTempGitRepo(t, filepath.Join(rootDir, "frontend"), "origin", "https://github.com/Zenit-Hosting-de/zenit-frontend.git")
	missingDir := filepath.Join(rootDir, "missing-service")

	ws := config.Workspace{
		ID:   "ws-multi",
		Name: "Zenit Stack",
		Path: rootDir,
		Layers: []config.LayerConfig{
			{ID: "layer-backend", Name: "Backend API", Role: "backend", Path: "backend"},
			{ID: "layer-frontend", Name: "Frontend Panel", Role: "frontend", Path: "frontend"},
			{ID: "layer-missing", Name: "Missing Worker", Role: "worker", Path: "missing-service"},
		},
	}

	results := svc.DetectWorkspace(ctx, ws)
	if len(results) != 3 {
		t.Fatalf("expected 3 layer results, got %d", len(results))
	}

	if results[0].LayerID != "layer-backend" || results[0].LayerName != "Backend API" {
		t.Fatalf("unexpected layer 0 metadata: %+v", results[0])
	}
	if !results[0].Detected || results[0].Provider != ProviderGitLab || results[0].FullPath != "zenit/core/backend" {
		t.Fatalf("unexpected layer 0 detection: %+v", results[0])
	}
	if results[0].RepoPath != backendDir {
		t.Fatalf("expected layer 0 path %q, got %q", backendDir, results[0].RepoPath)
	}

	if results[1].LayerID != "layer-frontend" || results[1].LayerName != "Frontend Panel" {
		t.Fatalf("unexpected layer 1 metadata: %+v", results[1])
	}
	if !results[1].Detected || results[1].Provider != ProviderGitHub || results[1].FullPath != "Zenit-Hosting-de/zenit-frontend" {
		t.Fatalf("unexpected layer 1 detection: %+v", results[1])
	}
	if results[1].RepoPath != frontendDir {
		t.Fatalf("expected layer 1 path %q, got %q", frontendDir, results[1].RepoPath)
	}

	if results[2].LayerID != "layer-missing" || results[2].Detected || results[2].Error == "" {
		t.Fatalf("expected layer 2 to fail cleanly, got: %+v", results[2])
	}
	if results[2].RepoPath != missingDir {
		t.Fatalf("expected layer 2 path %q, got %q", missingDir, results[2].RepoPath)
	}

	// Single-repo workspace without layers
	singleWS := config.Workspace{
		ID:   "ws-single",
		Name: "Single Repo",
		Path: frontendDir,
	}
	singleRes := svc.DetectWorkspace(ctx, singleWS)
	if len(singleRes) != 1 {
		t.Fatalf("expected 1 result for single-repo workspace, got %d", len(singleRes))
	}
	if singleRes[0].LayerID != "root" || singleRes[0].LayerName != "Single Repo" || !singleRes[0].Detected {
		t.Fatalf("unexpected single workspace result: %+v", singleRes[0])
	}
}

func TestTestInstance_UpdatesCachedUsernameInStore(t *testing.T) {
	ctx := context.Background()

	const expectedToken = "glpat-live-test-token-4242"
	var gotPrivateToken string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPrivateToken = r.Header.Get("PRIVATE-TOKEN")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v4/user":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":       42,
				"username": "zenit-bot",
				"name":     "Zenit Automation",
			})
		case "/api/v4/version":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"version": "17.5.1",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	added, err := svc.Store().Add(InstanceConfig{
		Name:     "Local Mock GitLab",
		Provider: ProviderGitLab,
		BaseURL:  srv.URL,
		Token:    expectedToken,
	})
	if err != nil {
		t.Fatalf("Store.Add: %v", err)
	}
	if added.Username != "" {
		t.Fatalf("expected empty initial username, got %q", added.Username)
	}

	res, err := svc.TestInstance(ctx, added.ID)
	if err != nil {
		t.Fatalf("TestInstance returned error: %v", err)
	}
	if !res.OK {
		t.Fatalf("expected res.OK=true, got error: %q", res.Error)
	}
	if res.Username != "zenit-bot" {
		t.Fatalf("expected username 'zenit-bot', got %q", res.Username)
	}
	if res.Version != "17.5.1" {
		t.Fatalf("expected version '17.5.1', got %q", res.Version)
	}
	if gotPrivateToken != expectedToken {
		t.Fatalf("expected PRIVATE-TOKEN %q, got %q", expectedToken, gotPrivateToken)
	}

	stored, ok := svc.Store().Get(added.ID)
	if !ok {
		t.Fatalf("expected instance %q in store", added.ID)
	}
	if stored.Username != "zenit-bot" {
		t.Fatalf("expected cached username 'zenit-bot' in store, got %q", stored.Username)
	}
	if stored.Token != "" {
		t.Fatalf("expected masked token in Store.Get, got non-empty token")
	}
}

func TestClientForInstanceAndResolveClient(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	added, err := svc.Store().Add(InstanceConfig{
		Name:     "Corp GitLab",
		Provider: ProviderGitLab,
		BaseURL:  "https://git.zenit-hosting.de",
		Token:    "glpat-super-secret-9876",
	})
	if err != nil {
		t.Fatalf("Store.Add: %v", err)
	}

	client, masked, err := svc.ClientForInstance(added.ID)
	if err != nil {
		t.Fatalf("ClientForInstance: %v", err)
	}
	if client.Provider() != ProviderGitLab {
		t.Fatalf("expected gitlab client, got %q", client.Provider())
	}
	if masked.Token != "" || !masked.HasToken || masked.TokenHint == "" {
		t.Fatalf("expected masked instance config, got token=%q hasToken=%v hint=%q", masked.Token, masked.HasToken, masked.TokenHint)
	}

	// Explicit instanceID + fullPathOverride without repoPath
	resolvedClient, detected, err := svc.ResolveClient(ctx, "", added.ID, "zenit/core/daemon")
	if err != nil {
		t.Fatalf("ResolveClient explicit: %v", err)
	}
	if resolvedClient.Provider() != ProviderGitLab {
		t.Fatalf("expected gitlab client, got %q", resolvedClient.Provider())
	}
	if !detected.Detected || detected.FullPath != "zenit/core/daemon" || detected.Owner != "zenit/core" || detected.Repo != "daemon" {
		t.Fatalf("unexpected resolved repo: %+v", detected)
	}
	if detected.WebURL != "https://git.zenit-hosting.de/zenit/core/daemon" {
		t.Fatalf("unexpected WebURL: %q", detected.WebURL)
	}

	// Implicit github.com resolution from repoPath
	ghDir := initTempGitRepo(t, filepath.Join(t.TempDir(), "gh"), "origin", "https://github.com/octocat/hello-world.git")
	ghClient, ghDetected, err := svc.ResolveClient(ctx, ghDir, "", "")
	if err != nil {
		t.Fatalf("ResolveClient implicit github: %v", err)
	}
	if ghClient.Provider() != ProviderGitHub {
		t.Fatalf("expected github client, got %q", ghClient.Provider())
	}
	if ghDetected.FullPath != "octocat/hello-world" {
		t.Fatalf("expected octocat/hello-world, got %q", ghDetected.FullPath)
	}
}

func TestCloneRepo_ValidationAndHTTPAuthArgs(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	parent := t.TempDir()

	if _, err := svc.CloneRepo(ctx, "", "file:///etc/passwd", parent, "evil"); err == nil {
		t.Fatalf("expected file:// cloneURL to be rejected")
	}
	if _, err := svc.CloneRepo(ctx, "", "https://github.com/a/b.git", filepath.Join(parent, "does-not-exist"), "b"); err == nil {
		t.Fatalf("expected missing targetParentDir to be rejected")
	}
	if _, err := svc.CloneRepo(ctx, "", "https://github.com/a/b.git", parent, "../escape"); err == nil {
		t.Fatalf("expected path traversal '..' in folderName to be rejected")
	}
	if _, err := svc.CloneRepo(ctx, "", "https://github.com/a/b.git", parent, "nested/dir"); err == nil {
		t.Fatalf("expected '/' in folderName to be rejected")
	}

	ghCfg, err := buildGitHTTPAuthConfig(InstanceConfig{
		Provider:           ProviderGitHub,
		BaseURL:            "https://github.com",
		Token:              "ghp_secret123",
		InsecureSkipVerify: true,
	}, "https://github.com/org/repo.git")
	if err != nil {
		t.Fatalf("buildGitHTTPAuthConfig GitHub failed: %v", err)
	}
	wantGHAuth := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:ghp_secret123"))
	if len(ghCfg) != 3 ||
		ghCfg[0].Key != "credential.helper" || ghCfg[0].Value != "" ||
		ghCfg[1].Key != "http.https://github.com/.extraHeader" || ghCfg[1].Value != wantGHAuth ||
		ghCfg[2].Key != "http.https://github.com/.sslVerify" || ghCfg[2].Value != "false" {
		t.Fatalf("unexpected GitHub HTTP auth config: %#v", ghCfg)
	}

	glCfg, err := buildGitHTTPAuthConfig(InstanceConfig{
		Provider: ProviderGitLab,
		BaseURL:  "https://git.zenit-hosting.de",
		Token:    "glpat_secret456",
	}, "https://git.zenit-hosting.de/zenit/core/api.git")
	if err != nil {
		t.Fatalf("buildGitHTTPAuthConfig GitLab failed: %v", err)
	}
	wantGLAuth := "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("oauth2:glpat_secret456"))
	if len(glCfg) != 2 ||
		glCfg[0].Key != "credential.helper" || glCfg[0].Value != "" ||
		glCfg[1].Key != "http.https://git.zenit-hosting.de/.extraHeader" || glCfg[1].Value != wantGLAuth {
		t.Fatalf("unexpected GitLab HTTP auth config: %#v", glCfg)
	}

	sshCfg, err := buildGitHTTPAuthConfig(InstanceConfig{
		Provider: ProviderGitLab,
		BaseURL:  "https://git.zenit-hosting.de",
		Token:    "glpat_secret456",
	}, "git@git.zenit-hosting.de:zenit/core/api.git")
	if err != nil || len(sshCfg) != 0 {
		t.Fatalf("expected no HTTP auth config for SSH URL, got: %#v (err=%v)", sshCfg, err)
	}
}
