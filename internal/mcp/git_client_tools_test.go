package mcp

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/cgi"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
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
		t.Fatalf("git %v in %s failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

func gitClientTestWriteFile(t *testing.T, dir, relPath, content string) {
	t.Helper()
	full := filepath.Join(dir, relPath)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", full, err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", full, err)
	}
}

func gitClientTestInitRepo(t *testing.T) string {
	t.Helper()
	repoDir := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatalf("mkdir repoDir: %v", err)
	}
	gitClientTestRunGit(t, repoDir, "init")
	gitClientTestRunGit(t, repoDir, "checkout", "-b", "main")
	gitClientTestRunGit(t, repoDir, "config", "user.name", "Zenit Tester")
	gitClientTestRunGit(t, repoDir, "config", "user.email", "tester@example.com")
	gitClientTestRunGit(t, repoDir, "config", "commit.gpgsign", "false")
	gitClientTestRunGit(t, repoDir, "config", "tag.gpgsign", "false")

	gitClientTestWriteFile(t, repoDir, "README.md", "# Demo Repo\n")
	gitClientTestRunGit(t, repoDir, "add", "README.md")
	gitClientTestRunGit(t, repoDir, "commit", "-m", "chore: initial commit")
	return repoDir
}

func gitClientTestCallSuccess(t *testing.T, srv *Server, name string, payload any, forbidden ...string) string {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal args for %s: %v", name, err)
	}
	res, handled := srv.callGitClientTool(context.Background(), name, raw)
	if !handled {
		t.Fatalf("expected %s to be handled by callGitClientTool", name)
	}
	if res.IsError || len(res.Content) == 0 {
		t.Fatalf("%s returned error: %+v", name, res)
	}
	out := res.Content[0].Text
	for _, secret := range forbidden {
		if secret != "" && strings.Contains(out, secret) {
			t.Fatalf("%s leaked forbidden secret in output:\n%s", name, out)
		}
	}
	return out
}

func TestGitClientToolsSchemaAndValidation(t *testing.T) {
	defs := gitClientTools()
	if len(defs) != 4 {
		t.Fatalf("expected 4 git client tools, got %d", len(defs))
	}

	expectedProps := map[string][]string{
		"zenit_git_clone": {
			"action", "cloneUrl", "targetDir", "parentDir", "path",
			"folderName", "instanceId", "branch", "depth", "recursive",
			"useTokenHttps", "defaultBranch", "createReadme", "gitignoreKind",
			"initialCommit", "remoteUrl", "addAsWorkspace", "workspaceName",
		},
		"zenit_git_changes": {
			"action", "path", "files", "all", "file", "staged",
			"message", "body", "amend", "stageAll", "includeUntracked", "strategy",
		},
		"zenit_git_history": {
			"action", "path", "query", "branch", "author", "file",
			"limit", "skip", "sha", "mode",
		},
		"zenit_git_branch_stash": {
			"action", "path", "branch", "force", "noFf", "squash",
			"oldName", "newName", "op", "message", "includeUntracked",
			"keepIndex", "ref", "remoteAction", "remoteName", "remoteUrl",
			"submoduleAction", "update", "tagName",
		},
	}

	seen := make(map[string]bool, len(defs))
	for _, def := range defs {
		wantProps, ok := expectedProps[def.Info.Name]
		if !ok {
			t.Errorf("unexpected git client tool %q", def.Info.Name)
			continue
		}
		if seen[def.Info.Name] {
			t.Errorf("duplicate git client tool %q", def.Info.Name)
		}
		seen[def.Info.Name] = true

		if def.Info.Category != "Git-Client" {
			t.Errorf("tool %s: expected category %q, got %q", def.Info.Name, "Git-Client", def.Info.Category)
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
	}

	for name := range expectedProps {
		if !seen[name] {
			t.Errorf("missing expected git client tool %q", name)
		}
	}

	// Unknown tool name must return handled=false.
	repoDir := gitClientTestInitRepo(t)
	srv := &Server{dataDir: t.TempDir(), workspacePath: repoDir}
	if _, handled := srv.callGitClientTool(context.Background(), "zenit_not_a_git_client_tool", json.RawMessage(`{}`)); handled {
		t.Fatalf("expected unknown tool name to return handled=false")
	}

	// Protected path fixture (.git directory).
	protectedGitDir := filepath.Join(t.TempDir(), ".git")
	if err := os.MkdirAll(protectedGitDir, 0o755); err != nil {
		t.Fatalf("mkdir protected .git: %v", err)
	}
	protectedPathJSON, _ := json.Marshal(map[string]any{"path": protectedGitDir})
	protectedCloneJSON, _ := json.Marshal(map[string]any{
		"action":    "clone",
		"cloneUrl":  "https://example.com/acme/repo.git",
		"targetDir": protectedGitDir,
	})
	protectedInitJSON, _ := json.Marshal(map[string]any{
		"action":     "init",
		"parentDir":  protectedGitDir,
		"folderName": "new-repo",
	})

	validationCases := []struct {
		name string
		tool string
		args json.RawMessage
	}{
		// zenit_git_clone
		{name: "clone invalid json", tool: "zenit_git_clone", args: json.RawMessage(`{invalid`)},
		{name: "clone unknown action", tool: "zenit_git_clone", args: json.RawMessage(`{"action":"invalid"}`)},
		{name: "clone missing cloneUrl", tool: "zenit_git_clone", args: json.RawMessage(`{"action":"clone","targetDir":"/tmp"}`)},
		{name: "clone missing targetDir", tool: "zenit_git_clone", args: json.RawMessage(`{"action":"clone","cloneUrl":"https://example.com/a/b.git"}`)},
		{name: "clone negative depth", tool: "zenit_git_clone", args: json.RawMessage(`{"action":"clone","cloneUrl":"https://example.com/a/b.git","targetDir":"/tmp","depth":-1}`)},
		{name: "clone protected targetDir", tool: "zenit_git_clone", args: protectedCloneJSON},
		{name: "init missing parentDir", tool: "zenit_git_clone", args: json.RawMessage(`{"action":"init","folderName":"demo"}`)},
		{name: "init missing folderName", tool: "zenit_git_clone", args: json.RawMessage(`{"action":"init","parentDir":"/tmp"}`)},
		{name: "init invalid gitignoreKind", tool: "zenit_git_clone", args: json.RawMessage(`{"action":"init","parentDir":"/tmp","folderName":"demo","gitignoreKind":"cobol"}`)},
		{name: "init protected parentDir", tool: "zenit_git_clone", args: protectedInitJSON},

		// zenit_git_changes
		{name: "changes unknown action", tool: "zenit_git_changes", args: json.RawMessage(`{"action":"invalid"}`)},
		{name: "changes protected path", tool: "zenit_git_changes", args: protectedPathJSON},
		{name: "changes diff missing file", tool: "zenit_git_changes", args: json.RawMessage(`{"action":"diff"}`)},
		{name: "changes stage missing files", tool: "zenit_git_changes", args: json.RawMessage(`{"action":"stage"}`)},
		{name: "changes unstage missing files", tool: "zenit_git_changes", args: json.RawMessage(`{"action":"unstage"}`)},
		{name: "changes discard missing files", tool: "zenit_git_changes", args: json.RawMessage(`{"action":"discard"}`)},
		{name: "changes commit missing message", tool: "zenit_git_changes", args: json.RawMessage(`{"action":"commit"}`)},
		{name: "changes resolve_conflict missing file", tool: "zenit_git_changes", args: json.RawMessage(`{"action":"resolve_conflict","strategy":"ours"}`)},
		{name: "changes resolve_conflict invalid strategy", tool: "zenit_git_changes", args: json.RawMessage(`{"action":"resolve_conflict","file":"a.txt","strategy":"magic"}`)},

		// zenit_git_history
		{name: "history unknown action", tool: "zenit_git_history", args: json.RawMessage(`{"action":"invalid"}`)},
		{name: "history protected path", tool: "zenit_git_history", args: protectedPathJSON},
		{name: "history log negative limit", tool: "zenit_git_history", args: json.RawMessage(`{"action":"log","limit":-1}`)},
		{name: "history log negative skip", tool: "zenit_git_history", args: json.RawMessage(`{"action":"log","skip":-2}`)},
		{name: "history show missing sha", tool: "zenit_git_history", args: json.RawMessage(`{"action":"show"}`)},
		{name: "history cherry_pick missing sha", tool: "zenit_git_history", args: json.RawMessage(`{"action":"cherry_pick"}`)},
		{name: "history revert missing sha", tool: "zenit_git_history", args: json.RawMessage(`{"action":"revert"}`)},
		{name: "history reset missing sha", tool: "zenit_git_history", args: json.RawMessage(`{"action":"reset"}`)},
		{name: "history reset invalid mode", tool: "zenit_git_history", args: json.RawMessage(`{"action":"reset","sha":"HEAD","mode":"nuclear"}`)},

		// zenit_git_branch_stash
		{name: "branch_stash unknown action", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"invalid"}`)},
		{name: "branch_stash protected path", tool: "zenit_git_branch_stash", args: protectedPathJSON},
		{name: "branch_stash merge missing branch", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"merge"}`)},
		{name: "branch_stash rebase missing branch", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"rebase"}`)},
		{name: "branch_stash delete_branch missing branch", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"delete_branch"}`)},
		{name: "branch_stash rename_branch missing oldName", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"rename_branch","newName":"b"}`)},
		{name: "branch_stash rename_branch missing newName", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"rename_branch","oldName":"a"}`)},
		{name: "branch_stash continue no op", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"continue"}`)},
		{name: "branch_stash abort invalid op", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"abort","op":"bogus"}`)},
		{name: "branch_stash remotes add missing name", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"remotes","remoteAction":"add","remoteUrl":"https://example.com/a/b.git"}`)},
		{name: "branch_stash remotes add missing url", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"remotes","remoteAction":"add","remoteName":"upstream"}`)},
		{name: "branch_stash remotes set_url missing url", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"remotes","remoteAction":"set_url","remoteName":"upstream"}`)},
		{name: "branch_stash remotes remove missing name", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"remotes","remoteAction":"remove"}`)},
		{name: "branch_stash remotes unknown subaction", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"remotes","remoteAction":"prune"}`)},
		{name: "branch_stash submodules unknown subaction", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"submodules","submoduleAction":"destroy"}`)},
		{name: "branch_stash delete_tag missing tagName", tool: "zenit_git_branch_stash", args: json.RawMessage(`{"action":"delete_tag"}`)},
	}

	for _, tc := range validationCases {
		res, handled := srv.callGitClientTool(context.Background(), tc.tool, tc.args)
		if !handled {
			t.Errorf("%s: expected handled=true", tc.name)
		}
		if !res.IsError {
			t.Errorf("%s: expected IsError=true, got %+v", tc.name, res)
		}
	}
}

func TestCallGitCloneToolEndToEnd(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: wsDir,
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// 1. action='init': initialize a fresh local Git repository inside the workspace root.
	initParent := filepath.Join(wsDir, "init-repos")
	if err := os.MkdirAll(initParent, 0o755); err != nil {
		t.Fatalf("mkdir initParent: %v", err)
	}
	initOut := gitClientTestCallSuccess(t, srv, "zenit_git_clone", map[string]any{
		"action":        "init",
		"parentDir":     initParent,
		"folderName":    "my-new-service",
		"defaultBranch": "main",
		"createReadme":  true,
		"gitignoreKind": "go",
		"initialCommit": true,
		"remoteUrl":     "https://example.com/acme/my-new-service.git",
	})
	var initResp struct {
		Action string                `json:"action"`
		Result gitops.InitRepoResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(initOut), &initResp); err != nil {
		t.Fatalf("decode init response: %v\n%s", err, initOut)
	}
	if initResp.Action != "init" || !initResp.Result.OK || initResp.Result.Branch != "main" {
		t.Fatalf("unexpected init response: %+v", initResp)
	}
	expectedInitPath := filepath.Join(initParent, "my-new-service")
	if filepath.Clean(initResp.Result.RepoPath) != filepath.Clean(expectedInitPath) {
		t.Fatalf("expected repoPath %s, got %s", expectedInitPath, initResp.Result.RepoPath)
	}
	if _, err := os.Stat(filepath.Join(expectedInitPath, "README.md")); err != nil {
		t.Fatalf("expected README.md in initialized repo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(expectedInitPath, ".gitignore")); err != nil {
		t.Fatalf("expected .gitignore in initialized repo: %v", err)
	}
	if head := gitClientTestRunGit(t, expectedInitPath, "rev-parse", "--verify", "HEAD"); head == "" {
		t.Fatalf("expected initial commit HEAD to exist")
	}

	// 2. action='clone': clone via local smart HTTP git-http-backend with in-memory PAT auth.
	execPath := gitClientTestRunGit(t, t.TempDir(), "--exec-path")
	backendPath := filepath.Join(execPath, "git-http-backend")
	if _, err := os.Stat(backendPath); err != nil {
		t.Skipf("git-http-backend not available at %s: %v", backendPath, err)
	}

	projectRoot := t.TempDir()
	bareDir := filepath.Join(projectRoot, "acme", "demo.git")
	if err := os.MkdirAll(bareDir, 0o755); err != nil {
		t.Fatalf("mkdir bareDir: %v", err)
	}
	gitClientTestRunGit(t, bareDir, "init", "--bare")
	gitClientTestRunGit(t, bareDir, "symbolic-ref", "HEAD", "refs/heads/main")

	seedDir := filepath.Join(t.TempDir(), "seed")
	gitClientTestRunGit(t, filepath.Dir(seedDir), "clone", bareDir, seedDir)
	gitClientTestRunGit(t, seedDir, "config", "user.name", "Seed Bot")
	gitClientTestRunGit(t, seedDir, "config", "user.email", "seed@example.com")
	gitClientTestRunGit(t, seedDir, "config", "commit.gpgsign", "false")
	gitClientTestRunGit(t, seedDir, "checkout", "-B", "main")
	gitClientTestWriteFile(t, seedDir, "app.go", "package main\n// v1\n")
	gitClientTestRunGit(t, seedDir, "add", "app.go")
	gitClientTestRunGit(t, seedDir, "commit", "-m", "feat: first commit")
	gitClientTestWriteFile(t, seedDir, "app.go", "package main\n// v2\n")
	gitClientTestRunGit(t, seedDir, "add", "app.go")
	gitClientTestRunGit(t, seedDir, "commit", "-m", "feat: second commit")
	gitClientTestRunGit(t, seedDir, "push", "-u", "origin", "main")
	gitClientTestRunGit(t, seedDir, "checkout", "-b", "develop")
	gitClientTestWriteFile(t, seedDir, "dev.txt", "develop branch\n")
	gitClientTestRunGit(t, seedDir, "add", "dev.txt")
	gitClientTestRunGit(t, seedDir, "commit", "-m", "chore: add develop marker")
	gitClientTestRunGit(t, seedDir, "push", "-u", "origin", "develop")

	var (
		mu          sync.Mutex
		authHeaders []string
	)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		authHeaders = append(authHeaders, r.Header.Get("Authorization"))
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
	}))
	defer ts.Close()

	const secretToken = "glpat-mcp-clone-secret-987654"
	store, err := gitforge.NewStore(dataDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	inst, err := store.Add(gitforge.InstanceConfig{
		Name:     "Local GitLab",
		Provider: gitforge.ProviderGitLab,
		BaseURL:  ts.URL,
		Token:    secretToken,
	})
	if err != nil {
		t.Fatalf("store.Add: %v", err)
	}

	cloneParent := filepath.Join(wsDir, "clones")
	cloneOut := gitClientTestCallSuccess(t, srv, "zenit_git_clone", map[string]any{
		"action":     "clone",
		"instanceId": inst.ID,
		"cloneUrl":   ts.URL + "/acme/demo.git",
		"targetDir":  cloneParent,
		"folderName": "demo-shallow",
		"branch":     "develop",
		"depth":      1,
	}, secretToken)

	var cloneResp struct {
		Action string               `json:"action"`
		Result gitforge.CloneResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(cloneOut), &cloneResp); err != nil {
		t.Fatalf("decode clone response: %v\n%s", err, cloneOut)
	}
	if cloneResp.Action != "clone" || cloneResp.Result.Branch != "develop" {
		t.Fatalf("unexpected clone response: %+v", cloneResp)
	}
	clonedDir := filepath.Join(cloneParent, "demo-shallow")
	if _, err := os.Stat(filepath.Join(clonedDir, "dev.txt")); err != nil {
		t.Fatalf("expected dev.txt from develop branch in clone: %v", err)
	}
	if commitCount := gitClientTestRunGit(t, clonedDir, "rev-list", "--count", "HEAD"); commitCount != "1" {
		t.Fatalf("expected shallow depth=1 commit count '1', got %q", commitCount)
	}
	cfgBytes, err := os.ReadFile(filepath.Join(clonedDir, ".git", "config"))
	if err != nil {
		t.Fatalf("read .git/config: %v", err)
	}
	if strings.Contains(string(cfgBytes), secretToken) {
		t.Fatalf("PAT token must never be persisted to .git/config")
	}

	mu.Lock()
	gotAuth := false
	for _, h := range authHeaders {
		if strings.HasPrefix(h, "Basic ") {
			gotAuth = true
			break
		}
	}
	mu.Unlock()
	if !gotAuth {
		t.Fatalf("expected HTTP Basic auth header to be injected during clone, got %v", authHeaders)
	}
}

func TestCallGitChangesToolEndToEnd(t *testing.T) {
	repoDir := gitClientTestInitRepo(t)
	srv, err := NewServer(Options{
		DataDir:       t.TempDir(),
		WorkspacePath: repoDir,
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// 1. Default action='status' on clean repo.
	statusOut := gitClientTestCallSuccess(t, srv, "zenit_git_changes", map[string]any{})
	var statusResp struct {
		Action string                   `json:"action"`
		Status gitops.WorkingTreeStatus `json:"status"`
	}
	if err := json.Unmarshal([]byte(statusOut), &statusResp); err != nil {
		t.Fatalf("decode status: %v\n%s", err, statusOut)
	}
	if statusResp.Action != "status" || !statusResp.Status.IsGitRepo || !statusResp.Status.Clean || statusResp.Status.Branch != "main" {
		t.Fatalf("unexpected initial status: %+v", statusResp)
	}

	// 2. Modify tracked file and create untracked file -> status & diff.
	gitClientTestWriteFile(t, repoDir, "README.md", "# Demo Repo\nUpdated line\n")
	gitClientTestWriteFile(t, repoDir, "scratch.txt", "temp untracked content\n")

	dirtyOut := gitClientTestCallSuccess(t, srv, "zenit_git_changes", map[string]any{"action": "status"})
	if err := json.Unmarshal([]byte(dirtyOut), &statusResp); err != nil {
		t.Fatalf("decode dirty status: %v", err)
	}
	if statusResp.Status.Clean || len(statusResp.Status.Unstaged) != 1 || len(statusResp.Status.Untracked) != 1 {
		t.Fatalf("unexpected dirty status: %+v", statusResp.Status)
	}

	diffOut := gitClientTestCallSuccess(t, srv, "zenit_git_changes", map[string]any{
		"action": "diff",
		"file":   "README.md",
		"staged": false,
	})
	var diffResp struct {
		Action string `json:"action"`
		File   string `json:"file"`
		Staged bool   `json:"staged"`
		Diff   string `json:"diff"`
	}
	if err := json.Unmarshal([]byte(diffOut), &diffResp); err != nil {
		t.Fatalf("decode diff: %v", err)
	}
	if !strings.Contains(diffResp.Diff, "+Updated line") {
		t.Fatalf("expected unstaged diff to contain '+Updated line', got:\n%s", diffResp.Diff)
	}

	// 3. Stage README.md -> check staged diff -> unstage -> discard both files.
	gitClientTestCallSuccess(t, srv, "zenit_git_changes", map[string]any{
		"action": "stage",
		"files":  []string{"README.md"},
	})
	stagedDiffOut := gitClientTestCallSuccess(t, srv, "zenit_git_changes", map[string]any{
		"action": "diff",
		"file":   "README.md",
		"staged": true,
	})
	if err := json.Unmarshal([]byte(stagedDiffOut), &diffResp); err != nil {
		t.Fatalf("decode staged diff: %v", err)
	}
	if !diffResp.Staged || !strings.Contains(diffResp.Diff, "+Updated line") {
		t.Fatalf("expected staged diff to contain '+Updated line', got:\n%s", diffResp.Diff)
	}

	gitClientTestCallSuccess(t, srv, "zenit_git_changes", map[string]any{
		"action": "unstage",
		"files":  []string{"README.md"},
	})
	gitClientTestCallSuccess(t, srv, "zenit_git_changes", map[string]any{
		"action": "discard",
		"files":  []string{"README.md", "scratch.txt"},
	})
	if _, err := os.Stat(filepath.Join(repoDir, "scratch.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected scratch.txt to be removed by discard")
	}

	// 4. Commit with stageAll=true and amend=true.
	gitClientTestWriteFile(t, repoDir, "feature.txt", "hello world\n")
	commitOut := gitClientTestCallSuccess(t, srv, "zenit_git_changes", map[string]any{
		"action":   "commit",
		"message":  "feat: add feature file",
		"body":     "Detailed body line",
		"stageAll": true,
	})
	var commitResp struct {
		Action string              `json:"action"`
		Commit gitops.CommitResult `json:"commit"`
	}
	if err := json.Unmarshal([]byte(commitOut), &commitResp); err != nil {
		t.Fatalf("decode commit response: %v", err)
	}
	if !commitResp.Commit.OK || commitResp.Commit.SHA == "" || commitResp.Commit.Subject != "feat: add feature file" {
		t.Fatalf("unexpected commit result: %+v", commitResp)
	}

	gitClientTestWriteFile(t, repoDir, "feature.txt", "hello amended world\n")
	amendOut := gitClientTestCallSuccess(t, srv, "zenit_git_changes", map[string]any{
		"action":   "commit",
		"message":  "feat: add amended feature file",
		"amend":    true,
		"stageAll": true,
	})
	if err := json.Unmarshal([]byte(amendOut), &commitResp); err != nil {
		t.Fatalf("decode amend response: %v", err)
	}
	if !commitResp.Commit.OK || commitResp.Commit.Subject != "feat: add amended feature file" {
		t.Fatalf("unexpected amend commit result: %+v", commitResp)
	}

	// 5. Conflict resolution (ours) + continue merge via zenit_git_branch_stash.
	gitClientTestRunGit(t, repoDir, "checkout", "-b", "side-conflict")
	gitClientTestWriteFile(t, repoDir, "conflict.txt", "side version\n")
	gitClientTestRunGit(t, repoDir, "add", "conflict.txt")
	gitClientTestRunGit(t, repoDir, "commit", "-m", "side: add conflict.txt")

	gitClientTestRunGit(t, repoDir, "checkout", "main")
	gitClientTestWriteFile(t, repoDir, "conflict.txt", "main version\n")
	gitClientTestRunGit(t, repoDir, "add", "conflict.txt")
	gitClientTestRunGit(t, repoDir, "commit", "-m", "main: add conflict.txt")

	// Trigger merge conflict (expected error from git merge).
	mergeRes, handled := srv.callGitClientTool(context.Background(), "zenit_git_branch_stash", json.RawMessage(`{"action":"merge","branch":"side-conflict"}`))
	if !handled || !mergeRes.IsError {
		t.Fatalf("expected merge conflict error, got handled=%v res=%+v", handled, mergeRes)
	}

	// Verify status reports conflict and inProgressOp='merge'.
	conflictStatusOut := gitClientTestCallSuccess(t, srv, "zenit_git_changes", map[string]any{"action": "status"})
	if err := json.Unmarshal([]byte(conflictStatusOut), &statusResp); err != nil {
		t.Fatalf("decode conflict status: %v", err)
	}
	if statusResp.Status.InProgressOp != "merge" || len(statusResp.Status.Conflicted) != 1 {
		t.Fatalf("expected merge conflict state, got %+v", statusResp.Status)
	}

	// Resolve with strategy='ours' and continue merge with auto-detected op.
	gitClientTestCallSuccess(t, srv, "zenit_git_changes", map[string]any{
		"action":   "resolve_conflict",
		"file":     "conflict.txt",
		"strategy": "ours",
	})
	contOut := gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{
		"action": "continue",
	})
	var contResp struct {
		Action string              `json:"action"`
		Op     string              `json:"op"`
		Result gitops.ActionResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(contOut), &contResp); err != nil {
		t.Fatalf("decode continue response: %v", err)
	}
	if contResp.Op != "merge" || !contResp.Result.Success {
		t.Fatalf("unexpected continue response: %+v", contResp)
	}
	resolvedBytes, err := os.ReadFile(filepath.Join(repoDir, "conflict.txt"))
	if err != nil {
		t.Fatalf("read conflict.txt: %v", err)
	}
	if string(resolvedBytes) != "main version\n" {
		t.Fatalf("expected ours resolution 'main version', got %q", string(resolvedBytes))
	}
}

func TestCallGitHistoryToolEndToEnd(t *testing.T) {
	repoDir := gitClientTestInitRepo(t)
	srv, err := NewServer(Options{
		DataDir:       t.TempDir(),
		WorkspacePath: repoDir,
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// Create a second commit on main.
	gitClientTestWriteFile(t, repoDir, "alpha.txt", "alpha v1\n")
	gitClientTestRunGit(t, repoDir, "add", "alpha.txt")
	gitClientTestRunGit(t, repoDir, "commit", "-m", "feat(alpha): create alpha file")
	alphaSHA := gitClientTestRunGit(t, repoDir, "rev-parse", "HEAD")

	// Create a feature branch commit to cherry-pick.
	gitClientTestRunGit(t, repoDir, "checkout", "-b", "feat/cherry")
	gitClientTestWriteFile(t, repoDir, "cherry.txt", "cherry content\n")
	gitClientTestRunGit(t, repoDir, "add", "cherry.txt")
	gitClientTestRunGit(t, repoDir, "commit", "-m", "feat(cherry): add cherry file")
	cherrySHA := gitClientTestRunGit(t, repoDir, "rev-parse", "HEAD")
	gitClientTestRunGit(t, repoDir, "checkout", "main")

	// 1. action='log' with query & file filters.
	logOut := gitClientTestCallSuccess(t, srv, "zenit_git_history", map[string]any{
		"action": "log",
		"query":  "alpha",
		"author": "Zenit Tester",
		"file":   "alpha.txt",
		"limit":  10,
	})
	var logResp struct {
		Action  string                  `json:"action"`
		Count   int                     `json:"count"`
		Commits []gitops.CommitLogEntry `json:"commits"`
	}
	if err := json.Unmarshal([]byte(logOut), &logResp); err != nil {
		t.Fatalf("decode log response: %v", err)
	}
	if logResp.Count != 1 || logResp.Commits[0].Hash != alphaSHA {
		t.Fatalf("unexpected log response: %+v", logResp)
	}

	// 2. action='show'
	showOut := gitClientTestCallSuccess(t, srv, "zenit_git_history", map[string]any{
		"action": "show",
		"sha":    alphaSHA,
	})
	var showResp struct {
		Action string              `json:"action"`
		Detail gitops.CommitDetail `json:"detail"`
	}
	if err := json.Unmarshal([]byte(showOut), &showResp); err != nil {
		t.Fatalf("decode show response: %v", err)
	}
	if showResp.Detail.Commit.Hash != alphaSHA || len(showResp.Detail.Files) != 1 || showResp.Detail.Files[0].Path != "alpha.txt" {
		t.Fatalf("unexpected commit detail: %+v", showResp.Detail)
	}

	// 3. action='cherry_pick'
	gitClientTestCallSuccess(t, srv, "zenit_git_history", map[string]any{
		"action": "cherry_pick",
		"sha":    cherrySHA,
	})
	if _, err := os.Stat(filepath.Join(repoDir, "cherry.txt")); err != nil {
		t.Fatalf("expected cherry.txt after cherry_pick: %v", err)
	}
	pickedSHA := gitClientTestRunGit(t, repoDir, "rev-parse", "HEAD")

	// 4. action='revert'
	gitClientTestCallSuccess(t, srv, "zenit_git_history", map[string]any{
		"action": "revert",
		"sha":    pickedSHA,
	})
	if _, err := os.Stat(filepath.Join(repoDir, "cherry.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected cherry.txt to be removed by revert")
	}

	// 5. action='reset' (soft reset back to alphaSHA).
	resetOut := gitClientTestCallSuccess(t, srv, "zenit_git_history", map[string]any{
		"action": "reset",
		"sha":    alphaSHA,
		"mode":   "soft",
	})
	var resetResp struct {
		Action string              `json:"action"`
		Mode   string              `json:"mode"`
		Result gitops.ActionResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(resetOut), &resetResp); err != nil {
		t.Fatalf("decode reset response: %v", err)
	}
	if resetResp.Mode != "soft" || !resetResp.Result.Success {
		t.Fatalf("unexpected reset response: %+v", resetResp)
	}
	if head := gitClientTestRunGit(t, repoDir, "rev-parse", "HEAD"); head != alphaSHA {
		t.Fatalf("expected HEAD %s after soft reset, got %s", alphaSHA, head)
	}
}

func TestCallGitBranchStashToolEndToEnd(t *testing.T) {
	repoDir := gitClientTestInitRepo(t)
	srv, err := NewServer(Options{
		DataDir:       t.TempDir(),
		WorkspacePath: repoDir,
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// Create a feature branch and a rebase branch.
	gitClientTestRunGit(t, repoDir, "checkout", "-b", "feat/old")
	gitClientTestWriteFile(t, repoDir, "feat.txt", "feature work\n")
	gitClientTestRunGit(t, repoDir, "add", "feat.txt")
	gitClientTestRunGit(t, repoDir, "commit", "-m", "feat: add feat.txt")

	gitClientTestRunGit(t, repoDir, "checkout", "main")
	gitClientTestRunGit(t, repoDir, "checkout", "-b", "feat/rebase-me")
	gitClientTestWriteFile(t, repoDir, "rebase.txt", "rebase work\n")
	gitClientTestRunGit(t, repoDir, "add", "rebase.txt")
	gitClientTestRunGit(t, repoDir, "commit", "-m", "feat: add rebase.txt")
	gitClientTestRunGit(t, repoDir, "checkout", "main")

	// 1. branches
	branchesOut := gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{})
	var branchesResp struct {
		Action   string                   `json:"action"`
		Count    int                      `json:"count"`
		Branches []gitops.LocalBranchInfo `json:"branches"`
	}
	if err := json.Unmarshal([]byte(branchesOut), &branchesResp); err != nil {
		t.Fatalf("decode branches: %v", err)
	}
	if branchesResp.Action != "branches" || branchesResp.Count < 3 {
		t.Fatalf("unexpected branches response: %+v", branchesResp)
	}

	// 2. rename_branch
	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{
		"action":  "rename_branch",
		"oldName": "feat/old",
		"newName": "feat/renamed",
	})

	// 3. merge (--no-ff)
	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{
		"action": "merge",
		"branch": "feat/renamed",
		"noFf":   true,
	})
	if _, err := os.Stat(filepath.Join(repoDir, "feat.txt")); err != nil {
		t.Fatalf("expected feat.txt on main after merge: %v", err)
	}

	// 4. rebase feat/rebase-me onto main
	gitClientTestRunGit(t, repoDir, "checkout", "feat/rebase-me")
	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{
		"action": "rebase",
		"branch": "main",
	})
	if _, err := os.Stat(filepath.Join(repoDir, "feat.txt")); err != nil {
		t.Fatalf("expected feat.txt in rebased branch: %v", err)
	}
	gitClientTestRunGit(t, repoDir, "checkout", "main")

	// 5. delete_branch
	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{
		"action": "delete_branch",
		"branch": "feat/renamed",
	})

	// 6. abort in-progress merge conflict (auto-detected op).
	gitClientTestRunGit(t, repoDir, "checkout", "-b", "conflict-abort")
	gitClientTestWriteFile(t, repoDir, "README.md", "# Conflict Branch\n")
	gitClientTestRunGit(t, repoDir, "add", "README.md")
	gitClientTestRunGit(t, repoDir, "commit", "-m", "conflict branch edit")
	gitClientTestRunGit(t, repoDir, "checkout", "main")
	gitClientTestWriteFile(t, repoDir, "README.md", "# Main Branch Edit\n")
	gitClientTestRunGit(t, repoDir, "add", "README.md")
	gitClientTestRunGit(t, repoDir, "commit", "-m", "main edit")

	mergeRes, _ := srv.callGitClientTool(context.Background(), "zenit_git_branch_stash", json.RawMessage(`{"action":"merge","branch":"conflict-abort"}`))
	if !mergeRes.IsError {
		t.Fatalf("expected merge conflict error before abort")
	}
	abortOut := gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{"action": "abort"})
	var abortResp struct {
		Action string              `json:"action"`
		Op     string              `json:"op"`
		Result gitops.ActionResult `json:"result"`
	}
	if err := json.Unmarshal([]byte(abortOut), &abortResp); err != nil {
		t.Fatalf("decode abort response: %v", err)
	}
	if abortResp.Op != "merge" || !abortResp.Result.Success {
		t.Fatalf("unexpected abort response: %+v", abortResp)
	}

	// 7. Stash lifecycle: save -> list -> diff -> apply -> save -> pop -> save -> drop.
	gitClientTestWriteFile(t, repoDir, "README.md", "# Stashed Change\n")
	gitClientTestWriteFile(t, repoDir, "untracked_stash.txt", "stash untracked\n")
	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{
		"action":           "stash_save",
		"message":          "wip: mcp stash test",
		"includeUntracked": true,
	})

	stashListOut := gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{"action": "stash_list"})
	var stashListResp struct {
		Action  string              `json:"action"`
		Count   int                 `json:"count"`
		Stashes []gitops.StashEntry `json:"stashes"`
	}
	if err := json.Unmarshal([]byte(stashListOut), &stashListResp); err != nil {
		t.Fatalf("decode stash_list: %v", err)
	}
	if stashListResp.Count != 1 || !strings.Contains(stashListResp.Stashes[0].Message, "wip: mcp stash test") {
		t.Fatalf("unexpected stash_list: %+v", stashListResp)
	}

	stashDiffOut := gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{
		"action": "stash_diff",
		"ref":    "stash@{0}",
	})
	var stashDiffResp struct {
		Action string `json:"action"`
		Ref    string `json:"ref"`
		Diff   string `json:"diff"`
	}
	if err := json.Unmarshal([]byte(stashDiffOut), &stashDiffResp); err != nil {
		t.Fatalf("decode stash_diff: %v", err)
	}
	if !strings.Contains(stashDiffResp.Diff, "Stashed Change") {
		t.Fatalf("expected stash diff to include Stashed Change, got:\n%s", stashDiffResp.Diff)
	}

	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{"action": "stash_apply", "ref": "stash@{0}"})
	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{"action": "stash_drop", "ref": "stash@{0}"})
	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{"action": "stash_save", "message": "wip: pop test", "includeUntracked": true})
	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{"action": "stash_pop"})

	stashAfterPopOut := gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{"action": "stash_list"})
	if err := json.Unmarshal([]byte(stashAfterPopOut), &stashListResp); err != nil {
		t.Fatalf("decode stash_list after pop: %v", err)
	}
	if stashListResp.Count != 0 {
		t.Fatalf("expected 0 stashes after pop, got %d", stashListResp.Count)
	}

	// 8. Remotes lifecycle: add -> list -> set_url -> list -> remove -> list.
	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{
		"action":       "remotes",
		"remoteAction": "add",
		"remoteName":   "upstream",
		"remoteUrl":    "https://example.com/org/repo.git",
	})
	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{
		"action":       "remotes",
		"remoteAction": "set_url",
		"remoteName":   "upstream",
		"remoteUrl":    "https://example.com/org/repo-v2.git",
	})
	remotesOut := gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{"action": "remotes"})
	var remotesResp struct {
		Action  string               `json:"action"`
		Count   int                  `json:"count"`
		Remotes []gitops.RemoteEntry `json:"remotes"`
	}
	if err := json.Unmarshal([]byte(remotesOut), &remotesResp); err != nil {
		t.Fatalf("decode remotes: %v", err)
	}
	if remotesResp.Count != 1 || remotesResp.Remotes[0].Name != "upstream" || remotesResp.Remotes[0].FetchURL != "https://example.com/org/repo-v2.git" {
		t.Fatalf("unexpected remotes: %+v", remotesResp)
	}
	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{
		"action":       "remotes",
		"remoteAction": "remove",
		"remoteName":   "upstream",
	})

	// 9. Submodules list & update.
	subOut := gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{"action": "submodules"})
	var subResp struct {
		Action          string                  `json:"action"`
		SubmoduleAction string                  `json:"submoduleAction"`
		Count           int                     `json:"count"`
		Submodules      []gitops.SubmoduleEntry `json:"submodules"`
	}
	if err := json.Unmarshal([]byte(subOut), &subResp); err != nil {
		t.Fatalf("decode submodules: %v", err)
	}
	if subResp.SubmoduleAction != "list" || subResp.Count != 0 {
		t.Fatalf("unexpected submodules response: %+v", subResp)
	}
	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{
		"action":          "submodules",
		"submoduleAction": "update",
	})

	// 10. Delete local tag.
	gitClientTestRunGit(t, repoDir, "tag", "v0.9.0-temp")
	gitClientTestCallSuccess(t, srv, "zenit_git_branch_stash", map[string]any{
		"action":  "delete_tag",
		"tagName": "v0.9.0-temp",
	})
	if tags := gitClientTestRunGit(t, repoDir, "tag", "-l", "v0.9.0-temp"); tags != "" {
		t.Fatalf("expected tag v0.9.0-temp to be deleted, still got %q", tags)
	}
}

func TestMCPPathConfinementAndSelfSSRF(t *testing.T) {
	dataDir := t.TempDir()
	wsDir := t.TempDir()
	outsideDir := t.TempDir()

	// Create a symlink inside wsDir pointing outside wsDir, plus a symlink pointing into a protected .ssh dir.
	escapeLink := filepath.Join(wsDir, "escape-link")
	if err := os.Symlink(outsideDir, escapeLink); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	protectedTarget := filepath.Join(outsideDir, ".ssh")
	if err := os.MkdirAll(protectedTarget, 0o700); err != nil {
		t.Fatalf("mkdir protectedTarget: %v", err)
	}
	protectedLink := filepath.Join(wsDir, "ssh-link")
	if err := os.Symlink(protectedTarget, protectedLink); err != nil {
		t.Fatalf("symlink protected: %v", err)
	}

	srv, err := NewServer(Options{
		DataDir:       dataDir,
		WorkspacePath: wsDir,
		Version:       "test",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	defer srv.Close()

	// 1. resolveForgeRepoPath strictly rejects path traversal, outside dirs, symlink escapes, and protected paths
	badForgePaths := []string{
		outsideDir,
		filepath.Join(wsDir, "..", filepath.Base(outsideDir)),
		escapeLink,
		filepath.Join(escapeLink, "sub"),
		filepath.Join(wsDir, ".git"),
		filepath.Join(wsDir, ".ssh"),
		filepath.Join(wsDir, ".zenit-ops"),
	}
	for _, p := range badForgePaths {
		if got, err := srv.resolveForgeRepoPath(p, false); err == nil {
			t.Errorf("resolveForgeRepoPath(%q) MUST fail confinement, got %q", p, got)
		}
	}

	// 1b. resolveSafeGitTargetDir allows valid non-protected user directories while rejecting system/secret dirs and symlinks to them
	if got, err := srv.resolveSafeGitTargetDir(outsideDir); err != nil || got == "" {
		t.Errorf("resolveSafeGitTargetDir(%q) should allow valid non-protected user dir, got path=%q err=%v", outsideDir, got, err)
	}
	badCloneTargets := []string{
		filepath.Join(wsDir, ".git"),
		filepath.Join(wsDir, ".ssh"),
		filepath.Join(wsDir, ".zenit-ops"),
		protectedLink,
		filepath.Join(protectedLink, "sub"),
		dataDir,
		"/etc",
		"/etc/nginx",
		"/proc",
		"/proc/self",
		"/",
	}
	for _, p := range badCloneTargets {
		if got, err := srv.resolveSafeGitTargetDir(p); err == nil {
			t.Errorf("resolveSafeGitTargetDir(%q) MUST reject protected/system path, got %q", p, got)
		}
	}

	// 2. zenit_git_clone (init & clone) rejects traversal folderName, protected/system targetDir, and symlink to protected dir
	escapeCases := []map[string]any{
		{"action": "init", "parentDir": "/etc", "folderName": "evil"},
		{"action": "init", "parentDir": "/proc", "folderName": "evil"},
		{"action": "init", "parentDir": protectedLink, "folderName": "evil"},
		{"action": "init", "parentDir": dataDir, "folderName": "evil"},
		{"action": "init", "parentDir": wsDir, "folderName": "../escape"},
		{"action": "init", "parentDir": wsDir, "folderName": ".ssh"},
		{"action": "clone", "cloneUrl": "https://example.com/a/b.git", "targetDir": "/etc"},
		{"action": "clone", "cloneUrl": "https://example.com/a/b.git", "targetDir": protectedLink},
		{"action": "clone", "cloneUrl": "https://example.com/a/b.git", "targetDir": wsDir, "folderName": "../../escape"},
		{"action": "clone", "cloneUrl": "https://example.com/a/.ssh.git", "targetDir": wsDir},
	}
	for i, payload := range escapeCases {
		raw, _ := json.Marshal(payload)
		res, handled := srv.callGitClientTool(context.Background(), "zenit_git_clone", raw)
		if !handled || !res.IsError {
			t.Errorf("escape case %d (%v) MUST be rejected, got handled=%v res=%+v", i, payload, handled, res)
		}
	}

	// 3. zenit_git_changes rejects outside repo path & symlink escape
	for _, bad := range []string{outsideDir, escapeLink} {
		raw, _ := json.Marshal(map[string]any{"action": "status", "path": bad})
		res, handled := srv.callGitClientTool(context.Background(), "zenit_git_changes", raw)
		if !handled || !res.IsError {
			t.Errorf("zenit_git_changes(path=%q) MUST fail confinement, got handled=%v res=%+v", bad, handled, res)
		}
	}

	// 4. Self-SSRF & cloud metadata blocking on zenit_api_request, zenit_browser_audit,
	//    zenit_browser_navigate, zenit_browser_test, and zenit_service_logs.
	//    Default port 3333 + metadata are always blocked; custom daemon port 4310 is blocked when configured.
	srv.SetDaemonURL("http://127.0.0.1:4310")
	selfBlockedURLs := []string{
		"http://127.0.0.1:4310/api/workspaces",
		"http://localhost:4310/api/health",
		"http://127.0.0.1:3333/api/workspaces",
		"http://169.254.169.254/latest/meta-data/",
		"http://metadata.google.internal/computeMetadata/v1/",
	}
	for _, u := range selfBlockedURLs {
		apiArgs, _ := json.Marshal(map[string]any{"method": "GET", "url": u})
		if res := srv.toolAPIRequest(context.Background(), apiArgs); !res.IsError {
			t.Errorf("toolAPIRequest(%q) MUST be blocked by self-SSRF/metadata guard", u)
		}
		browserArgs, _ := json.Marshal(map[string]any{"url": u})
		if res := srv.toolBrowserAudit(context.Background(), browserArgs); !res.IsError {
			t.Errorf("toolBrowserAudit(%q) MUST be blocked by self-SSRF/metadata guard", u)
		}
		if res := srv.toolBrowserNavigate(context.Background(), browserArgs); !res.IsError {
			t.Errorf("toolBrowserNavigate(%q) MUST be blocked by self-SSRF/metadata guard", u)
		}
		if res := srv.toolBrowserTest(context.Background(), browserArgs); !res.IsError {
			t.Errorf("toolBrowserTest(%q) MUST be blocked by self-SSRF/metadata guard", u)
		}
		svcArgs, _ := json.Marshal(map[string]any{"healthUrl": u})
		if res := srv.toolServiceLogs(context.Background(), svcArgs); !res.IsError {
			t.Errorf("toolServiceLogs(%q) MUST be blocked by self-SSRF/metadata/loopback guard", u)
		}
	}
}

func TestGitCloneRefusesAutoloadDirsUnderHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	srv := &Server{dataDir: t.TempDir(), workspacePath: t.TempDir()}
	for _, args := range []map[string]any{
		// ~/.config/git/config is read as global git config (core.fsmonitor runs commands).
		{"action": "clone", "cloneUrl": "https://example.com/acme/git.git", "targetDir": "~/.config"},
		{"action": "clone", "cloneUrl": "https://example.com/acme/bin.git", "targetDir": "~/.local"},
		{"action": "clone", "cloneUrl": "https://example.com/acme/bin.git", "targetDir": "~"},
		{"action": "clone", "cloneUrl": "https://example.com/acme/LaunchAgents.git", "targetDir": "~/Library"},
		{"action": "init", "parentDir": home, "folderName": "bin"},
		{"action": "init", "parentDir": filepath.Join(home, ".config"), "folderName": "autostart"},
	} {
		raw, _ := json.Marshal(args)
		res, _ := srv.callGitClientTool(context.Background(), "zenit_git_clone", raw)
		if !res.IsError || !strings.Contains(res.Content[0].Text, "Geschützter") {
			t.Fatalf("zenit_git_clone %s must be refused, got %+v", raw, res)
		}
	}
	for _, dir := range []string{"bin", ".config"} {
		if _, err := os.Stat(filepath.Join(home, dir)); err == nil {
			t.Fatalf("refused clone/init created ~/%s", dir)
		}
	}
	// Ordinary project directories below home stay allowed.
	if got, err := srv.resolveSafeGitTargetDir(filepath.Join(home, "projects")); err != nil || got == "" {
		t.Fatalf("~/projects must stay a valid clone target, got %q, %v", got, err)
	}

	// Inside a workspace the user registered below a hidden dir, cloning stays allowed.
	store, err := config.NewStore(srv.dataDir)
	if err != nil {
		t.Fatal(err)
	}
	dotfiles := filepath.Join(home, ".dotfiles")
	if err := os.MkdirAll(dotfiles, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddWorkspace("dotfiles", dotfiles, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.resolveSafeGitTargetDir("~/.dotfiles/vendor"); err != nil {
		t.Fatalf("clone into a registered workspace must stay allowed: %v", err)
	}
	if _, err := srv.resolveSafeGitTargetDir("~/.config"); err == nil {
		t.Fatal("a registered workspace must not lift the rule for its sibling ~/.config")
	}
}

func TestGitCloneAutoloadRuleHoldsOnSymlinkedHome(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	base := t.TempDir()
	realHome := filepath.Join(base, "var", "home", "u")
	if err := os.MkdirAll(filepath.Join(realHome, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	linkHome := filepath.Join(base, "home-u")
	if err := os.Symlink(realHome, linkHome); err != nil {
		t.Fatal(err)
	}
	// e.g. a symlink committed in a previously cloned repo
	if err := os.MkdirAll(filepath.Join(realHome, "code"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(realHome, ".config"), filepath.Join(realHome, "code", "cfg")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", linkHome)
	srv := &Server{dataDir: t.TempDir(), workspacePath: t.TempDir()}
	if _, err := srv.resolveSafeGitTargetDir("~/code/cfg/autostart"); err == nil {
		t.Fatal("a symlink into ~/.config must be refused on a symlinked home")
	}
}
