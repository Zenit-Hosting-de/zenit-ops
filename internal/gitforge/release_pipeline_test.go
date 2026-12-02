package gitforge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func relPipeTestRunGit(t *testing.T, dir string, env map[string]string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GCM_INTERACTIVE=never",
		"LC_ALL=C",
	)
	for k, v := range env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func relPipeTestInitRepo(t *testing.T, dir, remoteURL string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	relPipeTestRunGit(t, dir, nil, "init", "-b", "main")
	relPipeTestRunGit(t, dir, nil, "config", "user.name", "Zenit Tester")
	relPipeTestRunGit(t, dir, nil, "config", "user.email", "tester@zenit-hosting.de")
	if remoteURL != "" {
		relPipeTestRunGit(t, dir, nil, "remote", "add", "origin", remoteURL)
	}
	return dir
}

func relPipeTestInitBareRemote(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir bare %s: %v", dir, err)
	}
	relPipeTestRunGit(t, dir, nil, "init", "--bare", "-b", "main")
	return dir
}

func relPipeTestCommitFile(t *testing.T, repoDir, relPath, content, message string, when time.Time) string {
	t.Helper()
	full := filepath.Join(repoDir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir parent for %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
	relPipeTestRunGit(t, repoDir, nil, "add", "--", relPath)
	ts := when.UTC().Format(time.RFC3339)
	relPipeTestRunGit(t, repoDir, map[string]string{
		"GIT_AUTHOR_DATE":    ts,
		"GIT_COMMITTER_DATE": ts,
	}, "commit", "-m", message)
	return relPipeTestRunGit(t, repoDir, nil, "rev-parse", "HEAD")
}

func relPipeTestTag(t *testing.T, repoDir, tag, message string, when time.Time) {
	t.Helper()
	ts := when.UTC().Format(time.RFC3339)
	relPipeTestRunGit(t, repoDir, map[string]string{
		"GIT_AUTHOR_DATE":    ts,
		"GIT_COMMITTER_DATE": ts,
	}, "tag", "-a", tag, "-m", message)
}

func TestBuildReleaseChangelog_InitialNoTagsAndExistingChangelog(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	repoDir := relPipeTestInitRepo(t, filepath.Join(t.TempDir(), "fresh-app"), "https://github.com/acme/fresh-app.git")
	baseTime := time.Date(2026, 11, 1, 10, 0, 0, 0, time.UTC)

	largeChangelog := "# Changelog\n\n" + strings.Repeat("Änderungseintrag Zeile für Testzwecke.\n", 600)
	relPipeTestCommitFile(t, repoDir, "CHANGELOG.md", largeChangelog, "docs: add initial changelog", baseTime)
	relPipeTestCommitFile(t, repoDir, "app.go", "package main\n", "feat(core): initial bootstrap", baseTime.Add(time.Minute))
	relPipeTestCommitFile(t, repoDir, "fix.go", "package main\n", "fix: handle empty config", baseTime.Add(2*time.Minute))

	res, err := svc.BuildReleaseChangelog(ctx, repoDir, ChangelogRequest{})
	if err != nil {
		t.Fatalf("BuildReleaseChangelog: %v", err)
	}

	if res.RepoName != "fresh-app" {
		t.Fatalf("expected RepoName 'fresh-app', got %q", res.RepoName)
	}
	if res.LatestTag != "" {
		t.Fatalf("expected empty LatestTag when no tags exist, got %q", res.LatestTag)
	}
	if len(res.Tags) != 0 {
		t.Fatalf("expected 0 tags, got %v", res.Tags)
	}
	if res.BumpOptions.Patch != "v0.1.0" || res.BumpOptions.Minor != "v0.1.0" ||
		res.BumpOptions.Major != "v1.0.0" || res.BumpOptions.Prerelease != "v0.1.0-rc.1" ||
		res.BumpOptions.Recommended != "v0.1.0" {
		t.Fatalf("unexpected no-tag bump options: %+v", res.BumpOptions)
	}
	if res.NextTag != "v0.1.0" {
		t.Fatalf("expected NextTag v0.1.0, got %q", res.NextTag)
	}
	if res.CompareURL != "" {
		t.Fatalf("expected empty CompareURL without fromTag, got %q", res.CompareURL)
	}
	if !res.HasChangelogFile {
		t.Fatalf("expected HasChangelogFile=true")
	}
	if res.ChangelogFilePath != filepath.Join(repoDir, "CHANGELOG.md") {
		t.Fatalf("unexpected ChangelogFilePath: %q", res.ChangelogFilePath)
	}
	if len(res.ExistingChangelog) == 0 || len(res.ExistingChangelog) > relPipeMaxExistingChangelogBytes {
		t.Fatalf("expected ExistingChangelog capped at <= 16KB, got %d bytes", len(res.ExistingChangelog))
	}
	if res.FeatureCount != 1 || res.FixCount != 1 || res.BreakingCount != 0 {
		t.Fatalf("unexpected counts: breaking=%d feat=%d fix=%d", res.BreakingCount, res.FeatureCount, res.FixCount)
	}
}

func TestBuildReleaseChangelog_SemVerBumpsGroupingAndCompareURLs(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	_, err = svc.Store().Add(InstanceConfig{
		Name:     "Zenit GitLab",
		Provider: ProviderGitLab,
		BaseURL:  "https://git.zenit-hosting.de",
		Token:    "glpat-changelog-token-1234",
	})
	if err != nil {
		t.Fatalf("Store.Add: %v", err)
	}

	t.Run("GitLabBreakingAndAllSections", func(t *testing.T) {
		repoDir := relPipeTestInitRepo(t, filepath.Join(t.TempDir(), "api"), "git@git.zenit-hosting.de:zenit/core/api.git")
		baseTime := time.Date(2026, 11, 10, 8, 0, 0, 0, time.UTC)

		relPipeTestCommitFile(t, repoDir, "README.md", "# API\n", "chore: initial commit", baseTime)
		relPipeTestTag(t, repoDir, "v1.2.3", "Release v1.2.3", baseTime.Add(time.Minute))

		relPipeTestCommitFile(t, repoDir, "auth.go", "package api\n", "feat(auth)!: drop legacy v1 tokens", baseTime.Add(2*time.Minute))
		relPipeTestCommitFile(t, repoDir, "webhook.go", "package api\n", "BREAKING CHANGE: remove deprecated webhook schema", baseTime.Add(3*time.Minute))
		relPipeTestCommitFile(t, repoDir, "ui.go", "package api\n", "feat(ui): add release wizard", baseTime.Add(4*time.Minute))
		relPipeTestCommitFile(t, repoDir, "store.go", "package api\n", "fix(store): guard against nil map", baseTime.Add(5*time.Minute))
		relPipeTestCommitFile(t, repoDir, "tls.go", "package api\n", "security(tls): enforce TLS 1.3 minimum", baseTime.Add(6*time.Minute))
		relPipeTestCommitFile(t, repoDir, "parser.go", "package api\n", "perf(parser): avoid extra slice copies", baseTime.Add(7*time.Minute))
		relPipeTestCommitFile(t, repoDir, "docs.md", "# Docs\n", "docs: add upgrade instructions", baseTime.Add(8*time.Minute))
		relPipeTestCommitFile(t, repoDir, "deps.txt", "go 1.24\n", "chore(deps): bump dependencies", baseTime.Add(9*time.Minute))

		res, err := svc.BuildReleaseChangelog(ctx, repoDir, ChangelogRequest{})
		if err != nil {
			t.Fatalf("BuildReleaseChangelog: %v", err)
		}

		if res.LatestTag != "v1.2.3" {
			t.Fatalf("expected LatestTag v1.2.3, got %q", res.LatestTag)
		}
		if res.BumpOptions.Patch != "v1.2.4" || res.BumpOptions.Minor != "v1.3.0" ||
			res.BumpOptions.Major != "v2.0.0" || res.BumpOptions.Prerelease != "v1.3.0-rc.1" ||
			res.BumpOptions.Recommended != "v2.0.0" {
			t.Fatalf("unexpected bump options: %+v", res.BumpOptions)
		}
		if res.NextTag != "v2.0.0" {
			t.Fatalf("expected NextTag v2.0.0, got %q", res.NextTag)
		}
		if !strings.Contains(res.BumpOptions.Reason, "Breaking") {
			t.Fatalf("expected Reason to mention Breaking Changes, got %q", res.BumpOptions.Reason)
		}
		if res.BreakingCount != 2 || res.FeatureCount != 1 || res.FixCount != 1 {
			t.Fatalf("unexpected counts: breaking=%d feat=%d fix=%d", res.BreakingCount, res.FeatureCount, res.FixCount)
		}

		wantCompare := "https://git.zenit-hosting.de/zenit/core/api/-/compare/v1.2.3...v2.0.0"
		if res.CompareURL != wantCompare {
			t.Fatalf("expected GitLab CompareURL %q, got %q", wantCompare, res.CompareURL)
		}

		for _, mustContain := range []string{
			"## v2.0.0",
			"### Breaking Changes",
			"### Neue Features",
			"### Fehlerbehebungen",
			"### Sicherheit",
			"### Refactoring & Performance",
			"### Dokumentation",
			"### Sonstige Änderungen",
			"**Vollständiger Vergleich:** [v1.2.3...v2.0.0](" + wantCompare + ")",
			"**auth:** drop legacy v1 tokens",
			"**ui:** add release wizard",
			"**store:** guard against nil map",
			"**tls:** enforce TLS 1.3 minimum",
		} {
			if !strings.Contains(res.Markdown, mustContain) {
				t.Fatalf("expected Markdown to contain %q, got:\n%s", mustContain, res.Markdown)
			}
		}

		// Verify explicit bump selectors
		patchRes, err := svc.BuildReleaseChangelog(ctx, repoDir, ChangelogRequest{Bump: "patch"})
		if err != nil || patchRes.NextTag != "v1.2.4" {
			t.Fatalf("expected Bump=patch -> v1.2.4, got %q (err=%v)", patchRes.NextTag, err)
		}
		minorRes, err := svc.BuildReleaseChangelog(ctx, repoDir, ChangelogRequest{Bump: "minor"})
		if err != nil || minorRes.NextTag != "v1.3.0" {
			t.Fatalf("expected Bump=minor -> v1.3.0, got %q (err=%v)", minorRes.NextTag, err)
		}
		preRes, err := svc.BuildReleaseChangelog(ctx, repoDir, ChangelogRequest{Bump: "prerelease"})
		if err != nil || preRes.NextTag != "v1.3.0-rc.1" {
			t.Fatalf("expected Bump=prerelease -> v1.3.0-rc.1, got %q (err=%v)", preRes.NextTag, err)
		}
		customRes, err := svc.BuildReleaseChangelog(ctx, repoDir, ChangelogRequest{NextTag: "v2.1.0-beta.1"})
		if err != nil || customRes.NextTag != "v2.1.0-beta.1" {
			t.Fatalf("expected explicit NextTag v2.1.0-beta.1, got %q (err=%v)", customRes.NextTag, err)
		}
	})

	t.Run("GitHubNoVPrefixMinorAndCompareURL", func(t *testing.T) {
		repoDir := relPipeTestInitRepo(t, filepath.Join(t.TempDir(), "zenit-ops"), "https://github.com/Zenit-Hosting-de/zenit-ops.git")
		baseTime := time.Date(2026, 11, 15, 12, 0, 0, 0, time.UTC)

		relPipeTestCommitFile(t, repoDir, "README.md", "# Ops\n", "chore: init", baseTime)
		relPipeTestTag(t, repoDir, "2.4.1", "Release 2.4.1", baseTime.Add(time.Minute))
		relPipeTestCommitFile(t, repoDir, "metrics.go", "package ops\n", "feat: add release metrics", baseTime.Add(2*time.Minute))

		res, err := svc.BuildReleaseChangelog(ctx, repoDir, ChangelogRequest{})
		if err != nil {
			t.Fatalf("BuildReleaseChangelog: %v", err)
		}

		if res.BumpOptions.Patch != "2.4.2" || res.BumpOptions.Minor != "2.5.0" ||
			res.BumpOptions.Major != "3.0.0" || res.BumpOptions.Prerelease != "2.5.0-rc.1" ||
			res.BumpOptions.Recommended != "2.5.0" {
			t.Fatalf("expected SemVer without 'v' prefix, got: %+v", res.BumpOptions)
		}
		wantCompare := "https://github.com/Zenit-Hosting-de/zenit-ops/compare/2.4.1...2.5.0"
		if res.CompareURL != wantCompare {
			t.Fatalf("expected GitHub CompareURL %q, got %q", wantCompare, res.CompareURL)
		}
	})

	t.Run("FixOnlyPatchAndPrereleaseIncrement", func(t *testing.T) {
		repoDir := relPipeTestInitRepo(t, filepath.Join(t.TempDir(), "patch-repo"), "https://github.com/acme/patch-repo.git")
		baseTime := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)

		relPipeTestCommitFile(t, repoDir, "main.go", "package main\n", "chore: init", baseTime)
		relPipeTestTag(t, repoDir, "v1.3.0-rc.1", "RC 1", baseTime.Add(time.Minute))
		relPipeTestCommitFile(t, repoDir, "bug.go", "package main\n", "fix: resolve race condition", baseTime.Add(2*time.Minute))

		res, err := svc.BuildReleaseChangelog(ctx, repoDir, ChangelogRequest{})
		if err != nil {
			t.Fatalf("BuildReleaseChangelog: %v", err)
		}

		if res.BumpOptions.Patch != "v1.3.0" || res.BumpOptions.Prerelease != "v1.3.0-rc.2" || res.BumpOptions.Recommended != "v1.3.0" {
			t.Fatalf("unexpected prerelease bump options: %+v", res.BumpOptions)
		}
	})
}

func TestCreateAndPushTag_CreateValidateAndPushToBareRemote(t *testing.T) {
	ctx := context.Background()
	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	bareDir := relPipeTestInitBareRemote(t, filepath.Join(t.TempDir(), "remote.git"))
	repoDir := relPipeTestInitRepo(t, filepath.Join(t.TempDir(), "local"), bareDir)
	baseTime := time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC)

	headSHA := relPipeTestCommitFile(t, repoDir, "main.go", "package main\n", "feat: initial", baseTime)
	relPipeTestRunGit(t, repoDir, nil, "push", "-u", "origin", "main")

	// 1. Validate invalid tag names & TargetRef
	invalidTags := []string{
		"",
		"   ",
		"-v1.0.0",
		"v1..0",
		"v1 0",
		"v1~0",
		"v1^0",
		"v1:0",
		"v1\\0",
		"v1\n0",
		"v1.0.lock",
		"/v1.0.0",
	}
	for _, bad := range invalidTags {
		res, err := svc.CreateAndPushTag(ctx, repoDir, CreateTagRequest{TagName: bad})
		if err == nil || res.OK {
			t.Fatalf("expected invalid tag %q to fail, got res=%+v err=%v", bad, res, err)
		}
	}
	if _, err := svc.CreateAndPushTag(ctx, repoDir, CreateTagRequest{TagName: "v1.0.0", TargetRef: "-bad"}); err == nil {
		t.Fatalf("expected invalid TargetRef '-bad' to fail")
	}

	// 2. Create annotated tag locally (Push: false)
	res, err := svc.CreateAndPushTag(ctx, repoDir, CreateTagRequest{
		TagName:   "v1.0.0",
		Message:   "Release v1.0.0",
		Annotated: true,
		Push:      false,
	})
	if err != nil {
		t.Fatalf("CreateAndPushTag local: %v", err)
	}
	if !res.OK || !res.Annotated || res.Pushed || res.CommitSHA != headSHA {
		t.Fatalf("unexpected local tag result: %+v (want SHA %s)", res, headSHA)
	}
	if objType := relPipeTestRunGit(t, repoDir, nil, "cat-file", "-t", "refs/tags/v1.0.0"); objType != "tag" {
		t.Fatalf("expected annotated tag object type 'tag', got %q", objType)
	}

	// 3. Re-creating existing tag with Push: false returns clear German error
	dupRes, dupErr := svc.CreateAndPushTag(ctx, repoDir, CreateTagRequest{
		TagName:   "v1.0.0",
		Annotated: true,
		Push:      false,
	})
	if dupErr == nil || dupRes.OK || !strings.Contains(dupErr.Error(), "existiert bereits") {
		t.Fatalf("expected German duplicate tag error, got res=%+v err=%v", dupRes, dupErr)
	}

	// 4. Existing tag with Push: true skips re-creation and pushes existing tag to remote
	pushExistingRes, err := svc.CreateAndPushTag(ctx, repoDir, CreateTagRequest{
		TagName: "v1.0.0",
		Push:    true,
	})
	if err != nil {
		t.Fatalf("CreateAndPushTag push existing: %v", err)
	}
	if !pushExistingRes.OK || !pushExistingRes.Pushed || !pushExistingRes.Annotated || pushExistingRes.CommitSHA != headSHA {
		t.Fatalf("unexpected push-existing result: %+v", pushExistingRes)
	}
	remoteTagSHA := relPipeTestRunGit(t, bareDir, nil, "rev-list", "-n", "1", "refs/tags/v1.0.0")
	if remoteTagSHA != headSHA {
		t.Fatalf("expected bare remote tag v1.0.0 -> %s, got %s", headSHA, remoteTagSHA)
	}

	// 5. Lightweight tag creation + immediate push
	lwRes, err := svc.CreateAndPushTag(ctx, repoDir, CreateTagRequest{
		TagName:   "v1.0.0-lw",
		Annotated: false,
		Message:   "",
		Push:      true,
	})
	if err != nil {
		t.Fatalf("CreateAndPushTag lightweight: %v", err)
	}
	if !lwRes.OK || lwRes.Annotated || !lwRes.Pushed || lwRes.CommitSHA != headSHA {
		t.Fatalf("unexpected lightweight tag result: %+v", lwRes)
	}
	if objType := relPipeTestRunGit(t, repoDir, nil, "cat-file", "-t", "refs/tags/v1.0.0-lw"); objType != "commit" {
		t.Fatalf("expected lightweight tag object type 'commit', got %q", objType)
	}
	if remoteLW := relPipeTestRunGit(t, bareDir, nil, "rev-list", "-n", "1", "refs/tags/v1.0.0-lw"); remoteLW != headSHA {
		t.Fatalf("expected bare remote lightweight tag -> %s, got %s", headSHA, remoteLW)
	}
}

func TestCreateAndPushTag_HTTPAuthHeaderAndSecretRedaction(t *testing.T) {
	ctx := context.Background()
	const secretToken = "glpat-super-secret-tag-token-9876"
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("oauth2:"+secretToken))

	var gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusForbidden)
		// Deliberately echo secret back to verify redaction
		_, _ = fmt.Fprintf(w, "access denied for token %s", secretToken)
	}))
	defer srv.Close()

	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	added, err := svc.Store().Add(InstanceConfig{
		Name:     "Mock Self-Hosted GitLab",
		Provider: ProviderGitLab,
		BaseURL:  srv.URL,
		Token:    secretToken,
	})
	if err != nil {
		t.Fatalf("Store.Add: %v", err)
	}

	repoDir := relPipeTestInitRepo(t, filepath.Join(t.TempDir(), "http-tag-repo"), srv.URL+"/zenit/api.git")
	relPipeTestCommitFile(t, repoDir, "README.md", "# API\n", "feat: init", time.Now())

	res, err := svc.CreateAndPushTag(ctx, repoDir, CreateTagRequest{
		InstanceID: added.ID,
		TagName:    "v0.1.0",
		Annotated:  true,
		Push:       true,
	})
	if err == nil || res.OK {
		t.Fatalf("expected push to rejecting mock HTTP server to fail, got res=%+v", res)
	}
	if gotAuth != wantAuth {
		t.Fatalf("expected in-memory Basic Auth header %q, got %q", wantAuth, gotAuth)
	}
	if res.AuthUsed != "pat-https" {
		t.Fatalf("expected AuthUsed 'pat-https', got %q", res.AuthUsed)
	}
	if strings.Contains(err.Error(), secretToken) || strings.Contains(res.Output, secretToken) || strings.Contains(res.Error, secretToken) {
		t.Fatalf("secret token leaked in error/output: err=%q output=%q", err.Error(), res.Output)
	}

	// Ensure token was NEVER written to .git/config
	gitConfigBytes, readErr := os.ReadFile(filepath.Join(repoDir, ".git", "config"))
	if readErr != nil {
		t.Fatalf("read .git/config: %v", readErr)
	}
	if strings.Contains(string(gitConfigBytes), secretToken) {
		t.Fatalf("secret token must never be persisted to .git/config")
	}
}

func TestPublishRelease_EndToEndGitLab(t *testing.T) {
	ctx := context.Background()
	const glToken = "glpat-e2e-release-token-5555"

	var (
		gotMethod      string
		gotEscapedPath string
		gotToken       string
		gotPayload     map[string]any
		releaseCalls   int
	)

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		releaseCalls++
		gotMethod = r.Method
		gotEscapedPath = r.URL.EscapedPath()
		gotToken = r.Header.Get("PRIVATE-TOKEN")
		_ = json.NewDecoder(r.Body).Decode(&gotPayload)

		tagName, _ := gotPayload["tag_name"].(string)
		name, _ := gotPayload["name"].(string)
		desc, _ := gotPayload["description"].(string)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"tag_name":    tagName,
			"name":        name,
			"description": desc,
			"created_at":  "2026-12-02T17:00:00Z",
			"released_at": "2026-12-02T17:00:00Z",
			"_links": map[string]string{
				"self": srv.URL + "/zenit/core/api/-/releases/" + tagName,
			},
		})
	}))
	defer srv.Close()

	svc, err := NewService(t.TempDir())
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	added, err := svc.Store().Add(InstanceConfig{
		Name:     "Zenit Self-Hosted GitLab",
		Provider: ProviderGitLab,
		BaseURL:  srv.URL,
		Token:    glToken,
	})
	if err != nil {
		t.Fatalf("Store.Add: %v", err)
	}

	bareDir := relPipeTestInitBareRemote(t, filepath.Join(t.TempDir(), "remote.git"))
	repoDir := relPipeTestInitRepo(t, filepath.Join(t.TempDir(), "api"), bareDir)
	baseTime := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	relPipeTestCommitFile(t, repoDir, "README.md", "# API\n", "chore: initial release", baseTime)
	relPipeTestTag(t, repoDir, "v1.0.0", "Release v1.0.0", baseTime.Add(time.Minute))
	relPipeTestRunGit(t, repoDir, nil, "push", "-u", "origin", "main")
	relPipeTestRunGit(t, repoDir, nil, "push", "origin", "refs/tags/v1.0.0")

	relPipeTestCommitFile(t, repoDir, "pipeline.go", "package api\n", "feat(release): add end-to-end release pipeline", baseTime.Add(2*time.Minute))
	relPipeTestCommitFile(t, repoDir, "ui.go", "package api\n", "fix(ui): fix badge alignment", baseTime.Add(3*time.Minute))

	res, err := svc.PublishRelease(ctx, repoDir, PublishReleaseRequest{
		InstanceID:          added.ID,
		Repo:                "zenit/core/api",
		TagName:             "v1.1.0",
		WriteChangelogFile:  true,
		CommitChangelog:     true,
		PushBranch:          true,
		CreateTag:           true,
		PushTag:             true,
		PublishForgeRelease: true,
	})
	if err != nil {
		t.Fatalf("PublishRelease failed: %v (res=%+v)", err, res)
	}

	if !res.OK {
		t.Fatalf("expected res.OK=true, got %+v", res)
	}
	if res.TagName != "v1.1.0" || res.ReleaseName != "Release v1.1.0" {
		t.Fatalf("unexpected tag/name: %q / %q", res.TagName, res.ReleaseName)
	}
	if !res.ChangelogWritten || !res.PushedBranch || !res.CreatedTag || !res.PushedTag {
		t.Fatalf("expected all pipeline booleans true, got %+v", res)
	}
	if res.CommitSHA == "" {
		t.Fatalf("expected non-empty CommitSHA")
	}

	wantSteps := []string{"changelog", "commit", "push_branch", "create_tag", "push_tag", "forge_release"}
	if len(res.Steps) != len(wantSteps) {
		t.Fatalf("expected %d steps, got %d: %+v", len(wantSteps), len(res.Steps), res.Steps)
	}
	for i, wantStep := range wantSteps {
		if res.Steps[i].Step != wantStep || res.Steps[i].Status != "ok" {
			t.Fatalf("step %d: expected %q/ok, got %+v", i, wantStep, res.Steps[i])
		}
	}

	// Verify CHANGELOG.md content
	clBytes, err := os.ReadFile(filepath.Join(repoDir, "CHANGELOG.md"))
	if err != nil {
		t.Fatalf("read CHANGELOG.md: %v", err)
	}
	clText := string(clBytes)
	for _, want := range []string{
		"# Changelog",
		"## v1.1.0",
		"### Neue Features",
		"### Fehlerbehebungen",
		"add end-to-end release pipeline",
		"fix badge alignment",
	} {
		if !strings.Contains(clText, want) {
			t.Fatalf("CHANGELOG.md missing %q:\n%s", want, clText)
		}
	}

	// Verify changelog commit message & remote branch + tag
	headSubject := relPipeTestRunGit(t, repoDir, nil, "log", "-1", "--pretty=format:%s")
	if headSubject != "chore(release): prepare v1.1.0" {
		t.Fatalf("unexpected HEAD commit message: %q", headSubject)
	}
	remoteMainSHA := relPipeTestRunGit(t, bareDir, nil, "rev-parse", "refs/heads/main")
	remoteTagSHA := relPipeTestRunGit(t, bareDir, nil, "rev-list", "-n", "1", "refs/tags/v1.1.0")
	if remoteMainSHA != res.CommitSHA || remoteTagSHA != res.CommitSHA {
		t.Fatalf("remote refs mismatch: main=%s tag=%s want=%s", remoteMainSHA, remoteTagSHA, res.CommitSHA)
	}

	// Verify mock GitLab release API call
	if releaseCalls != 1 {
		t.Fatalf("expected 1 GitLab release call, got %d", releaseCalls)
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("expected POST, got %q", gotMethod)
	}
	if gotEscapedPath != "/api/v4/projects/zenit%2Fcore%2Fapi/releases" {
		t.Fatalf("unexpected GitLab API path: %q", gotEscapedPath)
	}
	if gotToken != glToken {
		t.Fatalf("expected PRIVATE-TOKEN %q, got %q", glToken, gotToken)
	}
	if gotPayload["tag_name"] != "v1.1.0" || gotPayload["name"] != "Release v1.1.0" {
		t.Fatalf("unexpected GitLab payload: %+v", gotPayload)
	}
	wantURL := srv.URL + "/zenit/core/api/-/releases/v1.1.0"
	if res.Release == nil || res.Release.URL != wantURL || res.WebURL != wantURL {
		t.Fatalf("unexpected Release/WebURL: release=%+v webURL=%q", res.Release, res.WebURL)
	}

	// Verify idempotency on re-run: CHANGELOG.md not duplicated & existing tag on HEAD tolerated
	rerunRes, rerunErr := svc.PublishRelease(ctx, repoDir, PublishReleaseRequest{
		InstanceID:          added.ID,
		Repo:                "zenit/core/api",
		TagName:             "v1.1.0",
		WriteChangelogFile:  true,
		CommitChangelog:     true,
		PushBranch:          false,
		CreateTag:           true,
		PushTag:             true,
		PublishForgeRelease: false,
	})
	if rerunErr != nil || !rerunRes.OK {
		t.Fatalf("idempotent re-run failed: err=%v res=%+v", rerunErr, rerunRes)
	}
	if rerunRes.ChangelogWritten {
		t.Fatalf("expected ChangelogWritten=false on duplicate tag re-run")
	}
	if rerunRes.Steps[0].Step != "changelog" || rerunRes.Steps[0].Status != "skipped" {
		t.Fatalf("expected changelog step skipped on duplicate, got %+v", rerunRes.Steps[0])
	}
	if rerunRes.Steps[3].Step != "create_tag" || rerunRes.Steps[3].Status != "ok" {
		t.Fatalf("expected create_tag step to tolerate existing tag on HEAD, got %+v", rerunRes.Steps[3])
	}
	clBytesAfter, _ := os.ReadFile(filepath.Join(repoDir, "CHANGELOG.md"))
	if strings.Count(string(clBytesAfter), "## v1.1.0") != 1 {
		t.Fatalf("expected exactly one '## v1.1.0' heading in CHANGELOG.md, got:\n%s", string(clBytesAfter))
	}
}

func TestPublishRelease_EndToEndGitHubEnterpriseAndPartialFailure(t *testing.T) {
	ctx := context.Background()
	const ghToken = "ghp_enterprise_secret_12345"

	t.Run("GitHubEnterpriseSuccessAndChangelogPrepend", func(t *testing.T) {
		var (
			gotPath    string
			gotAuth    string
			gotPayload map[string]any
		)

		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotPath = r.URL.Path
			gotAuth = r.Header.Get("Authorization")
			_ = json.NewDecoder(r.Body).Decode(&gotPayload)

			tagName, _ := gotPayload["tag_name"].(string)
			name, _ := gotPayload["name"].(string)
			body, _ := gotPayload["body"].(string)
			prerelease, _ := gotPayload["prerelease"].(bool)
			draft, _ := gotPayload["draft"].(bool)

			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":           77,
				"tag_name":     tagName,
				"name":         name,
				"body":         body,
				"draft":        draft,
				"prerelease":   prerelease,
				"html_url":     srv.URL + "/acme/ops-panel/releases/tag/" + tagName,
				"published_at": "2026-12-02T17:10:00Z",
			})
		}))
		defer srv.Close()

		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}

		added, err := svc.Store().Add(InstanceConfig{
			Name:     "Acme GitHub Enterprise",
			Provider: ProviderGitHub,
			BaseURL:  srv.URL,
			Token:    ghToken,
		})
		if err != nil {
			t.Fatalf("Store.Add: %v", err)
		}

		bareDir := relPipeTestInitBareRemote(t, filepath.Join(t.TempDir(), "ghe-remote.git"))
		repoDir := relPipeTestInitRepo(t, filepath.Join(t.TempDir(), "ops-panel"), bareDir)
		baseTime := time.Date(2026, 12, 1, 14, 0, 0, 0, time.UTC)

		existingCL := "# Changelog\n\nAlle wichtigen Änderungen an ops-panel.\n\n## v0.9.0 (2026-11-01)\n\n- Vorheriger Release\n"
		relPipeTestCommitFile(t, repoDir, "CHANGELOG.md", existingCL, "chore: seed changelog", baseTime)
		relPipeTestTag(t, repoDir, "v0.9.0", "Release v0.9.0", baseTime.Add(time.Minute))
		relPipeTestRunGit(t, repoDir, nil, "push", "-u", "origin", "main")
		relPipeTestRunGit(t, repoDir, nil, "push", "origin", "refs/tags/v0.9.0")

		relPipeTestCommitFile(t, repoDir, "feature.go", "package panel\n", "feat(deploy): support canary rollouts", baseTime.Add(2*time.Minute))

		res, err := svc.PublishRelease(ctx, repoDir, PublishReleaseRequest{
			InstanceID:          added.ID,
			Repo:                "acme/ops-panel",
			TagName:             "v1.0.0-rc.1",
			Name:                "Canary Release Candidate 1",
			Prerelease:          true,
			WriteChangelogFile:  true,
			CommitChangelog:     true,
			CommitMessage:       "release: cut v1.0.0-rc.1",
			PushBranch:          true,
			CreateTag:           true,
			TagMessage:          "Signed RC1 tag",
			PushTag:             true,
			PublishForgeRelease: true,
		})
		if err != nil {
			t.Fatalf("PublishRelease GHE failed: %v (res=%+v)", err, res)
		}

		if !res.OK || res.Release == nil || res.Release.Provider != ProviderGitHub || !res.Release.Prerelease {
			t.Fatalf("unexpected GHE release result: %+v", res)
		}
		if gotPath != "/api/v3/repos/acme/ops-panel/releases" {
			t.Fatalf("unexpected GHE API path: %q", gotPath)
		}
		if gotAuth != "Bearer "+ghToken {
			t.Fatalf("expected Bearer auth header, got %q", gotAuth)
		}
		wantURL := srv.URL + "/acme/ops-panel/releases/tag/v1.0.0-rc.1"
		if res.WebURL != wantURL {
			t.Fatalf("expected WebURL %q, got %q", wantURL, res.WebURL)
		}

		// Verify CHANGELOG.md preserved heading + intro and prepended v1.0.0-rc.1 before v0.9.0
		clBytes, err := os.ReadFile(filepath.Join(repoDir, "CHANGELOG.md"))
		if err != nil {
			t.Fatalf("read CHANGELOG.md: %v", err)
		}
		clText := string(clBytes)
		idxHeader := strings.Index(clText, "# Changelog")
		idxIntro := strings.Index(clText, "Alle wichtigen Änderungen")
		idxNew := strings.Index(clText, "## v1.0.0-rc.1")
		idxOld := strings.Index(clText, "## v0.9.0")
		if !(idxHeader >= 0 && idxIntro > idxHeader && idxNew > idxIntro && idxOld > idxNew) {
			t.Fatalf("CHANGELOG.md sections out of order:\n%s", clText)
		}
	})

	t.Run("PartialProgressReturnedOnStepFailure", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"message":"Validation Failed","errors":[{"resource":"Release","field":"tag_name","code":"already_exists"}]}`))
		}))
		defer srv.Close()

		svc, err := NewService(t.TempDir())
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		added, err := svc.Store().Add(InstanceConfig{
			Name:     "Failing GHE",
			Provider: ProviderGitHub,
			BaseURL:  srv.URL,
			Token:    ghToken,
		})
		if err != nil {
			t.Fatalf("Store.Add: %v", err)
		}

		bareDir := relPipeTestInitBareRemote(t, filepath.Join(t.TempDir(), "fail-remote.git"))
		repoDir := relPipeTestInitRepo(t, filepath.Join(t.TempDir(), "fail-app"), bareDir)
		relPipeTestCommitFile(t, repoDir, "app.go", "package app\n", "feat: add app", time.Now())
		relPipeTestRunGit(t, repoDir, nil, "push", "-u", "origin", "main")

		res, err := svc.PublishRelease(ctx, repoDir, PublishReleaseRequest{
			InstanceID:          added.ID,
			Repo:                "acme/fail-app",
			TagName:             "v0.2.0",
			WriteChangelogFile:  true,
			CommitChangelog:     true,
			PushBranch:          true,
			CreateTag:           true,
			PushTag:             true,
			PublishForgeRelease: true,
		})
		if err == nil {
			t.Fatalf("expected PublishRelease to fail when forge API returns 422")
		}
		if res.OK || res.Error == "" {
			t.Fatalf("expected res.OK=false and non-empty Error, got %+v", res)
		}
		if len(res.Steps) != 6 {
			t.Fatalf("expected 6 recorded steps, got %d: %+v", len(res.Steps), res.Steps)
		}
		for i := 0; i < 5; i++ {
			if res.Steps[i].Status != "ok" {
				t.Fatalf("expected step %d (%s) to have succeeded before failure, got %+v", i, res.Steps[i].Step, res.Steps[i])
			}
		}
		if res.Steps[5].Step != "forge_release" || res.Steps[5].Status != "failed" {
			t.Fatalf("expected final step forge_release to be failed, got %+v", res.Steps[5])
		}
	})
}
