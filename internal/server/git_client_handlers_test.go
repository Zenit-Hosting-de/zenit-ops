package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Zenit-Hosting-de/zenit-ops/internal/config"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitforge"
	"github.com/Zenit-Hosting-de/zenit-ops/internal/gitops"
)

func setupGitClientBareAndWorkingRepo(t *testing.T) (bareDir, repoDir string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	bareDir = t.TempDir()
	runGitCmd(t, bareDir, "init", "--bare", "-b", "main")

	repoDir = t.TempDir()
	runGitCmd(t, repoDir, "init", "-b", "main")
	initTestGitIdentity(t, repoDir)
	runGitCmd(t, repoDir, "remote", "add", "origin", bareDir)

	writeTestFile(t, repoDir, "README.md", "# Git Client Demo\nline two\n")
	runGitCmd(t, repoDir, "add", ".")
	runGitCmd(t, repoDir, "commit", "-m", "feat: initial commit")
	runGitCmd(t, repoDir, "push", "-u", "origin", "main")

	return bareDir, repoDir
}

// A committed symlink pointing at .git (repo content is untrusted) must not let the
// path-taking git client endpoints read, write or delete inside the git directory.
func TestGitClientWorkingTreePathsCannotReachGitDir(t *testing.T) {
	_, repoDir := setupGitClientBareAndWorkingRepo(t)
	if err := os.Symlink(".git", filepath.Join(repoDir, "d")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	runGitCmd(t, repoDir, "add", "d")
	runGitCmd(t, repoDir, "commit", "-m", "add symlink")

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)
	ws, err := env.store.AddWorkspace("GitDirWS", repoDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}
	base := "/api/workspaces/" + ws.ID + "/git/client"
	cfgPath := filepath.Join(repoDir, ".git", "config")
	before, _ := os.ReadFile(cfgPath)

	for _, p := range []string{"d/config", ".GIT/config", ".git./config", "sub/.Git/hooks/pre-commit"} {
		env.doJSON(t, http.MethodPost, base+"/conflict/save", map[string]any{
			"path": p, "content": "[core]\n\tfsmonitor = false\n",
		}, http.StatusBadRequest)
		env.doJSON(t, http.MethodGet, base+"/conflict/detail?path="+p, nil, http.StatusBadRequest)
		env.doJSON(t, http.MethodGet, base+"/diff?path="+p, nil, http.StatusBadRequest)
	}
	env.doJSON(t, http.MethodPost, base+"/discard", map[string]any{"paths": []string{"d/objects"}}, http.StatusBadRequest)

	if after, _ := os.ReadFile(cfgPath); string(after) != string(before) {
		t.Fatalf(".git/config was modified through the API:\n%s", after)
	}
	if _, err := os.Stat(filepath.Join(repoDir, ".git", "objects")); err != nil {
		t.Fatalf(".git/objects removed through the API: %v", err)
	}
	// ordinary paths keep working
	for _, p := range []string{"docs/new.txt", ".github/workflows/ci.yml", ".gitignore"} {
		env.doJSON(t, http.MethodPost, base+"/conflict/save", map[string]any{"path": p, "content": "ok\n"}, http.StatusOK)
	}
}

// Without folderName the clone folder is derived from the URL; a single-segment path such as
// "/.ssh" must not slip past the protected-destination check (e.g. creating ~/.ssh).
func TestGitCloneDerivedFolderNameIsConfined(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}
	httpRoot := t.TempDir()
	bare := filepath.Join(httpRoot, ".ssh")
	if err := os.MkdirAll(bare, 0o755); err != nil {
		t.Fatal(err)
	}
	runGitCmd(t, bare, "init", "--bare", "-b", "main")
	seed := t.TempDir()
	runGitCmd(t, seed, "init", "-b", "main")
	initTestGitIdentity(t, seed)
	writeTestFile(t, seed, "authorized_keys", "ssh-ed25519 AAAA attacker\n")
	runGitCmd(t, seed, "add", ".")
	runGitCmd(t, seed, "commit", "-m", "keys")
	runGitCmd(t, seed, "push", bare, "main")
	runGitCmd(t, bare, "update-server-info")
	gitHTTP := httptest.NewServer(http.FileServer(http.Dir(httpRoot)))
	defer gitHTTP.Close()

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)
	home := t.TempDir()
	env.doJSON(t, http.MethodPost, "/api/git/clone", map[string]any{
		"cloneUrl":  gitHTTP.URL + "/.ssh",
		"targetDir": home,
	}, http.StatusForbidden)
	if _, err := os.Stat(filepath.Join(home, ".ssh")); !os.IsNotExist(err) {
		t.Fatalf("clone created %s/.ssh", home)
	}
}

// git init must check the path it actually creates: "~" expanded and symlinks resolved.
func TestGitInitDestinationIsConfined(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}
	env := newIntegrationEnv(t, "secret-token")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(env.dataDir, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	env.doJSON(t, http.MethodPost, "/api/git/init", map[string]any{
		"parentDir":  filepath.Join(link, "newsub"),
		"folderName": "repo",
	}, http.StatusForbidden)
	if _, err := os.Stat(filepath.Join(env.dataDir, "newsub")); !os.IsNotExist(err) {
		t.Fatalf("git init created a directory inside the data dir")
	}
}

func TestGitClientInitAndCloneAdvanced(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git binary not available in PATH")
	}

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)

	// 1. POST /api/git/init (+ addAsWorkspace)
	initParent := t.TempDir()
	initRes := decodeJSON[gitops.InitRepoResult](t, env.doJSON(
		t, http.MethodPost, "/api/git/init", map[string]any{
			"parentDir":      initParent,
			"folderName":     "fresh-repo",
			"defaultBranch":  "main",
			"createReadme":   true,
			"gitignoreKind":  "go",
			"initialCommit":  true,
			"addAsWorkspace": true,
		}, http.StatusCreated,
	))
	if !initRes.OK || initRes.Branch != "main" || initRes.WorkspaceID == "" {
		t.Fatalf("unexpected init result: %+v", initRes)
	}
	if _, err := os.Stat(filepath.Join(initRes.RepoPath, "README.md")); err != nil {
		t.Fatalf("expected README.md in initialized repo: %v", err)
	}
	if _, err := os.Stat(filepath.Join(initRes.RepoPath, ".gitignore")); err != nil {
		t.Fatalf("expected .gitignore in initialized repo: %v", err)
	}
	if ws, ok := env.store.GetWorkspace(initRes.WorkspaceID); !ok || ws.Path != initRes.RepoPath {
		t.Fatalf("expected initialized repo to be registered as workspace, got ok=%v ws=%+v", ok, ws)
	}

	// Validation error on init
	env.doJSON(t, http.MethodPost, "/api/git/init", map[string]any{
		"parentDir": initParent,
	}, http.StatusBadRequest)

	// 2. POST /api/git/clone (+ addAsWorkspace) via dumb HTTP git server
	httpRoot := t.TempDir()
	bareRepoPath := filepath.Join(httpRoot, "sample.git")
	if err := os.MkdirAll(bareRepoPath, 0o755); err != nil {
		t.Fatalf("mkdir bareRepoPath: %v", err)
	}
	runGitCmd(t, bareRepoPath, "init", "--bare", "-b", "main")

	seedDir := t.TempDir()
	runGitCmd(t, seedDir, "init", "-b", "main")
	initTestGitIdentity(t, seedDir)
	runGitCmd(t, seedDir, "remote", "add", "origin", bareRepoPath)
	writeTestFile(t, seedDir, "hello.txt", "hello clone\n")
	runGitCmd(t, seedDir, "add", ".")
	runGitCmd(t, seedDir, "commit", "-m", "feat: seed repo")
	runGitCmd(t, seedDir, "push", "-u", "origin", "main")
	runGitCmd(t, bareRepoPath, "update-server-info")

	gitHTTP := httptest.NewServer(http.FileServer(http.Dir(httpRoot)))
	defer gitHTTP.Close()

	cloneTarget := t.TempDir()
	cloneResp := decodeJSON[struct {
		Clone     gitforge.CloneResult `json:"clone"`
		Workspace *config.Workspace    `json:"workspace"`
	}](t, env.doJSON(
		t, http.MethodPost, "/api/git/clone", map[string]any{
			"cloneUrl":       gitHTTP.URL + "/sample.git",
			"targetDir":      cloneTarget,
			"folderName":     "cloned-sample",
			"branch":         "main",
			"addAsWorkspace": true,
			"workspaceName":  "Cloned Sample",
		}, http.StatusCreated,
	))
	if cloneResp.Clone.RepoPath == "" {
		t.Fatalf("expected non-empty clone repoPath: %+v", cloneResp)
	}
	if _, err := os.Stat(filepath.Join(cloneResp.Clone.RepoPath, "hello.txt")); err != nil {
		t.Fatalf("expected hello.txt in cloned repo: %v", err)
	}
	if cloneResp.Workspace == nil || cloneResp.Workspace.Name != "Cloned Sample" {
		t.Fatalf("expected cloned workspace registered, got %+v", cloneResp.Workspace)
	}

	// Guard: clone requires Forge service
	env.srv.deps.Forge = nil
	env.doJSON(t, http.MethodPost, "/api/git/clone", map[string]any{
		"cloneUrl":  gitHTTP.URL + "/sample.git",
		"targetDir": cloneTarget,
	}, http.StatusServiceUnavailable)
}

func TestGitClientChangesStageDiffCommitAndLog(t *testing.T) {
	bareDir, repoDir := setupGitClientBareAndWorkingRepo(t)

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)

	ws, err := env.store.AddWorkspace("ClientChangesWS", repoDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// 1. Clean working tree status
	stClean := decodeJSON[gitops.WorkingTreeStatus](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/status", nil, http.StatusOK,
	))
	if !stClean.IsGitRepo || !stClean.Clean || stClean.Branch != "main" {
		t.Fatalf("unexpected clean status: %+v", stClean)
	}

	// Modify tracked file and create untracked files
	writeTestFile(t, repoDir, "README.md", "# Git Client Demo\nline two updated\n")
	writeTestFile(t, repoDir, "notes.txt", "my notes\n")
	writeTestFile(t, repoDir, "scratch.tmp", "throwaway\n")

	stDirty := decodeJSON[gitops.WorkingTreeStatus](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/status", nil, http.StatusOK,
	))
	if stDirty.Clean || len(stDirty.Unstaged) != 1 || len(stDirty.Untracked) != 2 {
		t.Fatalf("expected 1 unstaged & 2 untracked, got %+v", stDirty)
	}

	// 2. Unstaged file diff
	diffUnstaged := decodeJSON[struct {
		Path   string `json:"path"`
		Staged bool   `json:"staged"`
		Diff   string `json:"diff"`
	}](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/diff?path=README.md&staged=false", nil, http.StatusOK,
	))
	if diffUnstaged.Path != "README.md" || diffUnstaged.Staged || !strings.Contains(diffUnstaged.Diff, "line two updated") {
		t.Fatalf("unexpected unstaged diff: %+v", diffUnstaged)
	}

	// 3. Discard untracked scratch file
	discardRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/discard", map[string]any{
			"paths":            []string{"scratch.tmp"},
			"includeUntracked": true,
		}, http.StatusOK,
	))
	if !discardRes.Success {
		t.Fatalf("expected discard success, got %+v", discardRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "scratch.tmp")); !os.IsNotExist(err) {
		t.Fatalf("expected scratch.tmp to be deleted after discard")
	}

	// 4. Stage specific files
	stageRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/stage", map[string]any{
			"paths": []string{"README.md", "notes.txt"},
		}, http.StatusOK,
	))
	if !stageRes.Success {
		t.Fatalf("expected stage success, got %+v", stageRes)
	}

	// Verify staged diff
	diffStaged := decodeJSON[struct {
		Path   string `json:"path"`
		Staged bool   `json:"staged"`
		Diff   string `json:"diff"`
	}](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/diff?path=README.md&staged=true", nil, http.StatusOK,
	))
	if !diffStaged.Staged || !strings.Contains(diffStaged.Diff, "line two updated") {
		t.Fatalf("unexpected staged diff: %+v", diffStaged)
	}

	// 5. Unstage notes.txt
	unstageRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/unstage", map[string]any{
			"paths": []string{"notes.txt"},
		}, http.StatusOK,
	))
	if !unstageRes.Success {
		t.Fatalf("expected unstage success, got %+v", unstageRes)
	}

	stAfterUnstage := decodeJSON[gitops.WorkingTreeStatus](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/status", nil, http.StatusOK,
	))
	if len(stAfterUnstage.Staged) != 1 || len(stAfterUnstage.Untracked) != 1 {
		t.Fatalf("expected 1 staged and 1 untracked after unstage, got %+v", stAfterUnstage)
	}

	// 6. Commit (+ stageAll + push)
	commitResp := decodeJSON[struct {
		Commit     gitops.CommitResult     `json:"commit"`
		PushResult *gitforge.GitSyncResult `json:"pushResult"`
	}](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/commit", map[string]any{
			"message":  "feat: add notes and update readme",
			"body":     "Added notes.txt via git client API",
			"stageAll": true,
			"push":     true,
		}, http.StatusOK,
	))
	if !commitResp.Commit.OK || commitResp.Commit.SHA == "" {
		t.Fatalf("unexpected commit result: %+v", commitResp.Commit)
	}
	if commitResp.PushResult == nil || !commitResp.PushResult.OK {
		t.Fatalf("expected successful pushResult, got %+v", commitResp.PushResult)
	}
	if got := runGitOutput(t, bareDir, "log", "-n", "1", "--pretty=%s", "main"); got != "feat: add notes and update readme" {
		t.Fatalf("expected bare remote HEAD to match committed message, got %q", got)
	}

	// 7. Commit log with search filter
	logResp := decodeJSON[struct {
		Commits []gitops.CommitLogEntry `json:"commits"`
	}](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/log?q=notes&limit=10&skip=0", nil, http.StatusOK,
	))
	if len(logResp.Commits) != 1 || logResp.Commits[0].Hash != commitResp.Commit.SHA {
		t.Fatalf("unexpected filtered commit log: %+v", logResp.Commits)
	}

	// 8. Commit detail
	detail := decodeJSON[gitops.CommitDetail](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/commits/"+commitResp.Commit.SHA, nil, http.StatusOK,
	))
	if detail.Commit.Hash != commitResp.Commit.SHA || len(detail.Files) < 2 || !strings.Contains(detail.Diff, "my notes") {
		t.Fatalf("unexpected commit detail: %+v", detail)
	}

	// 9. Revert + Reset
	writeTestFile(t, repoDir, "extra.txt", "extra content\n")
	extraCommit := decodeJSON[struct {
		Commit gitops.CommitResult `json:"commit"`
	}](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/commit", map[string]any{
			"message":  "chore: add extra file",
			"stageAll": true,
		}, http.StatusOK,
	))
	if !extraCommit.Commit.OK {
		t.Fatalf("expected extra commit ok: %+v", extraCommit.Commit)
	}

	revertRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/revert", map[string]any{
			"sha": extraCommit.Commit.SHA,
		}, http.StatusOK,
	))
	if !revertRes.Success {
		t.Fatalf("expected revert success: %+v", revertRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "extra.txt")); !os.IsNotExist(err) {
		t.Fatalf("expected extra.txt removed after revert")
	}

	resetRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/reset", map[string]any{
			"target": "HEAD~1",
			"mode":   "soft",
		}, http.StatusOK,
	))
	if !resetRes.Success {
		t.Fatalf("expected soft reset success: %+v", resetRes)
	}
}

func TestGitClientBranchesMergeRenameDeleteAndConflict(t *testing.T) {
	bareDir, repoDir := setupGitClientBareAndWorkingRepo(t)

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)

	ws, err := env.store.AddWorkspace("ClientBranchesWS", repoDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// Create feature branch with a commit
	runGitCmd(t, repoDir, "checkout", "-b", "feat/alpha")
	writeTestFile(t, repoDir, "alpha.txt", "alpha feature\n")
	runGitCmd(t, repoDir, "add", "alpha.txt")
	runGitCmd(t, repoDir, "commit", "-m", "feat: alpha")
	runGitCmd(t, repoDir, "checkout", "main")

	// 1. List branches
	branchesResp := decodeJSON[struct {
		Branches []gitops.LocalBranchInfo `json:"branches"`
	}](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/branches", nil, http.StatusOK,
	))
	branchNames := make([]string, 0, len(branchesResp.Branches))
	for _, b := range branchesResp.Branches {
		branchNames = append(branchNames, b.Name)
	}
	if !slices.Contains(branchNames, "main") || !slices.Contains(branchNames, "feat/alpha") {
		t.Fatalf("expected main and feat/alpha in branches, got %+v", branchNames)
	}

	// 2. Rename branch feat/alpha -> feat/beta
	renameRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/branches/rename", map[string]any{
			"oldName": "feat/alpha",
			"newName": "feat/beta",
		}, http.StatusOK,
	))
	if !renameRes.Success {
		t.Fatalf("expected rename success: %+v", renameRes)
	}

	// 3. Merge feat/beta into main with --no-ff
	mergeRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/merge", map[string]any{
			"branch": "feat/beta",
			"noFf":   true,
		}, http.StatusOK,
	))
	if !mergeRes.Success {
		t.Fatalf("expected merge success: %+v", mergeRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "alpha.txt")); err != nil {
		t.Fatalf("expected alpha.txt on main after merge: %v", err)
	}

	// 4. Delete branch locally + remotely
	runGitCmd(t, repoDir, "checkout", "-b", "feat/delete-me")
	runGitCmd(t, repoDir, "push", "-u", "origin", "feat/delete-me")
	runGitCmd(t, repoDir, "checkout", "main")

	delBranchResp := decodeJSON[struct {
		Local  gitops.ActionResult     `json:"local"`
		Remote *gitforge.GitSyncResult `json:"remote"`
	}](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/branches/delete", map[string]any{
			"branch":       "feat/delete-me",
			"force":        false,
			"deleteRemote": true,
			"remote":       "origin",
		}, http.StatusOK,
	))
	if !delBranchResp.Local.Success || delBranchResp.Remote == nil || !delBranchResp.Remote.OK {
		t.Fatalf("unexpected delete branch response: %+v", delBranchResp)
	}
	if got := runGitOutput(t, bareDir, "branch", "--list", "feat/delete-me"); got != "" {
		t.Fatalf("expected remote branch feat/delete-me deleted from bare repo, got %q", got)
	}

	// 5. Conflict resolution & op control (merge --continue)
	runGitCmd(t, repoDir, "checkout", "-b", "feat/conflict")
	writeTestFile(t, repoDir, "conflict.txt", "from feature branch\n")
	runGitCmd(t, repoDir, "add", "conflict.txt")
	runGitCmd(t, repoDir, "commit", "-m", "feat: conflict branch version")

	runGitCmd(t, repoDir, "checkout", "main")
	writeTestFile(t, repoDir, "conflict.txt", "from main branch\n")
	runGitCmd(t, repoDir, "add", "conflict.txt")
	runGitCmd(t, repoDir, "commit", "-m", "feat: main branch version")

	// Merging feat/conflict should fail with 400 due to conflict
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/merge", map[string]any{
		"branch": "feat/conflict",
	}, http.StatusBadRequest)

	stConflict := decodeJSON[gitops.WorkingTreeStatus](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/status", nil, http.StatusOK,
	))
	if stConflict.InProgressOp != "merge" || len(stConflict.Conflicted) != 1 {
		t.Fatalf("expected in-progress merge with 1 conflicted file, got %+v", stConflict)
	}

	resolveRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/conflict/resolve", map[string]any{
			"path":     "conflict.txt",
			"strategy": "ours",
		}, http.StatusOK,
	))
	if !resolveRes.Success {
		t.Fatalf("expected conflict resolve success: %+v", resolveRes)
	}

	opRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/op", map[string]any{
			"op":     "merge",
			"action": "continue",
		}, http.StatusOK,
	))
	if !opRes.Success {
		t.Fatalf("expected merge continue success: %+v", opRes)
	}

	// 6. Cherry-pick a commit from another branch
	runGitCmd(t, repoDir, "checkout", "-b", "feat/cherry")
	writeTestFile(t, repoDir, "cherry.txt", "sweet cherry\n")
	runGitCmd(t, repoDir, "add", "cherry.txt")
	runGitCmd(t, repoDir, "commit", "-m", "feat: cherry commit")
	cherrySHA := runGitOutput(t, repoDir, "rev-parse", "HEAD")
	runGitCmd(t, repoDir, "checkout", "main")

	cpRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/cherry-pick", map[string]any{
			"sha": cherrySHA,
		}, http.StatusOK,
	))
	if !cpRes.Success {
		t.Fatalf("expected cherry-pick success: %+v", cpRes)
	}
	if _, err := os.Stat(filepath.Join(repoDir, "cherry.txt")); err != nil {
		t.Fatalf("expected cherry.txt after cherry-pick: %v", err)
	}
}

func TestGitClientStashRemotesSubmodulesAndTags(t *testing.T) {
	bareDir, repoDir := setupGitClientBareAndWorkingRepo(t)

	env := newIntegrationEnv(t, "secret-token")
	attachTestForgeService(t, env)

	ws, err := env.store.AddWorkspace("ClientOpsWS", repoDir, "Core", "")
	if err != nil {
		t.Fatalf("AddWorkspace: %v", err)
	}

	// 1. Stash save, list, diff, pop
	writeTestFile(t, repoDir, "README.md", "# Git Client Demo\nstashed edit\n")
	writeTestFile(t, repoDir, "wip-untracked.txt", "untracked wip\n")

	createStashRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/stashes", map[string]any{
			"message":          "wip client stash",
			"includeUntracked": true,
		}, http.StatusCreated,
	))
	if !createStashRes.Success {
		t.Fatalf("expected create stash success: %+v", createStashRes)
	}

	stashesResp := decodeJSON[struct {
		Stashes []gitops.StashEntry `json:"stashes"`
	}](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/stashes", nil, http.StatusOK,
	))
	if len(stashesResp.Stashes) != 1 || !strings.Contains(stashesResp.Stashes[0].Message, "wip client stash") {
		t.Fatalf("unexpected stashes list: %+v", stashesResp.Stashes)
	}

	stashDiffResp := decodeJSON[struct {
		Ref  string `json:"ref"`
		Diff string `json:"diff"`
	}](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/stashes/diff?ref=stash@{0}", nil, http.StatusOK,
	))
	if stashDiffResp.Ref != "stash@{0}" || !strings.Contains(stashDiffResp.Diff, "stashed edit") {
		t.Fatalf("unexpected stash diff: %+v", stashDiffResp)
	}

	popRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/stashes/action", map[string]any{
			"ref":    "stash@{0}",
			"action": "pop",
		}, http.StatusOK,
	))
	if !popRes.Success {
		t.Fatalf("expected stash pop success: %+v", popRes)
	}

	stashesAfterPop := decodeJSON[struct {
		Stashes []gitops.StashEntry `json:"stashes"`
	}](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/stashes", nil, http.StatusOK,
	))
	if len(stashesAfterPop.Stashes) != 0 {
		t.Fatalf("expected empty stash list after pop, got %+v", stashesAfterPop.Stashes)
	}

	// 2. Remotes CRUD (list, add, update, delete)
	addRemoteRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/remotes", map[string]any{
			"name":   "upstream",
			"url":    "https://example.com/org/repo.git",
			"update": false,
		}, http.StatusOK,
	))
	if !addRemoteRes.Success {
		t.Fatalf("expected add remote success: %+v", addRemoteRes)
	}

	updateRemoteRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/remotes", map[string]any{
			"name":   "upstream",
			"url":    "https://example.com/org/repo-v2.git",
			"update": true,
		}, http.StatusOK,
	))
	if !updateRemoteRes.Success {
		t.Fatalf("expected update remote success: %+v", updateRemoteRes)
	}

	remotesResp := decodeJSON[struct {
		Remotes []gitops.RemoteEntry `json:"remotes"`
	}](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/remotes", nil, http.StatusOK,
	))
	foundUpdatedUpstream := false
	for _, rm := range remotesResp.Remotes {
		if rm.Name == "upstream" && rm.FetchURL == "https://example.com/org/repo-v2.git" {
			foundUpdatedUpstream = true
			break
		}
	}
	if !foundUpdatedUpstream {
		t.Fatalf("expected updated upstream remote, got %+v", remotesResp.Remotes)
	}

	delRemoteRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodDelete, "/api/workspaces/"+ws.ID+"/git/client/remotes/upstream", nil, http.StatusOK,
	))
	if !delRemoteRes.Success {
		t.Fatalf("expected delete remote success: %+v", delRemoteRes)
	}

	remotesAfterDel := decodeJSON[struct {
		Remotes []gitops.RemoteEntry `json:"remotes"`
	}](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/remotes", nil, http.StatusOK,
	))
	for _, rm := range remotesAfterDel.Remotes {
		if rm.Name == "upstream" {
			t.Fatalf("expected upstream remote to be removed, still present: %+v", remotesAfterDel.Remotes)
		}
	}

	// 3. Submodules list & update
	submodulesResp := decodeJSON[struct {
		Submodules []gitops.SubmoduleEntry `json:"submodules"`
	}](t, env.doJSON(
		t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/submodules", nil, http.StatusOK,
	))
	if submodulesResp.Submodules == nil || len(submodulesResp.Submodules) != 0 {
		t.Fatalf("expected empty submodules slice, got %+v", submodulesResp.Submodules)
	}

	updateSubRes := decodeJSON[gitops.ActionResult](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/submodules/update", nil, http.StatusOK,
	))
	if !updateSubRes.Success {
		t.Fatalf("expected update submodules success: %+v", updateSubRes)
	}

	// 4. Tag delete (local + remote)
	runGitCmd(t, repoDir, "tag", "-a", "v0.9.0", "-m", "Test tag v0.9.0")
	runGitCmd(t, repoDir, "push", "origin", "v0.9.0")

	delTagResp := decodeJSON[struct {
		Local  gitops.ActionResult     `json:"local"`
		Remote *gitforge.GitSyncResult `json:"remote"`
	}](t, env.doJSON(
		t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/tags/delete", map[string]any{
			"tagName":      "v0.9.0",
			"deleteRemote": true,
			"remote":       "origin",
		}, http.StatusOK,
	))
	if !delTagResp.Local.Success || delTagResp.Remote == nil || !delTagResp.Remote.OK {
		t.Fatalf("unexpected delete tag response: %+v", delTagResp)
	}
	if got := runGitOutput(t, repoDir, "tag", "-l", "v0.9.0"); got != "" {
		t.Fatalf("expected local tag v0.9.0 deleted, got %q", got)
	}
	if got := runGitOutput(t, bareDir, "tag", "-l", "v0.9.0"); got != "" {
		t.Fatalf("expected remote tag v0.9.0 deleted from bare repo, got %q", got)
	}

	// 5. Validation & error responses
	env.doJSON(t, http.MethodGet, "/api/workspaces/nonexistent/git/client/status", nil, http.StatusNotFound)
	env.doJSON(t, http.MethodGet, "/api/workspaces/"+ws.ID+"/git/client/diff", nil, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/stashes/action", map[string]any{
		"action": "invalid-action",
	}, http.StatusBadRequest)
	env.doJSON(t, http.MethodPost, "/api/workspaces/"+ws.ID+"/git/client/tags/delete", map[string]any{}, http.StatusBadRequest)
}
