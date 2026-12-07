package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
)

func TestForgeSyncToolsSchema(t *testing.T) {
	defs := forgeSyncTools()
	if len(defs) != 4 {
		t.Fatalf("expected 4 forge sync tools, got %d", len(defs))
	}

	expectedProps := map[string][]string{
		"zenit_forge_git_sync": {
			"action", "path", "instanceId", "remote", "branch",
			"rebase", "autostash", "commitMessage", "setUpstream",
			"pushTags", "forceWithLease", "create", "startPoint",
			"tagName", "tagMessage", "annotated", "push", "useTokenHttps",
		},
		"zenit_forge_changelog": {
			"path", "instanceId", "fromTag", "nextTag", "bump",
			"fetchTags", "useTokenHttps", "maxCommits",
		},
		"zenit_forge_release_publish": {
			"path", "instanceId", "repo", "tagName", "targetRef",
			"name", "body", "draft", "prerelease", "writeChangelogFile",
			"commitChangelog", "commitMessage", "pushBranch", "createTag",
			"tagMessage", "pushTag", "publishForgeRelease", "useTokenHttps",
		},
		"zenit_release_plan": {
			"path", "workspaceId", "workspaceName",
		},
	}

	seen := make(map[string]bool, len(defs))
	for _, def := range defs {
		wantProps, ok := expectedProps[def.Info.Name]
		if !ok {
			t.Errorf("unexpected forge sync tool %q", def.Info.Name)
			continue
		}
		if seen[def.Info.Name] {
			t.Errorf("duplicate forge sync tool %q", def.Info.Name)
		}
		seen[def.Info.Name] = true

		if def.Info.Category != "GitHub & GitLab" {
			t.Errorf("tool %s: expected category %q, got %q", def.Info.Name, "GitHub & GitLab", def.Info.Category)
		}
		if strings.TrimSpace(def.Info.Description) == "" {
			t.Errorf("tool %s: description must not be empty", def.Info.Name)
		}
		if def.InputSchema == nil {
			t.Errorf("tool %s: inputSchema must not be nil", def.Info.Name)
			continue
		}
		if typ, _ := def.InputSchema["type"].(string); typ != "object" {
			t.Errorf("tool %s: expected schema type 'object', got %q", def.Info.Name, typ)
		}
		props, ok := def.InputSchema["properties"].(map[string]any)
		if !ok {
			t.Errorf("tool %s: expected schema properties map", def.Info.Name)
			continue
		}
		for _, prop := range wantProps {
			if _, exists := props[prop]; !exists {
				t.Errorf("tool %s: missing schema property %q", def.Info.Name, prop)
			}
		}

		if def.Info.Name == "zenit_forge_release_publish" {
			reqFields, _ := def.InputSchema["required"].([]string)
			hasTagName := false
			for _, f := range reqFields {
				if f == "tagName" {
					hasTagName = true
					break
				}
			}
			if !hasTagName {
				t.Errorf("tool %s: expected 'tagName' in required schema fields, got %v", def.Info.Name, reqFields)
			}
		}
	}

	for name := range expectedProps {
		if !seen[name] {
			t.Errorf("missing expected forge sync tool %q", name)
		}
	}

	// Unknown tool name must return handled=false.
	srv := &Server{dataDir: t.TempDir(), workspacePath: t.TempDir()}
	if _, handled := srv.callForgeSyncTool(context.Background(), "zenit_not_a_forge_sync_tool", json.RawMessage(`{}`)); handled {
		t.Fatalf("expected unknown tool name to return handled=false")
	}

	// Validation & protected path checks must return handled=true and IsError=true.
	protectedGitDir := filepath.Join(t.TempDir(), ".git")
	if err := os.MkdirAll(protectedGitDir, 0o755); err != nil {
		t.Fatalf("mkdir protected .git: %v", err)
	}
	protectedPathJSON, _ := json.Marshal(map[string]any{"path": protectedGitDir})

	validationCases := []struct {
		name string
		tool string
		args json.RawMessage
	}{
		{name: "sync unknown action", tool: "zenit_forge_git_sync", args: json.RawMessage(`{"action":"invalid"}`)},
		{name: "sync switch_branch missing branch", tool: "zenit_forge_git_sync", args: json.RawMessage(`{"action":"switch_branch"}`)},
		{name: "sync tag missing tagName", tool: "zenit_forge_git_sync", args: json.RawMessage(`{"action":"tag"}`)},
		{name: "sync protected path", tool: "zenit_forge_git_sync", args: protectedPathJSON},
		{name: "sync push forceWithLease", tool: "zenit_forge_git_sync", args: json.RawMessage(`{"action":"push","forceWithLease":true}`)},
		{name: "changelog invalid bump", tool: "zenit_forge_changelog", args: json.RawMessage(`{"bump":"gigantic"}`)},
		{name: "changelog negative maxCommits", tool: "zenit_forge_changelog", args: json.RawMessage(`{"maxCommits":-5}`)},
		{name: "release missing tagName", tool: "zenit_forge_release_publish", args: json.RawMessage(`{}`)},
	}
	for _, tc := range validationCases {
		res, handled := srv.callForgeSyncTool(context.Background(), tc.tool, tc.args)
		if !handled {
			t.Errorf("%s: expected handled=true", tc.name)
		}
		if !res.IsError {
			t.Errorf("%s: expected IsError=true, got %+v", tc.name, res)
		}
	}

	res, _ := srv.callForgeSyncTool(context.Background(), "zenit_forge_git_sync", json.RawMessage(`{"action":"push","forceWithLease":true}`))
	if len(res.Content) == 0 || !strings.Contains(res.Content[0].Text, "Force-Push") {
		t.Fatalf("expected force-push rejection message, got %+v", res)
	}
}

func TestCallForgeSyncToolsEndToEnd(t *testing.T) {
	const (
		secretToken    = "glpat-syncsecret123456"
		projectPath    = "acme/platform/backend"
		escapedProject = "acme%2Fplatform%2Fbackend"
	)

	var (
		releaseCreated     bool
		createdTagName     string
		createdReleaseName string
		createdReleaseBody string
	)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if gotTok := r.Header.Get("PRIVATE-TOKEN"); gotTok != secretToken {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"message":"401 Unauthorized"}`))
			return
		}

		path := r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")

		switch {
		case r.Method == http.MethodGet && path == "/api/v4/user":
			_, _ = w.Write([]byte(`{"id":7,"username":"release-bot","name":"Release Bot"}`))

		case r.Method == http.MethodGet && path == "/api/v4/version":
			_, _ = w.Write([]byte(`{"version":"17.5.0-ee"}`))

		case r.Method == http.MethodGet && path == "/api/v4/projects/"+escapedProject+"/releases":
			_, _ = w.Write([]byte(`[]`))

		case r.Method == http.MethodPost && path == "/api/v4/projects/"+escapedProject+"/releases":
			var body struct {
				TagName     string `json:"tag_name"`
				Ref         string `json:"ref"`
				Name        string `json:"name"`
				Description string `json:"description"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			releaseCreated = true
			createdTagName = body.TagName
			createdReleaseName = body.Name
			createdReleaseBody = body.Description

			w.WriteHeader(http.StatusCreated)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name":    body.TagName,
				"name":        body.Name,
				"description": body.Description,
				"released_at": "2026-12-02T17:15:00Z",
				"_links": map[string]string{
					"self": "https://git.internal.example/" + projectPath + "/-/releases/" + body.TagName,
				},
			})

		default:
			t.Errorf("unexpected mock GitLab request: %s %s", r.Method, path)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"404 Not Found"}`))
		}
	}))
	defer ts.Close()

	dataDir := t.TempDir()
	store, err := gitforge.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	inst, err := store.Add(gitforge.InstanceConfig{
		Name:      "Self-Hosted GitLab",
		Provider:  gitforge.ProviderGitLab,
		BaseURL:   ts.URL,
		Token:     secretToken,
		IsDefault: true,
	})
	if err != nil {
		t.Fatalf("store.Add: %v", err)
	}

	runGitIn := func(dir string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
		}
		return strings.TrimSpace(string(out))
	}

	// Create bare remote repository.
	bareDir := filepath.Join(t.TempDir(), "remote.git")
	if err := os.MkdirAll(bareDir, 0o755); err != nil {
		t.Fatalf("mkdir bareDir: %v", err)
	}
	runGitIn(bareDir, "init", "--bare")
	runGitIn(bareDir, "symbolic-ref", "HEAD", "refs/heads/main")

	// Create local working repository connected to bare remote.
	repoDir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatalf("mkdir repoDir: %v", err)
	}
	runGitIn(repoDir, "init")
	runGitIn(repoDir, "checkout", "-b", "main")
	runGitIn(repoDir, "config", "user.name", "Test Bot")
	runGitIn(repoDir, "config", "user.email", "bot@example.com")
	runGitIn(repoDir, "config", "commit.gpgsign", "false")
	runGitIn(repoDir, "config", "tag.gpgsign", "false")
	runGitIn(repoDir, "remote", "add", "origin", bareDir)

	writeFile := func(dir, rel, content string) {
		t.Helper()
		full := filepath.Join(dir, rel)
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}

	writeFile(repoDir, "README.md", "# Backend Service\n")
	runGitIn(repoDir, "add", "README.md")
	runGitIn(repoDir, "commit", "-m", "chore: initial commit")
	runGitIn(repoDir, "push", "-u", "origin", "main")
	runGitIn(repoDir, "tag", "-a", "v1.0.0", "-m", "Initial release v1.0.0")
	runGitIn(repoDir, "push", "origin", "v1.0.0")

	// Add two Conventional Commits ahead of origin/main.
	writeFile(repoDir, "sync.go", "package backend\n// token sync\n")
	runGitIn(repoDir, "add", "sync.go")
	runGitIn(repoDir, "commit", "-m", "feat(sync): add token-authenticated push")

	writeFile(repoDir, "changelog.go", "package backend\n// changelog fix\n")
	runGitIn(repoDir, "add", "changelog.go")
	runGitIn(repoDir, "commit", "-m", "fix(changelog): handle empty compare url")

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	ctx := context.Background()
	call := func(name string, payload any) string {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal args for %s: %v", name, err)
		}
		res, handled := srv.callForgeSyncTool(ctx, name, raw)
		if !handled {
			t.Fatalf("expected %s to be handled by callForgeSyncTool", name)
		}
		if res.IsError || len(res.Content) == 0 {
			t.Fatalf("%s returned error: %+v", name, res)
		}
		out := res.Content[0].Text
		if strings.Contains(out, secretToken) {
			t.Fatalf("%s leaked raw PAT in output:\n%s", name, out)
		}
		return out
	}

	// 1. zenit_forge_git_sync: default action ("status")
	statusOut := call("zenit_forge_git_sync", map[string]any{})
	var statusResp struct {
		Action string                 `json:"action"`
		Status gitforge.GitSyncStatus `json:"status"`
	}
	if err := json.Unmarshal([]byte(statusOut), &statusResp); err != nil {
		t.Fatalf("decode status response: %v\n%s", err, statusOut)
	}
	if statusResp.Action != "status" {
		t.Fatalf("expected action='status', got %q", statusResp.Action)
	}
	if !statusResp.Status.IsGitRepo || statusResp.Status.Branch != "main" || statusResp.Status.Ahead != 2 || !statusResp.Status.Clean {
		t.Fatalf("unexpected sync status: %+v", statusResp.Status)
	}
	if statusResp.Status.LatestTag != "v1.0.0" {
		t.Fatalf("expected latestTag='v1.0.0', got %q", statusResp.Status.LatestTag)
	}

	// 2. zenit_forge_git_sync: push with auto-commit of dirty working tree
	writeFile(repoDir, "notes.txt", "release notes draft\n")
	pushOut := call("zenit_forge_git_sync", map[string]any{
		"action":        "push",
		"remote":        "origin",
		"branch":        "main",
		"commitMessage": "chore(notes): add release notes draft",
		"setUpstream":   true,
	})
	var pushResp struct {
		Action string                 `json:"action"`
		Result gitforge.GitSyncResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(pushOut), &pushResp); err != nil {
		t.Fatalf("decode push response: %v\n%s", err, pushOut)
	}
	if !pushResp.Result.OK || pushResp.Result.Operation != "push" {
		t.Fatalf("unexpected push result: %+v", pushResp.Result)
	}
	if localHead, bareHead := runGitIn(repoDir, "rev-parse", "HEAD"), runGitIn(bareDir, "rev-parse", "refs/heads/main"); localHead != bareHead {
		t.Fatalf("expected bare main %s to match local HEAD %s", bareHead, localHead)
	}

	// 3. zenit_forge_git_sync: fetch & pull an upstream commit pushed from a peer clone
	peerDir := filepath.Join(t.TempDir(), "peer")
	runGitIn(filepath.Dir(peerDir), "clone", bareDir, peerDir)
	runGitIn(peerDir, "config", "user.name", "Peer Dev")
	runGitIn(peerDir, "config", "user.email", "peer@example.com")
	runGitIn(peerDir, "config", "commit.gpgsign", "false")
	writeFile(peerDir, "upstream.txt", "from peer\n")
	runGitIn(peerDir, "add", "upstream.txt")
	runGitIn(peerDir, "commit", "-m", "fix(remote): sync upstream change")
	runGitIn(peerDir, "push", "origin", "main")

	fetchOut := call("zenit_forge_git_sync", map[string]any{
		"action": "fetch",
		"remote": "origin",
		"prune":  true,
		"tags":   true,
	})
	var fetchResp struct {
		Action string                 `json:"action"`
		Result gitforge.GitSyncResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(fetchOut), &fetchResp); err != nil {
		t.Fatalf("decode fetch response: %v\n%s", err, fetchOut)
	}
	if !fetchResp.Result.OK || fetchResp.Result.Operation != "fetch" {
		t.Fatalf("unexpected fetch result: %+v", fetchResp.Result)
	}

	pullOut := call("zenit_forge_git_sync", map[string]any{
		"action": "pull",
		"remote": "origin",
		"branch": "main",
		"rebase": true,
	})
	var pullResp struct {
		Action string                 `json:"action"`
		Result gitforge.GitSyncResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(pullOut), &pullResp); err != nil {
		t.Fatalf("decode pull response: %v\n%s", err, pullOut)
	}
	if !pullResp.Result.OK || pullResp.Result.Operation != "pull" {
		t.Fatalf("unexpected pull result: %+v", pullResp.Result)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "upstream.txt")); err != nil {
		t.Fatalf("expected pulled file upstream.txt to exist: %v", err)
	}

	// 4. zenit_forge_git_sync: switch_branch (create new branch and switch back to main)
	createBranchOut := call("zenit_forge_git_sync", map[string]any{
		"action": "switch_branch",
		"branch": "feat/mcp-sync-test",
		"create": true,
	})
	var branchResp struct {
		Action string                 `json:"action"`
		Result gitforge.GitSyncResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(createBranchOut), &branchResp); err != nil {
		t.Fatalf("decode switch_branch response: %v\n%s", err, createBranchOut)
	}
	if !branchResp.Result.OK || branchResp.Result.Branch != "feat/mcp-sync-test" {
		t.Fatalf("unexpected switch_branch create result: %+v", branchResp.Result)
	}
	backBranchOut := call("zenit_forge_git_sync", map[string]any{
		"action": "switch_branch",
		"branch": "main",
	})
	if err := json.Unmarshal([]byte(backBranchOut), &branchResp); err != nil {
		t.Fatalf("decode switch_branch back response: %v\n%s", err, backBranchOut)
	}
	if !branchResp.Result.OK || branchResp.Result.Branch != "main" {
		t.Fatalf("unexpected switch_branch back result: %+v", branchResp.Result)
	}

	// 5. zenit_forge_changelog
	changelogOut := call("zenit_forge_changelog", map[string]any{
		"instanceId": inst.ID,
		"fromTag":    "v1.0.0",
		"bump":       "minor",
		"maxCommits": 50,
	})
	var changelogResp gitforge.ChangelogResult
	if err := json.Unmarshal([]byte(changelogOut), &changelogResp); err != nil {
		t.Fatalf("decode changelog response: %v\n%s", err, changelogOut)
	}
	if changelogResp.LatestTag != "v1.0.0" || changelogResp.NextTag != "v1.1.0" {
		t.Fatalf("unexpected changelog tags: latest=%q next=%q", changelogResp.LatestTag, changelogResp.NextTag)
	}
	if changelogResp.BumpOptions.Minor != "v1.1.0" || changelogResp.FeatureCount < 1 || changelogResp.FixCount < 1 {
		t.Fatalf("unexpected changelog bump/counts: bump=%+v feat=%d fix=%d", changelogResp.BumpOptions, changelogResp.FeatureCount, changelogResp.FixCount)
	}
	if changelogResp.HasChangelogFile {
		t.Fatalf("expected hasChangelogFile=false before release publish")
	}
	if !strings.Contains(changelogResp.Markdown, "v1.1.0") || !strings.Contains(changelogResp.Markdown, "add token-authenticated push") {
		t.Fatalf("expected changelog markdown to contain v1.1.0 and feat commit, got:\n%s", changelogResp.Markdown)
	}

	// 6. zenit_forge_release_publish (end-to-end: CHANGELOG.md + commit + branch push + tag + tag push + mock GitLab Release)
	releaseOut := call("zenit_forge_release_publish", map[string]any{
		"instanceId":          inst.ID,
		"repo":                projectPath,
		"tagName":             "v1.1.0",
		"name":                "Release v1.1.0",
		"writeChangelogFile":  true,
		"commitChangelog":     true,
		"commitMessage":       "chore(release): prepare v1.1.0",
		"pushBranch":          true,
		"createTag":           true,
		"tagMessage":          "Release v1.1.0",
		"pushTag":             true,
		"publishForgeRelease": true,
		"useTokenHttps":       false,
	})
	var releaseResp gitforge.PublishReleaseResult
	if err := json.Unmarshal([]byte(releaseOut), &releaseResp); err != nil {
		t.Fatalf("decode release publish response: %v\n%s", err, releaseOut)
	}
	if !releaseResp.OK || releaseResp.TagName != "v1.1.0" {
		t.Fatalf("unexpected release publish result: %+v", releaseResp)
	}
	if !releaseResp.ChangelogWritten || !releaseResp.PushedBranch || !releaseResp.CreatedTag || !releaseResp.PushedTag {
		t.Fatalf("expected all release pipeline flags true, got: %+v", releaseResp)
	}
	if releaseResp.Release == nil || releaseResp.Release.TagName != "v1.1.0" || releaseResp.Release.Provider != gitforge.ProviderGitLab {
		t.Fatalf("unexpected forge release in result: %+v", releaseResp.Release)
	}
	if !releaseCreated || createdTagName != "v1.1.0" || createdReleaseName != "Release v1.1.0" || strings.TrimSpace(createdReleaseBody) == "" {
		t.Fatalf("mock GitLab did not receive expected release payload: created=%v tag=%q name=%q body=%q", releaseCreated, createdTagName, createdReleaseName, createdReleaseBody)
	}

	changelogBytes, err := os.ReadFile(filepath.Join(repoDir, "CHANGELOG.md"))
	if err != nil {
		t.Fatalf("expected CHANGELOG.md to be written: %v", err)
	}
	if !strings.Contains(string(changelogBytes), "v1.1.0") {
		t.Fatalf("expected CHANGELOG.md to contain v1.1.0, got:\n%s", string(changelogBytes))
	}
	if bareTag := runGitIn(bareDir, "rev-parse", "refs/tags/v1.1.0"); bareTag == "" {
		t.Fatalf("expected tag v1.1.0 to exist in bare remote")
	}

	// Verify changelog now detects CHANGELOG.md on disk.
	postChangelogOut := call("zenit_forge_changelog", map[string]any{
		"instanceId": inst.ID,
		"fromTag":    "v1.1.0",
	})
	var postChangelog gitforge.ChangelogResult
	if err := json.Unmarshal([]byte(postChangelogOut), &postChangelog); err != nil {
		t.Fatalf("decode post-release changelog: %v\n%s", err, postChangelogOut)
	}
	if !postChangelog.HasChangelogFile {
		t.Fatalf("expected hasChangelogFile=true after release publish")
	}

	// 7. zenit_forge_git_sync: create and push annotated tag to bare remote
	tagOut := call("zenit_forge_git_sync", map[string]any{
		"action":     "tag",
		"tagName":    "v1.1.1-rc.1",
		"tagMessage": "Release candidate 1",
		"annotated":  true,
		"push":       true,
	})
	var tagResp struct {
		Action string             `json:"action"`
		Tag    gitforge.TagResult `json:"tag"`
	}
	if err := json.Unmarshal([]byte(tagOut), &tagResp); err != nil {
		t.Fatalf("decode tag response: %v\n%s", err, tagOut)
	}
	if !tagResp.Tag.OK || tagResp.Tag.TagName != "v1.1.1-rc.1" || !tagResp.Tag.Annotated || !tagResp.Tag.Pushed {
		t.Fatalf("unexpected tag result: %+v", tagResp.Tag)
	}
	if bareRC := runGitIn(bareDir, "rev-parse", "refs/tags/v1.1.1-rc.1"); bareRC == "" {
		t.Fatalf("expected tag v1.1.1-rc.1 to exist in bare remote")
	}
}

func TestMCPReleasePlanTool(t *testing.T) {
	dataDir := t.TempDir()
	repoDir := t.TempDir()

	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = repoDir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	runGit("init")
	runGit("config", "user.name", "Tester")
	runGit("config", "user.email", "tester@example.com")
	if err := os.WriteFile(filepath.Join(repoDir, "README.md"), []byte("# app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "README.md")
	runGit("commit", "-m", "chore: init")
	runGit("tag", "v1.2.0")

	if err := os.WriteFile(filepath.Join(repoDir, "feat.go"), []byte("package app\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit("add", "feat.go")
	runGit("commit", "-m", "feat: add release plan mcp tool")

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: repoDir,
		WorkspaceID:   "ws-rel",
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	res := srv.dispatchTool(context.Background(), "zenit_release_plan", json.RawMessage(`{}`))
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("zenit_release_plan failed: %+v", res)
	}
	out := res.Content[0].Text
	if !strings.Contains(out, `"latestTag": "v1.2.0"`) || !strings.Contains(out, `"suggestedNext": "v1.3.0"`) {
		t.Fatalf("unexpected version suggestion in zenit_release_plan:\n%s", out)
	}
	if !strings.Contains(out, `"suggestedBump": "minor"`) || !strings.Contains(out, `"checklistTotal": 5`) {
		t.Fatalf("expected minor bump and default checklist in zenit_release_plan:\n%s", out)
	}
}
