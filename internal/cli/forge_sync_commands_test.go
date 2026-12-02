package cli

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
)

func runForgeSyncGitOutput(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s failed: %v\n%s", strings.Join(args, " "), err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func TestForgeSyncCommands_HelpAndValidation(t *testing.T) {
	help := forgeSyncHelpText()
	for _, want := range []string{
		"zenit-ops forge status",
		"zenit-ops forge fetch",
		"zenit-ops forge pull",
		"zenit-ops forge push",
		"zenit-ops forge tag",
		"zenit-ops forge changelog",
		"zenit-ops forge release",
	} {
		if !strings.Contains(help, want) {
			t.Fatalf("forgeSyncHelpText() missing %q:\n%s", want, help)
		}
	}

	// Unhandled subcommand falls through cleanly.
	var stdout, stderr bytes.Buffer
	if handled, code := runForgeSyncSubcommand("unknown-sync", nil, &stdout, &stderr, nil); handled || code != 0 {
		t.Fatalf("unknown subcmd returned handled=%v code=%d, want false, 0", handled, code)
	}

	// --help works for all 7 subcommands even with nil service.
	for _, sub := range []string{"status", "fetch", "pull", "push", "tag", "changelog", "release"} {
		stdout.Reset()
		stderr.Reset()
		handled, code := runForgeSyncSubcommand(sub, []string{"--help"}, &stdout, &stderr, nil)
		if !handled || code != 0 {
			t.Fatalf("%s --help returned handled=%v code=%d, want true, 0 (stderr=%q)", sub, handled, code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "zenit-ops forge "+sub) {
			t.Fatalf("%s --help output missing usage header:\n%s", sub, stdout.String())
		}
	}

	// Validation / usage errors -> exit code 2.
	invalidCases := []struct {
		sub  string
		args []string
	}{
		{"status", []string{"--bogus"}},
		{"status", []string{"--json=notabool"}},
		{"status", []string{"/a", "/b"}},
		{"fetch", []string{"--remote"}},
		{"fetch", []string{"--unknown"}},
		{"pull", []string{"--branch"}},
		{"pull", []string{"--rebase=nope"}},
		{"push", []string{"--commit"}},
		{"push", []string{"--tags=nope"}},
		{"tag", nil},
		{"tag", []string{"v1.0.0", "/a", "/b"}},
		{"tag", []string{"v1.0.0", "--message"}},
		{"changelog", []string{"--bump", "invalid"}},
		{"changelog", []string{"--max-commits", "0"}},
		{"release", nil},
		{"release", []string{"--tag"}},
		{"release", []string{"--tag", "v1.0.0", "--bogus"}},
		{"release", []string{"--tag", "v1.0.0", "--draft=nope"}},
	}
	for _, tc := range invalidCases {
		stdout.Reset()
		stderr.Reset()
		handled, code := runForgeSyncSubcommand(tc.sub, tc.args, &stdout, &stderr, nil)
		if !handled || code != 2 {
			t.Fatalf("runForgeSyncSubcommand(%q, %v) returned handled=%v code=%d, want true, 2 (stderr=%q)",
				tc.sub, tc.args, handled, code, stderr.String())
		}
	}

	// Nil service on a valid invocation returns runtime error exit code 1.
	stdout.Reset()
	stderr.Reset()
	handled, code := runForgeSyncSubcommand("status", []string{t.TempDir()}, &stdout, &stderr, nil)
	if !handled || code != 1 {
		t.Fatalf("status with nil service returned handled=%v code=%d, want true, 1", handled, code)
	}
}

func TestForgeSyncCommands_EndToEnd(t *testing.T) {
	const (
		rawToken    = "glpat-sync-cli-secret-token-1234567890"
		projectPath = "platform/core/zenit-api"
		encodedProj = "platform%2Fcore%2Fzenit-api"
	)

	var (
		mu              sync.Mutex
		releaseRequests []map[string]any
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("PRIVATE-TOKEN"); got != rawToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"401 Unauthorized"}`))
			return
		}

		w.Header().Set("Content-Type", "application/json")
		escaped := r.URL.EscapedPath()

		switch {
		case r.Method == http.MethodGet && escaped == "/api/v4/user":
			_, _ = w.Write([]byte(`{"id":7,"username":"zenit-bot","name":"Zenit Ops Bot"}`))
		case r.Method == http.MethodGet && escaped == "/api/v4/projects/"+encodedProj+"/releases":
			_, _ = w.Write([]byte(`[]`))
		case r.Method == http.MethodPost && escaped == "/api/v4/projects/"+encodedProj+"/releases":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"message":"invalid json"}`))
				return
			}
			mu.Lock()
			releaseRequests = append(releaseRequests, body)
			mu.Unlock()

			tagName, _ := body["tag_name"].(string)
			relName, _ := body["name"].(string)
			if relName == "" {
				relName = tagName
			}
			desc, _ := body["description"].(string)

			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":    tagName,
				"name":        relName,
				"description": desc,
				"created_at":  "2026-12-02T17:00:00Z",
				"released_at": "2026-12-02T17:00:00Z",
				"_links": map[string]string{
					"self": "http://" + r.Host + "/" + projectPath + "/-/releases/" + tagName,
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"not found"}`))
		}
	}))
	defer srv.Close()

	svc, err := gitforge.NewService(t.TempDir())
	if err != nil {
		t.Fatalf("gitforge.NewService: %v", err)
	}
	inst, err := svc.Store().Add(gitforge.InstanceConfig{
		Name:      "Mock GitLab",
		Provider:  gitforge.ProviderGitLab,
		BaseURL:   srv.URL,
		Token:     rawToken,
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("add mock GitLab instance: %v", err)
	}

	assertNoTokenLeak := func(step, stdout, stderr string) {
		t.Helper()
		if strings.Contains(stdout, rawToken) || strings.Contains(stderr, rawToken) {
			t.Fatalf("%s leaked raw token!\nstdout:\n%s\nstderr:\n%s", step, stdout, stderr)
		}
	}

	// Set up bare remote + local working repository on branch main.
	bareParent := t.TempDir()
	bareDir := filepath.Join(bareParent, "remote.git")
	runGitCmd(t, bareParent, "init", "--bare", bareDir)

	repoDir := t.TempDir()
	runGitCmd(t, repoDir, "init")
	runGitCmd(t, repoDir, "checkout", "-B", "main")
	runGitCmd(t, repoDir, "config", "user.name", "Zenit Test")
	runGitCmd(t, repoDir, "config", "user.email", "test@zenit.local")
	runGitCmd(t, repoDir, "remote", "add", "origin", bareDir)

	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("# Zenit API\n"), 0o644); err != nil {
		t.Fatalf("write README.md: %v", err)
	}
	runGitCmd(t, repoDir, "add", "README.md")
	runGitCmd(t, repoDir, "commit", "-m", "chore: initial commit")
	runGitCmd(t, repoDir, "push", "-u", "origin", "main")
	runGitCmd(t, repoDir, "tag", "-a", "v0.1.0", "-m", "Initial release v0.1.0")
	runGitCmd(t, repoDir, "push", "origin", "v0.1.0")

	// 1. status --json and human-readable status
	var out, errBuf bytes.Buffer
	handled, code := runForgeSyncSubcommand("status", []string{repoDir, "--json"}, &out, &errBuf, svc)
	assertNoTokenLeak("status --json", out.String(), errBuf.String())
	if !handled || code != 0 {
		t.Fatalf("status --json failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	var status gitforge.GitSyncStatus
	if err := json.Unmarshal(out.Bytes(), &status); err != nil {
		t.Fatalf("unmarshal status --json: %v\nraw:\n%s", err, out.String())
	}
	if !status.IsGitRepo || status.Branch != "main" || !status.Clean || status.DirtyCount != 0 || status.LatestTag != "v0.1.0" {
		t.Fatalf("unexpected status: %+v", status)
	}

	out.Reset()
	errBuf.Reset()
	handled, code = runForgeSyncSubcommand("status", []string{repoDir}, &out, &errBuf, svc)
	assertNoTokenLeak("status text", out.String(), errBuf.String())
	if !handled || code != 0 {
		t.Fatalf("status text failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	for _, want := range []string{"main", "v0.1.0", "Ahead/Behind", "Auth-Modus"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("status text output missing %q:\n%s", want, out.String())
		}
	}

	// 2. fetch --prune --json after a remote commit is pushed from a second clone
	otherDir := filepath.Join(t.TempDir(), "other")
	runGitCmd(t, filepath.Dir(otherDir), "clone", bareDir, otherDir)
	runGitCmd(t, otherDir, "checkout", "main")
	runGitCmd(t, otherDir, "config", "user.name", "Remote Dev")
	runGitCmd(t, otherDir, "config", "user.email", "remote@zenit.local")
	if err := os.WriteFile(filepath.Join(otherDir, "remote_feature.txt"), []byte("remote feature\n"), 0o644); err != nil {
		t.Fatalf("write remote_feature.txt: %v", err)
	}
	runGitCmd(t, otherDir, "add", "remote_feature.txt")
	runGitCmd(t, otherDir, "commit", "-m", "feat: add remote endpoint")
	runGitCmd(t, otherDir, "push", "origin", "main")

	out.Reset()
	errBuf.Reset()
	handled, code = runForgeSyncSubcommand("fetch", []string{repoDir, "--prune", "--json"}, &out, &errBuf, svc)
	assertNoTokenLeak("fetch --json", out.String(), errBuf.String())
	if !handled || code != 0 {
		t.Fatalf("fetch --json failed: handled=%v code=%d stdout=%q stderr=%q", handled, code, out.String(), errBuf.String())
	}
	var fetchRes gitforge.GitSyncResult
	if err := json.Unmarshal(out.Bytes(), &fetchRes); err != nil {
		t.Fatalf("unmarshal fetch --json: %v\nraw:\n%s", err, out.String())
	}
	if !fetchRes.OK || fetchRes.Operation != "fetch" {
		t.Fatalf("unexpected fetch result: %+v", fetchRes)
	}

	// Verify status now sees Behind == 1.
	out.Reset()
	errBuf.Reset()
	handled, code = runForgeSyncSubcommand("status", []string{repoDir, "--json"}, &out, &errBuf, svc)
	if !handled || code != 0 {
		t.Fatalf("status after fetch failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	var statusAfterFetch gitforge.GitSyncStatus
	if err := json.Unmarshal(out.Bytes(), &statusAfterFetch); err != nil {
		t.Fatalf("unmarshal status after fetch: %v", err)
	}
	if statusAfterFetch.Behind != 1 {
		t.Fatalf("expected Behind=1 after fetch, got %+v", statusAfterFetch)
	}

	// 3. pull --rebase --json
	out.Reset()
	errBuf.Reset()
	handled, code = runForgeSyncSubcommand("pull", []string{repoDir, "--rebase", "--json"}, &out, &errBuf, svc)
	assertNoTokenLeak("pull --json", out.String(), errBuf.String())
	if !handled || code != 0 {
		t.Fatalf("pull --json failed: handled=%v code=%d stdout=%q stderr=%q", handled, code, out.String(), errBuf.String())
	}
	var pullRes gitforge.GitSyncResult
	if err := json.Unmarshal(out.Bytes(), &pullRes); err != nil {
		t.Fatalf("unmarshal pull --json: %v\nraw:\n%s", err, out.String())
	}
	if !pullRes.OK || pullRes.Operation != "pull" {
		t.Fatalf("unexpected pull result: %+v", pullRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "remote_feature.txt")); err != nil {
		t.Fatalf("expected remote_feature.txt after pull: %v", err)
	}

	// 4. push --commit --upstream --json
	if err := os.WriteFile(filepath.Join(repoDir, "local_fix.txt"), []byte("sync fix\n"), 0o644); err != nil {
		t.Fatalf("write local_fix.txt: %v", err)
	}
	out.Reset()
	errBuf.Reset()
	handled, code = runForgeSyncSubcommand("push", []string{
		repoDir,
		"--commit", "fix: stabilize sync retry",
		"--upstream",
		"--json",
	}, &out, &errBuf, svc)
	assertNoTokenLeak("push --json", out.String(), errBuf.String())
	if !handled || code != 0 {
		t.Fatalf("push --json failed: handled=%v code=%d stdout=%q stderr=%q", handled, code, out.String(), errBuf.String())
	}
	var pushRes gitforge.GitSyncResult
	if err := json.Unmarshal(out.Bytes(), &pushRes); err != nil {
		t.Fatalf("unmarshal push --json: %v\nraw:\n%s", err, out.String())
	}
	if !pushRes.OK || pushRes.Operation != "push" {
		t.Fatalf("unexpected push result: %+v", pushRes)
	}
	remoteLog := runForgeSyncGitOutput(t, bareDir, "log", "-1", "--pretty=%s", "main")
	if remoteLog != "fix: stabilize sync retry" {
		t.Fatalf("expected remote HEAD subject %q, got %q", "fix: stabilize sync retry", remoteLog)
	}

	// 5. changelog --from v0.1.0 --bump minor --json (and text mode)
	out.Reset()
	errBuf.Reset()
	handled, code = runForgeSyncSubcommand("changelog", []string{
		repoDir,
		"--from", "v0.1.0",
		"--bump", "minor",
		"--json",
	}, &out, &errBuf, svc)
	assertNoTokenLeak("changelog --json", out.String(), errBuf.String())
	if !handled || code != 0 {
		t.Fatalf("changelog --json failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	var clRes gitforge.ChangelogResult
	if err := json.Unmarshal(out.Bytes(), &clRes); err != nil {
		t.Fatalf("unmarshal changelog --json: %v\nraw:\n%s", err, out.String())
	}
	if clRes.LatestTag != "v0.1.0" || clRes.NextTag != "v0.2.0" || len(clRes.Commits) < 2 {
		t.Fatalf("unexpected changelog result: latest=%q next=%q commits=%d", clRes.LatestTag, clRes.NextTag, len(clRes.Commits))
	}
	if !strings.Contains(clRes.Markdown, "v0.2.0") {
		t.Fatalf("expected changelog markdown to mention v0.2.0:\n%s", clRes.Markdown)
	}

	out.Reset()
	errBuf.Reset()
	handled, code = runForgeSyncSubcommand("changelog", []string{repoDir, "--from", "v0.1.0", "--next", "v0.2.0"}, &out, &errBuf, svc)
	assertNoTokenLeak("changelog text", out.String(), errBuf.String())
	if !handled || code != 0 {
		t.Fatalf("changelog text failed: handled=%v code=%d stderr=%q", handled, code, errBuf.String())
	}
	if !strings.Contains(out.String(), "v0.2.0") {
		t.Fatalf("changelog text output missing v0.2.0:\n%s", out.String())
	}

	// 6. tag (annotated + pushed, and lightweight + local-only)
	out.Reset()
	errBuf.Reset()
	handled, code = runForgeSyncSubcommand("tag", []string{
		"v0.2.0-rc.1",
		repoDir,
		"--message", "Release candidate 1",
		"--push",
		"--json",
	}, &out, &errBuf, svc)
	assertNoTokenLeak("tag annotated --push", out.String(), errBuf.String())
	if !handled || code != 0 {
		t.Fatalf("tag --push --json failed: handled=%v code=%d stdout=%q stderr=%q", handled, code, out.String(), errBuf.String())
	}
	var tagRes gitforge.TagResult
	if err := json.Unmarshal(out.Bytes(), &tagRes); err != nil {
		t.Fatalf("unmarshal tag --json: %v\nraw:\n%s", err, out.String())
	}
	if !tagRes.OK || tagRes.TagName != "v0.2.0-rc.1" || !tagRes.Annotated || !tagRes.Pushed {
		t.Fatalf("unexpected annotated tag result: %+v", tagRes)
	}
	_ = runForgeSyncGitOutput(t, bareDir, "rev-parse", "refs/tags/v0.2.0-rc.1")

	out.Reset()
	errBuf.Reset()
	handled, code = runForgeSyncSubcommand("tag", []string{
		"v0.2.0-light",
		repoDir,
		"--lightweight",
		"--json",
	}, &out, &errBuf, svc)
	assertNoTokenLeak("tag lightweight", out.String(), errBuf.String())
	if !handled || code != 0 {
		t.Fatalf("tag --lightweight --json failed: handled=%v code=%d stdout=%q stderr=%q", handled, code, out.String(), errBuf.String())
	}
	var lightTagRes gitforge.TagResult
	if err := json.Unmarshal(out.Bytes(), &lightTagRes); err != nil {
		t.Fatalf("unmarshal lightweight tag --json: %v\nraw:\n%s", err, out.String())
	}
	if !lightTagRes.OK || lightTagRes.TagName != "v0.2.0-light" || lightTagRes.Annotated || lightTagRes.Pushed {
		t.Fatalf("unexpected lightweight tag result: %+v", lightTagRes)
	}

	// Add one final commit before end-to-end release so HEAD advances cleanly past rc tag.
	if err := os.WriteFile(filepath.Join(repoDir, "release_ready.txt"), []byte("ready\n"), 0o644); err != nil {
		t.Fatalf("write release_ready.txt: %v", err)
	}
	runGitCmd(t, repoDir, "add", "release_ready.txt")
	runGitCmd(t, repoDir, "commit", "-m", "feat: finalize release pipeline")

	// 7a. Full end-to-end release (write changelog, commit, push branch, tag, push tag, publish GitLab release)
	out.Reset()
	errBuf.Reset()
	handled, code = runForgeSyncSubcommand("release", []string{
		repoDir,
		"--tag", "v0.2.0",
		"--name", "Release v0.2.0",
		"--write-changelog",
		"--commit-changelog",
		"--push-branch",
		"--push-tag",
		"--instance", inst.ID,
		"--repo", projectPath,
		"--json",
	}, &out, &errBuf, svc)
	assertNoTokenLeak("release --json", out.String(), errBuf.String())
	if !handled || code != 0 {
		t.Fatalf("release --json failed: handled=%v code=%d stdout=%q stderr=%q", handled, code, out.String(), errBuf.String())
	}
	var relRes gitforge.PublishReleaseResult
	if err := json.Unmarshal(out.Bytes(), &relRes); err != nil {
		t.Fatalf("unmarshal release --json: %v\nraw:\n%s", err, out.String())
	}
	if !relRes.OK || relRes.TagName != "v0.2.0" || !relRes.ChangelogWritten || !relRes.PushedBranch || !relRes.CreatedTag || !relRes.PushedTag {
		t.Fatalf("unexpected release result: %+v", relRes)
	}
	if relRes.Release == nil || relRes.Release.TagName != "v0.2.0" || relRes.Release.Provider != gitforge.ProviderGitLab {
		t.Fatalf("expected published GitLab release, got %+v", relRes.Release)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "CHANGELOG.md")); err != nil {
		t.Fatalf("expected CHANGELOG.md to exist after --write-changelog: %v", err)
	}
	_ = runForgeSyncGitOutput(t, bareDir, "rev-parse", "refs/tags/v0.2.0")

	mu.Lock()
	gotReleases := len(releaseRequests)
	var firstReq map[string]any
	if gotReleases > 0 {
		firstReq = releaseRequests[0]
	}
	mu.Unlock()
	if gotReleases != 1 {
		t.Fatalf("expected mock GitLab server to receive 1 POST /releases, got %d", gotReleases)
	}
	if firstReq["tag_name"] != "v0.2.0" || firstReq["name"] != "Release v0.2.0" {
		t.Fatalf("unexpected GitLab release request payload: %+v", firstReq)
	}

	// 7b. Local-only release (--no-forge-release -> PushTag defaults to false)
	out.Reset()
	errBuf.Reset()
	handled, code = runForgeSyncSubcommand("release", []string{
		repoDir,
		"--tag", "v0.2.1-local",
		"--body", "Local tag release",
		"--no-forge-release",
		"--json",
	}, &out, &errBuf, svc)
	assertNoTokenLeak("release --no-forge-release", out.String(), errBuf.String())
	if !handled || code != 0 {
		t.Fatalf("local release failed: handled=%v code=%d stdout=%q stderr=%q", handled, code, out.String(), errBuf.String())
	}
	var localRelRes gitforge.PublishReleaseResult
	if err := json.Unmarshal(out.Bytes(), &localRelRes); err != nil {
		t.Fatalf("unmarshal local release --json: %v\nraw:\n%s", err, out.String())
	}
	if !localRelRes.OK || !localRelRes.CreatedTag || localRelRes.PushedTag || localRelRes.Release != nil {
		t.Fatalf("unexpected local release result: %+v", localRelRes)
	}
}
